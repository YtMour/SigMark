package main

// 硬件簇缺口队列的**数据库层**集成测试。
//
// cluster_test.go 已经把纯函数那一半钉住了（desiredGaps 的判据、buildModelExpectations 的
// 归并与矛盾记录），但「落库之后」的那一半一直是空的：缺口关闭后能不能重新打开、簇消失时
// 三张派生表会不会一起走干净。这两件事**只在 SQL 里成立或失效**——
//   - `cluster_gaps` 的 upsert 条件是 `closed_at IS NOT NULL OR reason<>EXCLUDED.reason`，
//     写成 `DO NOTHING` 或漏掉 WHERE，缺口就永远关一次、再也不开；
//   - 簇消失靠 `DELETE FROM device_clusters` + `ON DELETE CASCADE`（schema.sql:120/131/150），
//     哪天有人把级联改成 RESTRICT，关系表就会留下孤儿行。
// 纯函数测试碰不到任何一条，所以这里必须真的连库。
//
// 隔离方式：每个用例在自己的 schema 里跑**真的 schema.sql**（与进程启动时同一份 embed），
// 连接池的 search_path 只指这一个 schema，结束时 DROP SCHEMA CASCADE。
// 于是：并行跑不撞、重复跑不留脏数据、真实报告库一行都不读不写。
//
// search_path 里**不能留 public**：schema.sql 用的是 `CREATE TABLE IF NOT EXISTS`，一旦
// search_path 里还有 public，同名表会让建表静默跳过，后面的插入就会写进真库而不是这个 schema。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const clusterGapsBatch = "cluster-gaps-qa"

// 每个用例一个 schema 名，同一进程内并行跑也不会撞。
var clusterGapsSchemaSeq atomic.Uint64

type clusterGapsSample struct {
	// ID 同时当 reports.id 与 reports.request_id（后者只需在 batch 内唯一）。
	ID string
	// Model 是报告顶层 model 字段——device_expectations 的机型键取的正是它（cluster_store.go:203）。
	Model string
	// Values 的键是 `group.key`，与 classifyCluster/availableValue 的拼法一致。
	Values map[string]string
	// Received 落成 reports.received_at，重算按它倒序取样本。
	Received time.Time
}

func clusterGapsReport(sample clusterGapsSample) Report {
	keys := make([]string, 0, len(sample.Values))
	for key := range sample.Values {
		keys = append(keys, key)
	}
	// 参数顺序固定：同一份造数永远序列化成同一串 JSON，失败时能直接复现。
	sort.Strings(keys)
	parameters := make([]Parameter, 0, len(keys))
	for _, key := range keys {
		group, name, _ := strings.Cut(key, ".")
		parameters = append(parameters, profileField(group, name, sample.Values[key]))
	}
	return Report{
		SchemaVersion: 4,
		RequestID:     sample.ID,
		CapturedAt:    sample.Received.UnixMilli(),
		Model:         sample.Model,
		AndroidAPI:    34,
		AppVersion:    "1.0.0",
		Network:       "wifi",
		Parameters:    parameters,
	}
}

// clusterGapsKind 用**重算同一条判据**算出这份样本的簇，测试因此不必硬编码簇键——
// 硬编码的键一旦与 classifyCluster 漂移，断言会在错误的地方失败。
func clusterGapsKind(sample clusterGapsSample) clusterKind {
	report := clusterGapsReport(sample)
	return classifyCluster(report.Parameters, report.CapturedAt)
}

type clusterGapsFixture struct {
	ctx  context.Context
	pool *pgxpool.Pool
	srv  server
}

// newClusterGapsFixture 准备一个只属于本用例的 schema + 连接池。
func newClusterGapsFixture(t *testing.T) *clusterGapsFixture {
	t.Helper()
	dsn := os.Getenv("SIGMARK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SIGMARK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)

	ddl, err := assets.ReadFile("schema.sql")
	if err != nil {
		t.Fatalf("read embedded schema.sql: %v", err)
	}

	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect for schema setup: %v", err)
	}
	var currentDB string
	if err := admin.QueryRow(ctx, `SELECT current_database()`).Scan(&currentDB); err != nil {
		admin.Close(context.Background())
		t.Fatalf("current_database(): %v", err)
	}
	// 合成批次只许进测试库。真库叫 sigmark（见 docker inspect 的 POSTGRES_DB）。
	if currentDB == "sigmark" {
		admin.Close(context.Background())
		t.Fatalf("SIGMARK_TEST_DATABASE_URL 指向生产库 %q：请指向独立测试库（例如 sigmark_test）", currentDB)
	}

	number := clusterGapsSchemaSeq.Add(1)
	schema := fmt.Sprintf("sm_gaps_%d_%d", os.Getpid(), number)
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quoted); err != nil {
		admin.Close(context.Background())
		t.Fatalf("create schema %s: %v", schema, err)
	}
	// 只留这一个 schema，见文件头注释。
	if _, err := admin.Exec(ctx, `SET search_path = `+quoted); err != nil {
		admin.Close(context.Background())
		t.Fatalf("set search_path: %v", err)
	}
	// 一句多语句：pgx 在无参数时走 simple protocol，与 main.go:60 建库的方式一致。
	if _, err := admin.Exec(ctx, string(ddl)); err != nil {
		admin.Close(context.Background())
		t.Fatalf("apply schema.sql into %s: %v", schema, err)
	}
	if err := admin.Close(context.Background()); err != nil {
		t.Fatalf("close setup connection: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer dropCancel()
		conn, err := pgx.Connect(dropCtx, dsn)
		if err != nil {
			t.Logf("cleanup: reconnect to drop schema %s failed: %v", schema, err)
			return
		}
		defer conn.Close(dropCtx)
		if _, err := conn.Exec(dropCtx, `DROP SCHEMA IF EXISTS `+quoted+` CASCADE`); err != nil {
			t.Logf("cleanup: drop schema %s failed: %v", schema, err)
		}
	})
	return &clusterGapsFixture{ctx: ctx, pool: pool, srv: server{db: pool}}
}

// insert 落一条合成报告，并就地断言它被判成了期望的来源。
// 判据若漂移，失败点就在造数据这一步，而不是在后面一堆「表里没行」的断言里。
func (f *clusterGapsFixture) insert(t *testing.T, sample clusterGapsSample, wantOrigin string) {
	t.Helper()
	report := clusterGapsReport(sample)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report %s: %v", sample.ID, err)
	}
	// body 必须还能 Unmarshal 回 Report：rebuildClusters 读的就是 json.Unmarshal，
	// 形状不对的报告会被它**静默跳过**（cluster_store.go:180），测试就会在
	// 「其实什么都没算」的库上做出断言。
	var round Report
	if err := json.Unmarshal(raw, &round); err != nil {
		t.Fatalf("body round-trip into Report: %v", err)
	}
	if got := classifyCluster(round.Parameters, round.CapturedAt); got.Origin != wantOrigin {
		t.Fatalf("样本 %s 判成 origin=%q（deferred=%q），want %q：造数前提不成立",
			sample.ID, got.Origin, got.Deferred, wantOrigin)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO reports (id,batch,request_id,received_at,body)
	    VALUES ($1::uuid,$2,$3::uuid,$4,$5::jsonb)`,
		sample.ID, clusterGapsBatch, sample.ID, sample.Received, string(raw)); err != nil {
		t.Fatalf("insert report %s: %v", sample.ID, err)
	}
}

// trash 只改 trashed_at，不删行——重算靠 `WHERE trashed_at IS NULL` 看不见它们。
func (f *clusterGapsFixture) trash(t *testing.T, ids ...string) {
	t.Helper()
	tag, err := f.pool.Exec(f.ctx, `UPDATE reports SET trashed_at=now() WHERE id::text = ANY($1::text[])`, ids)
	if err != nil {
		t.Fatalf("trash reports: %v", err)
	}
	if tag.RowsAffected() != int64(len(ids)) {
		t.Fatalf("trashed %d rows, want %d", tag.RowsAffected(), len(ids))
	}
}

func (f *clusterGapsFixture) rebuild(t *testing.T) map[string]any {
	t.Helper()
	stats, err := f.srv.rebuildClusters(f.ctx)
	if err != nil {
		t.Fatalf("rebuildClusters: %v", err)
	}
	return stats
}

func clusterGapsStat(t *testing.T, stats map[string]any, key string) int {
	t.Helper()
	value, ok := stats[key]
	if !ok {
		t.Fatalf("rebuild stats 缺 %q: %v", key, stats)
	}
	n, ok := value.(int)
	if !ok {
		t.Fatalf("rebuild stats[%q] 类型 = %T, want int", key, value)
	}
	return n
}

// clusterIDOf 按簇键取 device_clusters.id；不存在直接失败。
func (f *clusterGapsFixture) clusterIDOf(t *testing.T, sample clusterGapsSample) string {
	t.Helper()
	key := clusterGapsKind(sample).Key
	var id string
	err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM device_clusters WHERE cluster_key=$1`, key).Scan(&id)
	if err != nil {
		t.Fatalf("cluster %q not found: %v", key, err)
	}
	return id
}

func (f *clusterGapsFixture) clusterExists(t *testing.T, sample clusterGapsSample) bool {
	t.Helper()
	key := clusterGapsKind(sample).Key
	var n int
	if err := f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM device_clusters WHERE cluster_key=$1`, key).Scan(&n); err != nil {
		t.Fatalf("count cluster %q: %v", key, err)
	}
	return n > 0
}

type clusterGap struct {
	Channel string
	Reason  string
	Opened  time.Time
	Closed  *time.Time
}

// gapOf 取某个通道的缺口行。第二个返回值是「这一行存在吗」——「没有行」和「行还开着」是
// 两件事，缺口历史刻意不删行（schema.sql:128）。
func (f *clusterGapsFixture) gapOf(t *testing.T, clusterID, channel string) (clusterGap, bool) {
	t.Helper()
	row := clusterGap{Channel: channel}
	err := f.pool.QueryRow(f.ctx, `SELECT reason,opened_at,closed_at FROM cluster_gaps
	    WHERE cluster_id=$1 AND channel=$2`, clusterID, channel).Scan(&row.Reason, &row.Opened, &row.Closed)
	if err != nil {
		if err == pgx.ErrNoRows {
			return clusterGap{}, false
		}
		t.Fatalf("read gap %q: %v", channel, err)
	}
	return row, true
}

// gapRows 数某个通道的行数：重新打开必须是「就地更新同一行」，插新行会把缺口历史刷成多行。
func (f *clusterGapsFixture) gapRows(t *testing.T, clusterID, channel string) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM cluster_gaps
	    WHERE cluster_id=$1 AND channel=$2`, clusterID, channel).Scan(&n); err != nil {
		t.Fatalf("count gap rows %q: %v", channel, err)
	}
	return n
}

type clusterExpectation struct {
	ModelKey   string
	Model      string
	Device     string
	SocKey     string
	Capacities string
	CmaMiB     int
	Samples    int
	Conflicts  []string
}

func (f *clusterGapsFixture) expectationsOf(t *testing.T, clusterID string) []clusterExpectation {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT model_key,model,device,soc_key,capacities,cma_mib,samples,conflicts
	    FROM device_expectations WHERE cluster_id=$1 ORDER BY model_key`, clusterID)
	if err != nil {
		t.Fatalf("read device_expectations: %v", err)
	}
	defer rows.Close()
	out := []clusterExpectation{}
	for rows.Next() {
		var row clusterExpectation
		if err := rows.Scan(&row.ModelKey, &row.Model, &row.Device, &row.SocKey,
			&row.Capacities, &row.CmaMiB, &row.Samples, &row.Conflicts); err != nil {
			t.Fatalf("scan device_expectations: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate device_expectations: %v", err)
	}
	return out
}

// relationOrigins 按 origin 数关系表行数：真机样本与伪装样本必须分开可查，
// 因为「无 real 画像的机型不许当伪装目标」这条纪律要求两者永远能被单独取出来。
func (f *clusterGapsFixture) relationOrigins(t *testing.T, clusterID string) map[string]int {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT origin,count(*) FROM device_cluster_reports
	    WHERE cluster_id=$1 GROUP BY origin`, clusterID)
	if err != nil {
		t.Fatalf("read device_cluster_reports: %v", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var origin string
		var n int
		if err := rows.Scan(&origin, &n); err != nil {
			t.Fatalf("scan device_cluster_reports: %v", err)
		}
		out[origin] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate device_cluster_reports: %v", err)
	}
	return out
}

// residue 数三张派生表里还挂着这个簇 id 的行：簇消失时它们必须一起走干净。
func (f *clusterGapsFixture) residue(t *testing.T, clusterID string) (relations, gaps, expectations int) {
	t.Helper()
	err := f.pool.QueryRow(f.ctx, `SELECT
	    (SELECT count(*) FROM device_cluster_reports WHERE cluster_id=$1),
	    (SELECT count(*) FROM cluster_gaps WHERE cluster_id=$1),
	    (SELECT count(*) FROM device_expectations WHERE cluster_id=$1)`, clusterID).
		Scan(&relations, &gaps, &expectations)
	if err != nil {
		t.Fatalf("count residue: %v", err)
	}
	return
}

// clusterCounts 读簇上的三个来源计数，用来证明 real 与 forge 进的是同一簇、分开计数。
func (f *clusterGapsFixture) clusterCounts(t *testing.T, sample clusterGapsSample) (reports, real, forge, unknown int) {
	t.Helper()
	key := clusterGapsKind(sample).Key
	err := f.pool.QueryRow(f.ctx, `SELECT reports,real_reports,forge_reports,unknown_reports
	    FROM device_clusters WHERE cluster_key=$1`, key).
		Scan(&reports, &real, &forge, &unknown)
	if err != nil {
		t.Fatalf("read cluster counts %q: %v", key, err)
	}
	return
}

// clusterGapsRealSm4450 是一份**真机**样本：声明已登记的 sm4450，核集与登记表完全相等。
// 字段值来自 hardware_facts.go:86 的 sm4450 条目（0xd05 / 0xd41，Adreno）——
// 容量两项刻意不写：sdm/sm 这些条目本身没登记期望值，写了只会引出 profile_unset 噪音，
// 与本文件要验的缺口分支无关。
func clusterGapsRealSm4450(device string) map[string]string {
	return map[string]string{
		"system.socModel":      "sm4450",
		"cpu.cpuParts":         "0x41:0xd05×6 / 0x41:0xd41×2",
		"runtime.glesRenderer": "Adreno (TM) 613",
		"system.device":        device,
	}
}

func clusterGapsUUID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// 用例 1：缺口关闭 + 幂等。
//
// 第一次重算（1 条真机样本）：model_repeat 打开。采到第二条后重算：关掉，但**行留着**
// （closed_at 非空、opened_at 不动），因为「缺了多久、什么时候补上的」是设备库要留的记录。
// 再算一次：不许重复打开、不许把 closed_at 刷新——否则每次全量重算都会把关闭时间推到现在，
// 「这个缺口是什么时候补上的」就永远答不出来。
func TestClusterGapsClosesRepeatGapAndStaysIdempotentPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	first := clusterGapsSample{ID: clusterGapsUUID(1), Model: "Redmi Note 12R",
		Values: clusterGapsRealSm4450("sky"), Received: base}
	f.insert(t, first, clusterReal)

	stats := f.rebuild(t)
	clusterID := f.clusterIDOf(t, first)
	open, found := f.gapOf(t, clusterID, gapChannelModelRepeat)
	if !found {
		t.Fatalf("第一次重算后 model_repeat 没有行；stats=%v", stats)
	}
	if open.Closed != nil {
		t.Fatalf("只采过一次时 model_repeat 不该是关的: closed_at=%v", *open.Closed)
	}
	if open.Reason != "single_capture" {
		t.Fatalf("reason = %q, want single_capture", open.Reason)
	}
	if opened := clusterGapsStat(t, stats, "gapsOpened"); opened != 3 {
		t.Fatalf("首次重算 gapsOpened = %d, want 3（model_repeat/soc_cross_model/capacity_unreadable）", opened)
	}

	// 同一台机器隔天再采一次——这条缺口现在就能关。
	second := clusterGapsSample{ID: clusterGapsUUID(2), Model: "Redmi Note 12R",
		Values: clusterGapsRealSm4450("sky"), Received: base.Add(24 * time.Hour)}
	f.insert(t, second, clusterReal)

	stats = f.rebuild(t)
	if opened := clusterGapsStat(t, stats, "gapsOpened"); opened != 0 {
		t.Fatalf("第二次重算 gapsOpened = %d, want 0", opened)
	}
	if closed := clusterGapsStat(t, stats, "gapsClosed"); closed != 1 {
		t.Fatalf("第二次重算 gapsClosed = %d, want 1（只有 model_repeat 补上了）", closed)
	}
	closedRow, found := f.gapOf(t, clusterID, gapChannelModelRepeat)
	if !found {
		t.Fatal("关闭后行不该被删：缺口历史要留着")
	}
	if closedRow.Closed == nil {
		t.Fatal("两条同机型样本后 model_repeat 应该 closed_at 非空")
	}
	if !closedRow.Opened.Equal(open.Opened) {
		t.Fatalf("关闭动作不该改 opened_at: %v -> %v", open.Opened, closedRow.Opened)
	}
	closedAt := *closedRow.Closed

	// 幂等重算。第三次全量重算在任何真实运维场景下都会发生（接口随时可点）。
	stats = f.rebuild(t)
	if opened := clusterGapsStat(t, stats, "gapsOpened"); opened != 0 {
		t.Fatalf("幂等重算 gapsOpened = %d, want 0：已关闭的缺口不能被重新打开", opened)
	}
	if closed := clusterGapsStat(t, stats, "gapsClosed"); closed != 0 {
		t.Fatalf("幂等重算 gapsClosed = %d, want 0", closed)
	}
	again, found := f.gapOf(t, clusterID, gapChannelModelRepeat)
	if !found || again.Closed == nil {
		t.Fatalf("幂等重算后 model_repeat = %+v，want 仍然关闭", again)
	}
	if !again.Closed.Equal(closedAt) {
		t.Fatalf("幂等重算把 closed_at 从 %v 刷成了 %v：关闭时间会被每次重算推到现在", closedAt, *again.Closed)
	}
	if !again.Opened.Equal(open.Opened) {
		t.Fatalf("幂等重算改了 opened_at: %v -> %v", open.Opened, again.Opened)
	}
	if rows := f.gapRows(t, clusterID, gapChannelModelRepeat); rows != 1 {
		t.Fatalf("model_repeat 有 %d 行, want 1：同一通道不该被刷成多行", rows)
	}
}

// 用例 2（关键分支）：缺口重新打开。
//
// 2 条样本把 model_repeat 关掉之后，把其中一条 trash 掉——这台机器又只采过一次了，
// 重算必须把**同一行**重新打开，且 opened_at 是**新的时间**。
// 这条只在 syncClusterGaps 的 upsert 条件正确时成立：
// `ON CONFLICT ... DO UPDATE SET closed_at=NULL, opened_at=now() WHERE closed_at IS NOT NULL`。
// 若条件写成 DO NOTHING，缺口会永久停在关闭态；若写成无条件 DO UPDATE，
// 则每次重算都会把 opened_at 推到现在（用例 1 的幂等断言会先炸）。
func TestClusterGapsReopensRepeatGapWhenASampleIsTrashedPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	first := clusterGapsSample{ID: clusterGapsUUID(11), Model: "Redmi Note 12R",
		Values: clusterGapsRealSm4450("sky"), Received: base}
	second := clusterGapsSample{ID: clusterGapsUUID(12), Model: "Redmi Note 12R",
		Values: clusterGapsRealSm4450("sky"), Received: base.Add(2 * time.Hour)}
	f.insert(t, first, clusterReal)
	f.rebuild(t)
	firstOpen, found := f.gapOf(t, f.clusterIDOf(t, first), gapChannelModelRepeat)
	if !found || firstOpen.Closed != nil {
		t.Fatalf("前置条件没成立：第一次重算后 model_repeat 应是开着的: %+v found=%v", firstOpen, found)
	}

	f.insert(t, second, clusterReal)
	stats := f.rebuild(t)
	clusterID := f.clusterIDOf(t, second)
	closedRow, found := f.gapOf(t, clusterID, gapChannelModelRepeat)
	if !found || closedRow.Closed == nil {
		t.Fatalf("两条样本后 model_repeat 应该关闭: %+v found=%v stats=%v", closedRow, found, stats)
	}

	// 把第二条样本 trash 掉。簇本身不消失（还剩一条），但「只采过一次」又成立了。
	f.trash(t, second.ID)
	stats = f.rebuild(t)
	if opened := clusterGapsStat(t, stats, "gapsOpened"); opened != 1 {
		t.Fatalf("重新打开时 gapsOpened = %d, want 1（只有 model_repeat 回到缺）: stats=%v", opened, stats)
	}
	if closed := clusterGapsStat(t, stats, "gapsClosed"); closed != 0 {
		t.Fatalf("重新打开时 gapsClosed = %d, want 0", closed)
	}
	if !f.clusterExists(t, first) {
		t.Fatal("还剩一条未 trash 的样本，簇不该消失")
	}
	if id := f.clusterIDOf(t, first); id != clusterID {
		t.Fatalf("重新打开后簇 id 变了：%s -> %s；簇 id 不稳定会让缺口历史挂到别的簇上", clusterID, id)
	}

	reopened, found := f.gapOf(t, clusterID, gapChannelModelRepeat)
	if !found {
		t.Fatal("重新打开时不该插新行")
	}
	if rows := f.gapRows(t, clusterID, gapChannelModelRepeat); rows != 1 {
		t.Fatalf("model_repeat 有 %d 行, want 1", rows)
	}
	if reopened.Closed != nil {
		t.Fatalf("trash 掉一条样本后 model_repeat 必须重新打开，现在 closed_at=%v", *reopened.Closed)
	}
	if reopened.Reason != "single_capture" {
		t.Fatalf("重新打开后的 reason = %q, want single_capture", reopened.Reason)
	}
	if !reopened.Opened.After(firstOpen.Opened) {
		t.Fatalf("重新打开的 opened_at = %v，没有晚于第一次打开 %v：缺口「缺了多久」会被算成连续未缺",
			reopened.Opened, firstOpen.Opened)
	}
	if reopened.Opened.Equal(firstOpen.Opened) {
		t.Fatalf("opened_at 仍是旧值 %v：upsert 的 closed_at=NULL,opened_at=now() 没有生效", reopened.Opened)
	}

	// 期望值也跟着回到 1 条样本：缺口与期望值必须是同一次重算的产物，不能各说各话。
	expectations := f.expectationsOf(t, clusterID)
	if len(expectations) != 1 || expectations[0].Samples != 1 {
		t.Fatalf("trash 一条后期望值 = %+v, want 1 行 1 样本", expectations)
	}
}

// 用例 3：簇消失，三张派生表不残留。
//
// 把簇里所有报告 trash 掉再重算：这个 cluster_key 不在 kept 里，device_clusters 那行被删，
// 关系/缺口/期望值靠 `ON DELETE CASCADE`（schema.sql:120/131/150）一起走。
// 先断言「删之前确实有东西」，否则「没有残留」可能只是因为从来没写进去过。
func TestClusterGapsDropEveryRowWhenTheClusterDisappearsPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	// mt6833：登记核集 {0xd05,0xd0b}、GPU mali-g57（hardware_facts.go:85）。
	values := func() map[string]string {
		return map[string]string{
			"system.socModel":      "mt6833",
			"cpu.cpuParts":         "0x41:0xd05×6 / 0x41:0xd0b×2",
			"runtime.glesRenderer": "Mali-G57 MC2",
			"system.device":        "gold",
		}
	}
	first := clusterGapsSample{ID: clusterGapsUUID(21), Model: "Redmi Note 13 5G",
		Values: values(), Received: base}
	second := clusterGapsSample{ID: clusterGapsUUID(22), Model: "Redmi Note 13 5G",
		Values: values(), Received: base.Add(time.Hour)}
	f.insert(t, first, clusterReal)
	f.insert(t, second, clusterReal)

	stats := f.rebuild(t)
	clusterID := f.clusterIDOf(t, first)
	if clusters := clusterGapsStat(t, stats, "clusters"); clusters != 1 {
		t.Fatalf("clusters = %d, want 1", clusters)
	}
	relations, gaps, expectations := f.residue(t, clusterID)
	if relations == 0 || gaps == 0 || expectations == 0 {
		t.Fatalf("前置条件没成立：关系=%d 缺口=%d 期望值=%d，至少各 1 行才谈得上「不残留」",
			relations, gaps, expectations)
	}

	f.trash(t, first.ID, second.ID)
	stats = f.rebuild(t)
	if clusters := clusterGapsStat(t, stats, "clusters"); clusters != 0 {
		t.Fatalf("所有样本都 trash 后 clusters = %d, want 0", clusters)
	}
	if f.clusterExists(t, first) {
		t.Fatal("簇的所有报告都被 trash 了，device_clusters 里不该还有这一行")
	}
	relations, gaps, expectations = f.residue(t, clusterID)
	if relations != 0 || gaps != 0 || expectations != 0 {
		t.Fatalf("簇消失后仍有残留：关系表 %d 行、缺陷表 %d 行、期望值 %d 行（簇 id %s）",
			relations, gaps, expectations, clusterID)
	}
}

// 用例 4：期望值只吃 real。
//
// 同一簇里塞 1 条真机 gs101 样本 + 1 条伪装样本（声明 SM8650、实测 Tensor G1 → forge）。
// 期望值只该有真机那一条：伪装样本的容量读数是整套复制来的，拿它当基准等于把模板当基准
// （cluster_store.go:81-83 的注释就是这条实测结论）。
func TestClusterGapsExpectationsTakeOnlyRealSamplesPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	// 真机：gs101 登记核集 {0xd44,0xd0b,0xd05}、GPU mali-g78、capacity 160/498/1024、
	// CmaTotal 652 MiB（hardware_facts.go:30，全部与登记值相等 → 每个通道都是 confirmed）。
	real := clusterGapsSample{ID: clusterGapsUUID(31), Model: "Pixel 6", Received: base,
		Values: map[string]string{
			"system.socModel":      "gs101",
			"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
			"runtime.glesRenderer": "Mali-G78 MP20",
			"system.device":        "oriole",
			"cpu.cpuCapacity":      "160/498/1024",
			"memory.cmaTotal":      "652 MiB",
		}}
	// 伪装：声明一颗没登记过的 SoC，实测核集恰好是一只已登记条目 → DECISIVE_FOREIGN_PROFILE → forge。
	forged := clusterGapsSample{ID: clusterGapsUUID(32), Model: "Pixel 6 Pro", Received: base.Add(time.Hour),
		Values: map[string]string{
			"system.socModel":      "SM8650",
			"system.boardPlatform": "pineapple",
			"cpu.cpuParts":         "0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4",
			"runtime.glesRenderer": "Mali-G78 MP20",
			"system.device":        "raven",
		}}
	f.insert(t, real, clusterReal)
	f.insert(t, forged, clusterForge)

	if realKind, forgedKind := clusterGapsKind(real), clusterGapsKind(forged); realKind.Key != forgedKind.Key {
		t.Fatalf("两条样本没落进同一个簇：%q vs %q", realKind.Key, forgedKind.Key)
	}
	f.rebuild(t)
	clusterID := f.clusterIDOf(t, real)

	reports, realCount, forgeCount, unknown := f.clusterCounts(t, real)
	if reports != 2 || realCount != 1 || forgeCount != 1 || unknown != 0 {
		t.Fatalf("簇计数 = reports %d / real %d / forge %d / unknown %d, want 2/1/1/0",
			reports, realCount, forgeCount, unknown)
	}

	expectations := f.expectationsOf(t, clusterID)
	if len(expectations) != 1 {
		t.Fatalf("期望值 %d 行, want 1（只有真机样本）: %+v", len(expectations), expectations)
	}
	only := expectations[0]
	if only.Model != "Pixel 6" || only.Device != "oriole" {
		t.Fatalf("期望值的机型 = %q/%q, want Pixel 6/oriole", only.Model, only.Device)
	}
	if only.Samples != 1 {
		t.Fatalf("samples = %d, want 1：伪装样本不该进样本数", only.Samples)
	}
	if only.SocKey != "gs101" || only.Capacities != "160/498/1024" || only.CmaMiB != 652 {
		t.Fatalf("期望值读数 = %q/%q/%d, want gs101/160+498+1024/652",
			only.SocKey, only.Capacities, only.CmaMiB)
	}
	// 关系表上两者必须分开：期望值只吃 real，靠的就是这一列。
	if origins := f.relationOrigins(t, clusterID); origins[clusterReal] != 1 || origins[clusterForge] != 1 {
		t.Fatalf("关系表来源计数 = %v, want real 1 / forge 1", origins)
	}
	// forge 的机型不许出现在期望值里——这条是「无 real 画像的机型不当伪装目标」的地基。
	for _, row := range expectations {
		if strings.Contains(strings.ToLower(row.ModelKey), "raven") ||
			strings.EqualFold(row.Model, "Pixel 6 Pro") {
			t.Fatalf("伪装样本进了期望值: %+v", row)
		}
	}
}

// 用例 5：同机型两次读数不一致 → 记矛盾，不取平均。
//
// sdm660（vivo X21A）的 CmaTotal 是机型级读数，两次采到 200 MiB 与 196 MiB。
// 期望值必须：1 行、samples=2、cma_mib 是**其中一次的真实读数**（不是 198），
// conflicts 里写着 cma_total。取平均等于把「两次矛盾」抹成「差不多」，那是伪造结论。
func TestClusterGapsExpectationsRecordConflictingReadingsPostgres(t *testing.T) {
	f := newClusterGapsFixture(t)
	base := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	// sdm660：核集 {0x800,0x801}、GPU adreno（hardware_facts.go:88）；它的 capacity/CMA
	// 都没登记，所以这两项只会走 profile_unset，不会引出 foreign_profile。
	sample := func(id string, cma string, at time.Time) clusterGapsSample {
		return clusterGapsSample{ID: id, Model: "vivo X21A", Received: at,
			Values: map[string]string{
				"system.socModel":      "sdm660",
				"cpu.cpuParts":         "0x41:0x800×4 / 0x41:0x801×4",
				"runtime.glesRenderer": "Adreno (TM) 512",
				"system.device":        "PD1728",
				"memory.cmaTotal":      cma,
			}}
	}
	older := sample(clusterGapsUUID(41), "200 MiB", base)
	newer := sample(clusterGapsUUID(42), "196 MiB", base.Add(time.Hour))
	f.insert(t, older, clusterReal)
	f.insert(t, newer, clusterReal)

	f.rebuild(t)
	clusterID := f.clusterIDOf(t, older)
	expectations := f.expectationsOf(t, clusterID)
	if len(expectations) != 1 {
		t.Fatalf("同机型两条样本应归并成 1 行期望值, got %d: %+v", len(expectations), expectations)
	}
	only := expectations[0]
	if only.Samples != 2 {
		t.Fatalf("samples = %d, want 2", only.Samples)
	}
	if !containsChannel(only.Conflicts, "cma_total") {
		t.Fatalf("conflicts = %v, want 含 cma_total：两次读数不同必须记成矛盾", only.Conflicts)
	}
	if containsChannel(only.Conflicts, "cpu_capacity") {
		t.Fatalf("conflicts = %v：两份都没读 capacity，不该报这个矛盾", only.Conflicts)
	}
	// 只保留 cma_total 这一条矛盾，矛盾个数本身就是断言（多于一条说明另有通道在打架）。
	if len(only.Conflicts) != 1 {
		t.Fatalf("conflicts = %v, want 恰好 [cma_total]", only.Conflicts)
	}
	// 重算按 received_at DESC 取样本（cluster_store.go:160），所以 newer（196）先入库、
	// 先占住 row.CmaMiB，older（200）随后只贡献一条矛盾。
	// 断言两件事：它是某一次的真实读数（196/200 二选一，不是算术平均 198），且是较新那次。
	if only.CmaMiB != 196 && only.CmaMiB != 200 {
		t.Fatalf("cma_mib = %d 不是任何一次的真实读数（200/196）：读数被平均了", only.CmaMiB)
	}
	if only.CmaMiB != 196 {
		t.Fatalf("cma_mib = %d, want 196（较新那次的原值）", only.CmaMiB)
	}
}
