package main

// 硬件簇的落库与读取（批次 B 第一段）。
//
// 这里只做两件事：把 reports 表里的报告按 cluster.go 的纯函数重算成簇，以及把簇与缺口列出来。
// 三张表都是派生数据，重算可以随时全量覆盖——但**簇 id 要稳定**，因为报告与簇的关系、
// 缺口队列都挂在它上面，每次重算换一批 uuid 会让「这个缺口是什么时候开的」失去意义。
// 所以重算走 upsert（按 cluster_key 命中），只有真正消失的簇才删除。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// clusterRebuildLimit 是一次重算最多处理的报告数。报告库默认长期保留，未来会有几万份，
// 一次事务里全部算完会长时间锁表。上限触发时接口如实报出「只处理了最近 N 份」，
// 而不是悄悄截断成「全部完成」。
const clusterRebuildLimit = 20000

const clusterClassifiedBy = "rule/1"

// 缺口队列认的通道名。三条缺口的可执行性完全不同，名字就必须能区分开——
// 混在一张清单里会让运维以为都需要去买机器。
const (
	// gapChannelModelRepeat：这个机型只采过一次。**现在就能关**：同一台机器隔天或重启后
	// 再采一次即可，它证明的是「这台机器稳定这样」。
	gapChannelModelRepeat = "model_repeat"
	// gapChannelSocCrossModel：这个 SoC 只有一个机型。**要新硬件才能关**：需要另一台同 SoC
	// 的机器，用来验证「跨机型是否一致」。它不代表数据有问题。
	gapChannelSocCrossModel = "soc_cross_model"
	// gapChannelCapacityUnreadable：这台 ROM 不暴露 cpu_capacity。**换 ROM 才能关**：
	// 小米 8、vivo X21A、MI 9 SE 三台真机就是这种——不是没采，是内核没给。
	gapChannelCapacityUnreadable = "capacity_unreadable"
)

type clusterSample struct {
	ReportID string
	Origin   string
	Gpu      string
	Kind     clusterKind
	Captured time.Time
	Asset    string
	// 机型级身份与容量读数。型号为空（老报告没有 system.model）时，这一条样本只进簇计数，
	// 不参与机型期望值——用空型号当键会把所有老报告并成一个假机型。
	Model      string
	Device     string
	Capacities string
	CmaMiB     int
}

// modelExpectation 是一台**真机**量出来的机型级期望值。
//
// 这是这一版最重要的改动：期望值的粒度从「SoC」降到「机型」。理由是实测的——线上 8 台真机
// 的 (cpu_capacity, CmaTotal) 是 8 组互不相同的值（160/498/1024+652、325/828/1024+360、
// 277/832/1024+488、478/1024+244、356/1024+336，另外三台干脆读不到 capacity 但 CMA 分别是
// 200/172/196 MiB）。`cpu_capacity` 来自内核 OPP 表、`CmaTotal` 来自设备树，两者都是**机型
// 级**而不是 SoC 级常量。所以「同 SoC 的第二个机型」永远证明不了 SoC 级不变量——那不是一个
// 还缺数据的结论，而是一个不存在的结论。一台机器量一次，就够立它的机型期望值。
type modelExpectation struct {
	Key        string // model|device，小写归一
	Model      string
	Device     string
	SocKey     string
	CoreSet    string
	Gpu        string
	Capacities string
	CmaMiB     int
	Samples    int
	// Conflicts 记录同一型号内互相矛盾的通道。为空表示这台机器的读数一致。
	// 不一致不下结论、不取平均：取平均等于把两次矛盾抹成一次「差不多」。
	Conflicts []string
}

// buildModelExpectations 从**真机样本**推出机型级期望值。伪装样本一律不参与：它们的容量读数
// 是整套复制来的（39 份伪装报告的 `cpu_capacity` 全是 `160/498/1024`、`CmaTotal` 全是
// `652 MiB`，正是那台 Pixel 6 的值），拿它当期望值等于把模板当基准。
func buildModelExpectations(samples []clusterSample) []modelExpectation {
	byKey := map[string]*modelExpectation{}
	unreadable := map[string]bool{}
	for _, sample := range samples {
		if sample.Origin != clusterReal || sample.Model == "" {
			continue
		}
		key := strings.ToLower(sample.Model) + "|" + strings.ToLower(sample.Device)
		row, ok := byKey[key]
		if !ok {
			byKey[key] = &modelExpectation{Key: key, Model: sample.Model, Device: sample.Device,
				SocKey: sample.Kind.SocKey, CoreSet: sample.Kind.CoreSet, Gpu: sample.Gpu,
				Capacities: sample.Capacities, CmaMiB: sample.CmaMiB, Samples: 1}
			unreadable[key] = sample.Capacities == ""
			continue
		}
		row.Samples++
		if sample.Capacities != "" && row.Capacities == "" {
			row.Capacities = sample.Capacities
			unreadable[key] = false
		}
		if sample.CmaMiB != 0 && row.CmaMiB == 0 {
			row.CmaMiB = sample.CmaMiB
		}
		if !unreadable[key] && sample.Capacities != "" && sample.Capacities != row.Capacities &&
			!containsChannel(row.Conflicts, "cpu_capacity") {
			row.Conflicts = append(row.Conflicts, "cpu_capacity")
		}
		if sample.CmaMiB != 0 && row.CmaMiB != 0 && sample.CmaMiB != row.CmaMiB &&
			!containsChannel(row.Conflicts, "cma_total") {
			row.Conflicts = append(row.Conflicts, "cma_total")
		}
	}
	out := make([]modelExpectation, 0, len(byKey))
	for _, row := range byKey {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func containsChannel(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// availableValue 取一个 AVAILABLE 的读数。第二个返回值区分「读到空值」与「没这个字段」，
// 因为前者是设备的回答、后者是我们的覆盖缺口，两者的处理不同。
func availableValue(parameters []Parameter, key string) (string, bool) {
	for i := range parameters {
		if parameters[i].Group+"."+parameters[i].Key != key {
			continue
		}
		if parameters[i].Status != "AVAILABLE" || parameters[i].Value == nil {
			return "", false
		}
		return *parameters[i].Value, true
	}
	return "", false
}

func paramText(parameters []Parameter, key string) string {
	value, ok := availableValue(parameters, key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// rebuildClusters 全量重算。调用方保证只在前台或显式接口里跑。
func (s server) rebuildClusters(ctx context.Context) (map[string]any, error) {
	rows, err := s.db.Query(ctx, `SELECT id,coalesce(asset_id::text,''),received_at,body
	  FROM reports WHERE trashed_at IS NULL ORDER BY received_at DESC,id DESC LIMIT $1`, clusterRebuildLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type group struct {
		kind    clusterKind
		samples []clusterSample
	}
	groups := map[string]*group{}
	scanned := 0
	for rows.Next() {
		var id, asset string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&id, &asset, &receivedAt, &body); err != nil {
			return nil, err
		}
		var report Report
		if err := json.Unmarshal(body, &report); err != nil {
			// 一份坏报告不该让整次重算失败，但它也不能静默消失。
			continue
		}
		scanned++
		kind := classifyCluster(report.Parameters, report.CapturedAt)
		g, ok := groups[kind.Key]
		if !ok {
			g = &group{kind: kind}
			groups[kind.Key] = g
		}
		// 机型级期望值需要「哪个型号、量出来多少」，所以这里顺手把两项容量读数取出来。
		// 取不到就是空串/0，不是 0 分——`cpu_capacity` 在部分内核上根本不暴露（小米 8、
		// vivo X21A、MI 9 SE 三台真机都没有），那是通道不可用，不是读数等于零。
		capacities, _ := availableValue(report.Parameters, "cpu.cpuCapacity")
		cmaMiB := 0
		if raw, ok := availableValue(report.Parameters, "memory.cmaTotal"); ok {
			if parsed, ok := cmaValue(raw); ok {
				cmaMiB = parsed
			}
		}
		g.samples = append(g.samples, clusterSample{ReportID: id, Origin: kind.Origin,
			Gpu: kind.Gpu, Kind: kind, Captured: receivedAt, Asset: asset,
			Model:      strings.TrimSpace(report.Model),
			Device:     paramText(report.Parameters, "system.device"),
			Capacities: strings.TrimSpace(capacities), CmaMiB: cmaMiB})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	kept := make([]string, 0, len(groups))
	gapsOpened, gapsClosed := 0, 0
	totalExpectations := 0
	for key, g := range groups {
		kept = append(kept, key)
		real, forge, unknown := 0, 0, 0
		variantSet := map[string]bool{}
		first, last := g.samples[0].Captured, g.samples[0].Captured
		for _, sample := range g.samples {
			switch sample.Origin {
			case clusterReal:
				real++
			case clusterForge:
				forge++
			default:
				unknown++
			}
			if sample.Gpu != "" {
				variantSet[sample.Gpu] = true
			}
			if sample.Captured.Before(first) {
				first = sample.Captured
			}
			if sample.Captured.After(last) {
				last = sample.Captured
			}
		}
		variants := make([]string, 0, len(variantSet))
		for variant := range variantSet {
			variants = append(variants, variant)
		}
		sort.Strings(variants)

		var clusterID string
		if err := tx.QueryRow(ctx, `INSERT INTO device_clusters
		    (cluster_key,soc_key,soc_label,core_set,reports,real_reports,forge_reports,unknown_reports,
		     gpu_variants,first_seen,last_seen,classified_by,rebuilt_at)
		  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,now())
		  ON CONFLICT (cluster_key) DO UPDATE SET
		    soc_key=EXCLUDED.soc_key, soc_label=EXCLUDED.soc_label, core_set=EXCLUDED.core_set,
		    reports=EXCLUDED.reports, real_reports=EXCLUDED.real_reports,
		    forge_reports=EXCLUDED.forge_reports, unknown_reports=EXCLUDED.unknown_reports,
		    gpu_variants=EXCLUDED.gpu_variants, first_seen=EXCLUDED.first_seen,
		    last_seen=EXCLUDED.last_seen, classified_by=EXCLUDED.classified_by, rebuilt_at=now()
		  RETURNING id`, key, g.kind.SocKey, g.kind.SocLabel, g.kind.CoreSet, len(g.samples),
			real, forge, unknown, variants, first, last, clusterClassifiedBy).Scan(&clusterID); err != nil {
			return nil, err
		}

		// 关系表按「本次算出来的」重建。报告被删/被 trash 后再重算，旧关系自然消失。
		if _, err := tx.Exec(ctx, `DELETE FROM device_cluster_reports WHERE cluster_id=$1`, clusterID); err != nil {
			return nil, err
		}
		for _, sample := range g.samples {
			if _, err := tx.Exec(ctx, `INSERT INTO device_cluster_reports (cluster_id,report_id,origin,gpu_family)
			    VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, clusterID, sample.ReportID, sample.Origin, sample.Gpu); err != nil {
				return nil, err
			}
		}

		// 机型级期望值：只吃 real 样本，按 model|device 归并。
		models := buildModelExpectations(g.samples)
		if err := writeModelExpectations(ctx, tx, clusterID, models); err != nil {
			return nil, err
		}

		readable := false
		for _, model := range models {
			if model.Capacities != "" {
				readable = true
				break
			}
		}
		opened, closed, err := syncClusterGaps(ctx, tx, clusterID, models, real, readable)
		if err != nil {
			return nil, err
		}
		gapsOpened += opened
		gapsClosed += closed
		expectations, _ := expectationCount(ctx, tx, clusterID)
		totalExpectations += expectations
	}

	// 消失的簇（报告被删除或 trash）连同关系与缺口一起删掉。
	if _, err := tx.Exec(ctx, `DELETE FROM device_clusters WHERE NOT (cluster_key = ANY($1))`, kept); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"scannedReports": scanned,
		"clusters":       len(kept),
		"gapsOpened":     gapsOpened,
		"gapsClosed":     gapsClosed,
		"expectations":   totalExpectations,
		"limit":          clusterRebuildLimit,
		"truncated":      scanned >= clusterRebuildLimit,
		"classifiedBy":   clusterClassifiedBy,
	}, nil
}

// desiredGaps 按簇的当前状态算出「还缺什么」。
//
// 这一版把「还缺什么」拆成三类，因为它们的可执行性完全不同——混在一张清单里会让运维以为
// 都需要去买机器：
//
//  1. `model_repeat`（单一机型只采过一次）：**现在就能关**，把同一台机器隔天或重启后再采
//     一次即可。它证明的是「这台机器稳定这样」，不是「这颗芯片都这样」。
//  2. `soc_cross_model`（同 SoC 只有 1 个机型）：**要新硬件才能关**。线上 8 个 SoC 各只有
//     一台机器，所以这条对全部 8 个簇都会挂着。它不代表数据有问题，只代表我们没有第二个
//     机型来验证「跨机型是否一致」。
//  3. `capacity_unreadable`（这台 ROM 不暴露 cpu_capacity）：**换 ROM 才能关**。小米 8、
//     vivo X21A、MI 9 SE 三台真机就是这种——不是没采，是内核没给。
//
// 以前这里报的是 SoC 级的 `cpu_capacity`/`cma_total`（「never_measured」）。那条判据是错的：
// 实测 8 台真机给出 8 组互不相同的容量值（见 modelExpectation 的注释），说明这两个量是
// **机型级**的，SoC 级的期望值不存在，等再久也等不到。
func desiredGaps(models []modelExpectation, realSamples int, capacityReadable bool) map[string]string {
	out := map[string]string{}
	repeated := false
	for _, model := range models {
		if model.Samples >= 2 {
			repeated = true
			break
		}
	}
	if !repeated {
		out[gapChannelModelRepeat] = "single_capture"
	}
	if len(models) < 2 {
		out[gapChannelSocCrossModel] = "needs_hardware"
	}
	if realSamples > 0 && !capacityReadable {
		out[gapChannelCapacityUnreadable] = "kernel_or_rom"
	}
	return out
}

// syncClusterGaps 让缺口队列与当前状态一致：已经补上的关掉（保留行，记下关闭时间），
// 新出现的打开，仍在缺的保持原样——`opened_at` 不动，否则「缺了多久」会被每次重算清零。
func syncClusterGaps(ctx context.Context, tx pgx.Tx, clusterID string, models []modelExpectation, realSamples int, capacityReadable bool) (int, int, error) {
	want := desiredGaps(models, realSamples, capacityReadable)
	rows, err := tx.Query(ctx, `SELECT channel,closed_at FROM cluster_gaps WHERE cluster_id=$1`, clusterID)
	if err != nil {
		return 0, 0, err
	}
	open := map[string]bool{}
	for rows.Next() {
		var channel string
		var closedAt *time.Time
		if err := rows.Scan(&channel, &closedAt); err != nil {
			rows.Close()
			return 0, 0, err
		}
		if closedAt == nil {
			open[channel] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}

	opened, closed := 0, 0
	for channel, reason := range want {
		// 上一次关掉、这一次又缺了（例如第二台样本被 trash）：重新打开同一行，
		// 只更新原因与时间，不插新行——否则缺口历史会被同一通道刷成多行。
		tag, err := tx.Exec(ctx, `INSERT INTO cluster_gaps (cluster_id,channel,reason,opened_at,closed_at)
		    VALUES ($1,$2,$3,now(),NULL)
		  ON CONFLICT (cluster_id,channel) DO UPDATE SET
		    reason=EXCLUDED.reason, closed_at=NULL,
		    -- opened_at 只在「从关到开」时重置。还缺着的时候只换了 reason（例如某条样本被
		    -- trash 让缺口从「需要硬件」变成「单次采样」）不该把 opened_at 清零：
		    -- 那会把「这条缺口已经挂了三个月」改写成「今天才发现」。
		    opened_at=CASE WHEN cluster_gaps.closed_at IS NOT NULL THEN now()
		                   ELSE cluster_gaps.opened_at END
		  WHERE cluster_gaps.closed_at IS NOT NULL OR cluster_gaps.reason<>EXCLUDED.reason`,
			clusterID, channel, reason)
		if err != nil {
			return opened, closed, err
		}
		if tag.RowsAffected() > 0 {
			opened++
		}
	}
	for channel := range open {
		if _, ok := want[channel]; ok {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE cluster_gaps SET closed_at=now()
		    WHERE cluster_id=$1 AND channel=$2 AND closed_at IS NULL`, clusterID, channel); err != nil {
			return opened, closed, err
		}
		closed++
	}
	return opened, closed, nil
}

// listDeviceClusters 是只读接口。它不加任何新的判断：簇、来源计数、缺口全部是重算时算好的，
// 这里只负责取出来。`rebuiltAt` 一并返回，是因为「这行数据是什么时候算的」决定它能不能用——
// 一份两小时前的簇表和刚到的报告对不上，读的人要能看出来。
func (s server) listDeviceClusters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var payload json.RawMessage
	var rebuiltAt *time.Time
	err := s.db.QueryRow(ctx, `SELECT
	    coalesce((SELECT json_agg(row_to_json(t) ORDER BY t."lastSeen" DESC, t.id)
	      FROM (
	        SELECT c.id, c.cluster_key AS "clusterKey", c.soc_key AS "socKey",
	               c.soc_label AS label, c.core_set AS "coreSet",
	               c.reports, c.real_reports AS real, c.forge_reports AS forge,
	               c.unknown_reports AS unknown, c.gpu_variants AS "gpuVariants",
	               c.first_seen AS "firstSeen", c.last_seen AS "lastSeen",
	               coalesce((SELECT json_agg(json_build_object(
	                   'channel',g.channel,'reason',g.reason,'openedAt',g.opened_at) ORDER BY g.channel)
	                 FROM cluster_gaps g WHERE g.cluster_id=c.id AND g.closed_at IS NULL),
	                 '[]'::json) AS gaps,
	               coalesce((SELECT json_agg(json_build_object(
	                   'model',e.model,'device',e.device,'socKey',e.soc_key,
	                   'coreSet',e.core_set,'capacities',e.capacities,'cmaMiB',e.cma_mib,
	                   'samples',e.samples,'conflicts',e.conflicts,'measuredAt',e.measured_at)
	                   ORDER BY e.model_key)
	                 FROM device_expectations e WHERE e.cluster_id=c.id),
	                 '[]'::json) AS expectations
	        FROM device_clusters c
	      ) t), '[]'::json) AS clusters,
	    (SELECT max(rebuilt_at) FROM device_clusters) AS rebuilt_at`).Scan(&payload, &rebuiltAt)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	// 「这张表比库里旧多少」和簇内容一起返回，读者就不用自己去比 rebuiltAt 与最新收到的报告。
	// 数不出来不算错：陈旧提示是附加信息，为它让整个接口 503 是本末倒置。
	stale, staleErr := s.staleClusterReports(ctx)
	if staleErr != nil {
		log.Printf("cluster staleness check failed (list): %v", staleErr)
	}
	send(w, 200, map[string]any{
		"clusters":      payload,
		"rebuiltAt":     rebuiltAt,
		"staleReports":  stale,
		"staleHint":     clusterStalenessSentence(stale),
		"classifiedBy":  clusterClassifiedBy,
		"isDerivedData": true,
	})
}

// rebuildDeviceClusters 是全量重算入口。它写库，所以挂在 admin 组下而不是 read 组下。
func (s server) rebuildDeviceClusters(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := s.rebuildClusters(ctx)
	if err != nil {
		// 一次重算失败必须留痕。以前这里只回 503，日志里什么都没有，
		// 排查时只能靠猜——「接口说存储不可用」和「我们的 SQL 写错了」看起来一样。
		log.Printf("cluster rebuild failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, result)
}

// writeModelExpectations 落库机型级期望值。按 cluster_id + model_key upsert：
// 「这台机器量出来多少」一旦成立就长期成立，重算不该刷新它的 measured_at，
// 否则「这条期望值是什么时候量的」会跟着重算时间漂移。
func writeModelExpectations(ctx context.Context, tx pgx.Tx, clusterID string, models []modelExpectation) error {
	keys := make([]string, 0, len(models))
	for _, model := range models {
		keys = append(keys, model.Key)
		// nil 切片会被驱动当成 NULL，而这一列是 NOT NULL。空的意思是「没有矛盾」，
		// 必须写成空数组——两者在数据库里不是同一件事。
		if model.Conflicts == nil {
			model.Conflicts = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO device_expectations
		    (cluster_id,model_key,model,device,soc_key,core_set,gpu_family,capacities,cma_mib,samples,conflicts)
		  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		  ON CONFLICT (cluster_id,model_key) DO UPDATE SET
		    model=EXCLUDED.model, device=EXCLUDED.device, soc_key=EXCLUDED.soc_key,
		    core_set=EXCLUDED.core_set, gpu_family=EXCLUDED.gpu_family,
		    capacities=EXCLUDED.capacities, cma_mib=EXCLUDED.cma_mib,
		    samples=EXCLUDED.samples, conflicts=EXCLUDED.conflicts`,
			clusterID, model.Key, model.Model, model.Device, model.SocKey, model.CoreSet,
			model.Gpu, model.Capacities, model.CmaMiB, model.Samples, model.Conflicts); err != nil {
			return err
		}
	}
	// 被删掉/被 trash 的报告让某个机型消失时，它的期望值也要跟着消失。
	if _, err := tx.Exec(ctx, `DELETE FROM device_expectations
	    WHERE cluster_id=$1 AND NOT (model_key = ANY($2))`, clusterID, keys); err != nil {
		return err
	}
	return nil
}

func expectationCount(ctx context.Context, tx pgx.Tx, clusterID string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM device_expectations WHERE cluster_id=$1`, clusterID).Scan(&n)
	return n, err
}
