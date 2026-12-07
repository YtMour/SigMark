package main

// 通道覆盖矩阵（v1.5 第 11 条）：一条通道在这批设备上到底采不采得到，以及采不到要不要紧。
//
// 这个接口存在的理由是一句真实的提问：ROM 团队问「这条通道我采不到，要紧吗」。
// 现有接口只能回答一半——`RESTRICTED` 说明系统拒绝了这次读取，但它不说这条通道在判定里
// 占多少分量。于是一个「被系统性阻断、却在判定里很吃重」的通道，和一条「谁都没有、
// 也谁都不看」的通道，在界面上长得一模一样。
//
// 两个刻意的取舍：
//
//  1. blocked 与 unarchived 必须分开。前者是权限/ROM 策略能解决的事（下一版 ROM 也许能开）；
//     后者是「这个字段集里根本没有这条通道」（App 版本问题，改 ROM 一点用都没有）。
//     把两者混成一个「不可用」，会让团队去修一个改不动的东西。
//
//  2. 聚合在 SQL 里做。现在库里 51 份报告、每份 ~212 条参数，拉进 Go 里数完全没问题；
//     但这一步是「每加一份报告就多 212 行」的形状，等库到几千份时它就是一次全表读进内存。
//     jsonb_array_elements 在数据库里数完只回几十行，代价与库大小无关。
//
// 判定的口径写在 coverageJudgedKeys 里：它是 score.go 与 profileSignals 的镜像，
// 不是第二套判定规则。镜像会漂，所以有一个测试逐条断言这些 key 都存在于字段字典里。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// 通道覆盖的判定阈值。80% 是「基本都采到了」，20% 是「基本都采不到」。
	// 阈值是给人的分界线，不是统计结论：它就是让人一眼看出该不该动手。
	coverageHealthyFloor = 0.8
	coverageBlockedFloor = 0.2

	coverageHealthy    = "healthy"
	coverageDegraded   = "degraded"
	coverageBlocked    = "blocked"
	coverageUnarchived = "unarchived"

	// coverageSampleMax 与 pageLimit 的上限一致。
	coverageSampleMax = 200

	coverageWeightDirect   = "判定输入（score.go 直接读取）"
	coverageWeightEvidence = "判定输入（profileSignals 证据行）"
	coverageWeightUnused   = "不参与判定"

	// coverageSampleDefault 是矩阵的默认抽样数：pageLimit 的上限是 200，与列表分页同一个上限，
	// 不另设第二套边界。
	coverageSampleDefault = coverageSampleMax

	coverageNoteSample = "比例的分母是这次抽样的报告数，不是总体：报告还少的时候（尤其是只有几份），一个 100% 和一个 0% 都可能只是这几份的巧合。"
	coverageNoteStatus = "blocked 与 unarchived 是两种完全不同的问题：blocked 是系统/策略拒绝了读取（改 ROM 或 SELinux 可能能开），unarchived 是这份报告的字段集里根本没有这条通道（要升级 App 的字段集，改 ROM 没用）。"
	coverageNoteWeight = "判定权重来自当前代码里的判定输入清单；它是镜像，不是第二套判定。清单漂移会被单元测试拦住。"
)

// coverageJudgedKeys 是「会移动 band 或 value 的通道」的镜像。
//
// 直接读取的来自 scoreDirectChannels（不复制，直接引用），证据行来自 profileSignals
// 引用的那些键（机型、设备、SoC、核集、容量、GPU、环境轴）。这里只做分类，不做判定。
func coverageJudgedKeys() map[string]string {
	judged := make(map[string]string, 64)
	for _, key := range scoreDirectChannels {
		judged[key] = coverageWeightDirect
	}
	for _, key := range coverageEvidenceChannels {
		if _, seen := judged[key]; !seen {
			judged[key] = coverageWeightEvidence
		}
	}
	return judged
}

// coverageEvidenceChannels 是 profileSignals 证据行里出现过的通道。
// 与 scoreDirectChannels 分开列，是因为它们的语义不同：一个「直接进判定公式」，
// 一个「作为证据被引用、再进公式」。合并成一类会让读者以为它们的分量一样。
var coverageEvidenceChannels = []string{
	"system.model",
	"system.device",
	"system.brand",
	"system.manufacturer",
	"system.product",
	"system.propertyModel",
	"system.propertyDevice",
	"system.socModel",
	"system.board",
	"cpu.hardware",
	"system.hardwareSku",
	"cpu.cpuParts",
	"cpu.cpuCapacity",
	"cpu.cores",
	"memory.cmaTotal",
	"memory.totalRam",
	"runtime.glesRenderer",
	"runtime.glesProbeVersion",
	"environment.overlayDeviceCodename",
	"system.selinux",
	"system.selinuxPolicy",
	"environment.verifiedBoot",
	"environment.selinuxDomain",
	// 字段集 32–34 的三条：它们都是 hardware_declaration_conflict 的证据行，
	// 缺了它们这份矩阵会说「不参与判定」，而那些通道恰恰能压到 band D。
	//
	// 这三条是**加字段时最容易漏登记**的一类：漏了不会让任何测试变红，
	// 只会让运维看着矩阵以为「这三条不重要」。TestCoverageJudgedCoversEvidenceRows 钉住它。
	"environment.kernelProvenance",
	"environment.selinuxVendorEvidence",
	"environment.fileIntegrity",
}

// coverageVerdict 是纯函数：给定四个计数，返回这一行该怎么读。
//
// seen 是「这份报告里出现过这一行」的数量（不论状态），missing 是「根本没这一行」。
// 判 unarchived 优先于判 blocked：一条通道如果 90% 的报告里压根没有它，
// 那剩下的 10% 里被拒几次都不重要——问题出在字段集，不在权限。
func coverageVerdict(available, seen, sampled int) string {
	if sampled <= 0 {
		return coverageUnarchived
	}
	seenRate := float64(seen) / float64(sampled)
	if seenRate < coverageBlockedFloor {
		return coverageUnarchived
	}
	rate := float64(available) / float64(sampled)
	switch {
	case rate >= coverageHealthyFloor:
		return coverageHealthy
	case rate >= coverageBlockedFloor:
		return coverageDegraded
	default:
		return coverageBlocked
	}
}

// availabilityRate 保留三位小数：给前端一个稳定的小数，不在前端重算比例。
func availabilityRate(available, sampled int) float64 {
	if sampled <= 0 {
		return 0
	}
	rate := float64(available) / float64(sampled)
	return float64(int(rate*1000+0.5)) / 1000
}

// ---------------------------------------------------------------------------
// 查询
// ---------------------------------------------------------------------------

type coverageFilter struct {
	Model string
	Soc   string
	Limit int
}

type coverageSampled struct {
	Reports   int   `json:"reports"`
	Models    int   `json:"models"`
	FieldSets []int `json:"fieldSets"`
}

type coverageKey struct {
	Key              string  `json:"key"`
	Available        int     `json:"available"`
	Restricted       int     `json:"restricted"`
	Unavailable      int     `json:"unavailable"`
	Missing          int     `json:"missing"`
	Seen             int     `json:"seen"`
	AvailabilityRate float64 `json:"availabilityRate"`
	ScoringWeight    string  `json:"scoringWeight"`
	Verdict          string  `json:"verdict"`
}

type coverageGroup struct {
	Group string        `json:"group"`
	Keys  []coverageKey `json:"keys"`
}

type channelCoverage struct {
	Sampled          coverageSampled `json:"sampled"`
	Groups           []coverageGroup `json:"groups"`
	BlockedButScored []string        `json:"blockedButScored"`
	Notes            []string        `json:"notes"`
}

// coverageSampleSQL 选样本。model 用 strpos(lower(...)) 而不是 LIKE，理由与机型参考指纹
// 一致：q 已经小写化，不需要在 SQL 里再做一次函数调用，且 % 与 _ 不会变成通配符。
//
// soc 过滤刻意是「整份报告文本包含这个字符串」，不是精确的 SoC 归属：报告本身不存
// socKey，归属在簇里算。用一个宽松过滤把范围缩小，再在 notes 里说明它是近似，
// 比在这里偷偷重建一套归属规则诚实。
func coverageSampleSQL(filter coverageFilter) (string, []any) {
	clauses := []string{"trashed_at IS NULL"}
	args := make([]any, 0, 3)
	if filter.Model != "" {
		args = append(args, strings.ToLower(filter.Model))
		clauses = append(clauses, fmt.Sprintf(
			"(strpos(lower(coalesce(body->>'model','')),$%d)>0 OR strpos(lower(coalesce(body->>'device','')),$%d)>0)",
			len(args), len(args)))
	}
	if filter.Soc != "" {
		args = append(args, strings.ToLower(filter.Soc))
		clauses = append(clauses, fmt.Sprintf("strpos(lower(body::text),$%d)>0", len(args)))
	}
	args = append(args, filter.Limit)
	// 样本 CTE 必须带上 body：聚合要在 LATERAL 里展开 body->'parameters'，
	// 只选 id 的 CTE 会在那里报「column s.body does not exist」。
	return `SELECT id, body FROM reports WHERE ` + strings.Join(clauses, " AND ") +
		` ORDER BY received_at DESC LIMIT $` + strconv.Itoa(len(args)), args
}

// coverageAggregateSQL 在库里把参数数成「每 key 四态」。没有这一步，51 份 × 212 条
// 就是一万多行进 Go；有了它，回来的是几十行。
const coverageAggregateSQL = `WITH sampled AS (%s),
  rows AS (
    SELECT s.id, p->>'group' AS grp, p->>'key' AS key, p->>'status' AS status
      FROM sampled s, LATERAL jsonb_array_elements(coalesce(s.body->'parameters','[]'::jsonb)) p
  )
  SELECT grp, key,
         count(*) FILTER (WHERE status='AVAILABLE') AS available,
         count(*) FILTER (WHERE status='RESTRICTED') AS restricted,
         count(*) FILTER (WHERE status NOT IN ('AVAILABLE','RESTRICTED')) AS unavailable
    FROM rows GROUP BY grp, key ORDER BY grp, key`

// coverageSampleInfoSQL 只统计样本本身，不再回查 reports：
// 样本 CTE 已经带 body，回查一次等于把同一批行读两遍。
// models 的计数排除空串——「没记机型」不是一个机型，把它算进去会让分子虚高。
const coverageSampleInfoSQL = `WITH sampled AS (%s)
  SELECT count(*) AS reports,
         count(DISTINCT coalesce(body->>'model','')) FILTER (WHERE coalesce(body->>'model','')<>'') AS models,
         array_agg(DISTINCT coalesce((body->>'fieldSetVersion')::int,0)) AS field_sets
    FROM sampled`

func coverageFilterFromQuery(model, soc string, limit int) (coverageFilter, bool) {
	filter := coverageFilter{Model: strings.TrimSpace(model), Soc: strings.TrimSpace(soc), Limit: limit}
	const coverageFilterChars = 80
	if !textValid(filter.Model, coverageFilterChars) || !textValid(filter.Soc, 40) {
		return coverageFilter{}, false
	}
	return filter, true
}

// coverageDB 让 HTTP 处理器与集成测试跑同一段 SQL（与机型参考指纹用的是同一种接口形状）。
type coverageDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// loadChannelCoverage 是这份矩阵的全部逻辑。seq 里只保存「已经写在方案里的顺序」，
// 输出顺序稳定，前端不必自己排。
func loadChannelCoverage(ctx context.Context, db coverageDB, filter coverageFilter) (channelCoverage, error) {
	sampleSQL, sampleArgs := coverageSampleSQL(filter)
	var info coverageSampled
	var rawFieldSets []int32
	if err := db.QueryRow(ctx, fmt.Sprintf(coverageSampleInfoSQL, sampleSQL), sampleArgs...).
		Scan(&info.Reports, &info.Models, &rawFieldSets); err != nil {
		return channelCoverage{}, err
	}
	info.FieldSets = make([]int, 0, len(rawFieldSets))
	for _, version := range rawFieldSets {
		info.FieldSets = append(info.FieldSets, int(version))
	}
	sort.Ints(info.FieldSets)

	counts := make(map[string]map[string]*coverageKey, len(dossierGroups))
	rows, err := db.Query(ctx, fmt.Sprintf(coverageAggregateSQL, sampleSQL), sampleArgs...)
	if err != nil {
		return channelCoverage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var group, key string
		var available, restricted, unavailable int
		if err := rows.Scan(&group, &key, &available, &restricted, &unavailable); err != nil {
			return channelCoverage{}, err
		}
		entry := counts[group]
		if entry == nil {
			entry = make(map[string]*coverageKey)
			counts[group] = entry
		}
		entry[key] = &coverageKey{Key: key, Available: available, Restricted: restricted, Unavailable: unavailable}
	}
	if err := rows.Err(); err != nil {
		return channelCoverage{}, err
	}

	judged := coverageJudgedKeys()
	coverage := channelCoverage{
		Sampled: info,
		Groups:  make([]coverageGroup, 0, len(dossierGroups)),
		Notes:   []string{},
	}
	blocked := make([]string, 0, 8)
	// 按字段字典的顺序输出组，与归档页、romcheck 一致：同一个库在两个界面里顺序不同，
	// 会让人以为是两份数据。
	for _, group := range dossierGroups {
		entries := counts[group]
		if len(entries) == 0 {
			continue
		}
		keys := make([]coverageKey, 0, len(entries))
		for _, entry := range entries {
			seen := entry.Available + entry.Restricted + entry.Unavailable
			entry.Seen = seen
			entry.Missing = clampMissing(info.Reports, seen)
			entry.AvailabilityRate = availabilityRate(entry.Available, info.Reports)
			entry.Verdict = coverageVerdict(entry.Available, seen, info.Reports)
			weight, ok := judged[group+"."+entry.Key]
			if !ok {
				weight = coverageWeightUnused
			}
			entry.ScoringWeight = weight
			if entry.Verdict == coverageBlocked && ok {
				blocked = append(blocked, group+"."+entry.Key)
			}
			keys = append(keys, *entry)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].Verdict != keys[j].Verdict {
				// blocked 排最前面：这一栏就是给人「该修哪个」看的。
				return coverageRank(keys[i].Verdict) < coverageRank(keys[j].Verdict)
			}
			return keys[i].Key < keys[j].Key
		})
		coverage.Groups = append(coverage.Groups, coverageGroup{Group: group, Keys: keys})
	}
	sort.Strings(blocked)
	coverage.BlockedButScored = blocked
	coverage.Notes = append(coverage.Notes, coverageNoteStatus, coverageNoteWeight)
	if info.Reports < 20 {
		coverage.Notes = append(coverage.Notes, coverageNoteSample)
	}
	if filter.Soc != "" {
		coverage.Notes = append(coverage.Notes,
			"SoC 过滤是「报告文本里包含这个字符串」的近似匹配：报告不存 socKey，归属是在簇里算的。用它缩小范围可以，别拿它当归属结论。")
	}
	return coverage, nil
}

func coverageRank(verdict string) int {
	switch verdict {
	case coverageBlocked:
		return 0
	case coverageDegraded:
		return 1
	case coverageUnarchived:
		return 2
	default:
		return 3
	}
}

func (s server) fieldCoverage(w http.ResponseWriter, r *http.Request) {
	limit, ok := pageLimit(w, r)
	if !ok {
		return
	}
	// pageLimit 的默认值是 50（那是列表分页的习惯），但矩阵的默认样本应当是「尽量全」：
	// 少抽一份报告，可用率的分母就少一分，而读者会把它当成总体比例。
	// 只有调用方显式给了 limit 才尊重它。
	if strings.TrimSpace(r.URL.Query().Get("limit")) == "" {
		limit = coverageSampleDefault
	}
	filter, ok := coverageFilterFromQuery(r.URL.Query().Get("model"), r.URL.Query().Get("soc"), limit)
	if !ok {
		fail(w, 400, "invalid_query")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	coverage, err := loadChannelCoverage(ctx, s.db, filter)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, coverage)
}

// clampMissing 夹紧「缺失数」：同一 key 在一份报告里出现两次时 seen 会大于报告数，
// 缺失数不能是负数（矩阵上会印出「尚无报告 -2」这种自相矛盾的格子）。
//
// 写成函数而不是内联，是因为它是这一层唯一一条**没有断言**的算术：2026-12-08 的守卫审计
// 指出，把这三行删掉，`go test -run TestCoverage` 全绿。现在它有一个能失败的最小用例。
func clampMissing(reports, seen int) int {
	missing := reports - seen
	if missing < 0 {
		return 0
	}
	return missing
}