package main

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 一次请求给出多份报告的判定。
//
// ## 为什么需要这个端点
//
// 核对一次判定口径的改动要问 **75 份**报告，而 admin 路由自带 `rate.NewLimiter(6, 20)`
// 的限流（main.go 的 admin.Use）。逐条取是 13.8 秒；并发一开就 429——实测 2026-12-08：
// 75 并发里 55 份被拒。这不是把并发调小能解决的问题，是**往返次数**本身就太多。
//
// 这条端点把 N 次往返变成 1 次：判定本来就在服务端实时算（不落库），一次查询读完 body
// 就能把整批算出来。采集侧从 13.8 秒降到 0.2 秒量级。
//
// ## 它刻意不做的事
//
//   - **不缓存**：判定每次实时算，缓存只会制造「同一份报告两个结论」。
//   - **不写**：只读端点。挂在 admin 组里，是因为它读的是全库而不是某一台设备。
//   - **不分页**：它的用途是做横切快照；要看单份细节请走 reports / device-profile。

const (
	scoreSnapshotSchema = "sigmark-score-snapshot/1"
	// 一次最多算多少份。语料现在 75 份，留一个数量级余量，挡住被误用成「全库导出」。
	scoreSnapshotMaxReports = 1000
)

// scoreSnapshotRow 是一份报告在快照里的样子。
//
// 字段名与采集脚本写出的快照逐字一致，两边可以直接 diff——**同一个形状**是「比对」
// 能成立的前提。
type scoreSnapshotRow struct {
	ID         string   `json:"id"`
	Value      *int     `json:"value"`
	Band       string   `json:"band"`
	Coverage   float64  `json:"coverage"`
	Decisive   bool     `json:"decisive"`
	Deductions []string `json:"deductions"`
	Gaps       []string `json:"gaps"`
}

type scoreSnapshotInput struct {
	ID     string
	Report Report
}

// scoreSnapshotOf 是纯函数：输入 (id, body)，输出快照行。
//
// 判定走的是与 device-profile / accuracy 完全同一条入口
// （buildDeviceScoreForFieldSet），不另写一份——否则「快照说 A、页面说 B」只是时间问题。
func scoreSnapshotOf(inputs []scoreSnapshotInput) []scoreSnapshotRow {
	out := make([]scoreSnapshotRow, 0, len(inputs))
	for _, input := range inputs {
		score := buildDeviceScoreForFieldSet(input.Report.Parameters,
			profileSignals(input.Report.Parameters), input.Report.CapturedAt, input.Report.FieldSetVersion)
		deductions := []string{}
		for _, axis := range score.Axes {
			for _, deduction := range axis.Deductions {
				deductions = append(deductions, deduction.Code+":"+strconv.Itoa(deduction.Points))
			}
		}
		sort.Strings(deductions)
		gaps := []string{}
		for _, gap := range score.Undetermined {
			gaps = append(gaps, gap.Axis+":"+gap.Reason+":"+strings.Join(gap.Keys, ","))
		}
		sort.Strings(gaps)
		out = append(out, scoreSnapshotRow{
			ID: input.ID, Value: score.Value, Band: score.Band,
			Coverage: score.Coverage, Decisive: score.Decisive,
			Deductions: deductions, Gaps: gaps,
		})
	}
	return out
}

// scoreSnapshotHandler 只读：给一份 JSON 请求，回一份快照。
//
// 请求体两种形状：`{"all":true}` 取全部活跃报告，或 `{"ids":[...]}` 取指定几份。
// 两个都给时以 ids 为准（显式列表比开关更具体）；分不清就不猜，按 ids 走。
func (s server) scoreSnapshotHandler(w http.ResponseWriter, r *http.Request) {
	var request struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if err := decodeStrict(http.MaxBytesReader(w, r.Body, 64<<10), &request); err != nil {
		fail(w, 400, "invalid_snapshot_request")
		return
	}
	// `{}`（既没 ids 也没 all）返回 400，而不是悄悄给出全库：一个"我什么都没要"的请求
	// 拿到 75 份报告的判定，是那种事后没人会想到去查的默认值。
	if !request.All && len(request.IDs) == 0 {
		fail(w, 400, "invalid_snapshot_request")
		return
	}
	for _, id := range request.IDs {
		if !requestPattern.MatchString(id) {
			fail(w, 400, "invalid_report_id")
			return
		}
	}
	// 没有库就明确失败，而不是让 pgx 空指针 panic：一个 panic 会变成 500 + 一屏堆栈，
	// 运维看到的是「服务炸了」，而事实是「这份部署没连库」。与 login / challenge 同一口径。
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	// 顺序固定为 (received_at, id)：**两次快照必须可比**，而 map 与无序查询会让
	// 「设备变了」和「查询顺序变了」长得一模一样。
	query := `select id::text, body from reports where trashed_at is null
		order by received_at, id limit $1`
	args := []any{scoreSnapshotMaxReports}
	if len(request.IDs) > 0 {
		query = `select id::text, body from reports where trashed_at is null and id = any($1::uuid[])
			order by received_at, id limit $2`
		args = []any{request.IDs, scoreSnapshotMaxReports}
	}
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	inputs := []scoreSnapshotInput{}
	for rows.Next() {
		var input scoreSnapshotInput
		if err := rows.Scan(&input.ID, &input.Report); err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		inputs = append(inputs, input)
	}
	if err := rows.Err(); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	snapshot := scoreSnapshotOf(inputs)
	// 空结果也必须是一个**明确的空数组**，而不是缺字段——调用方要能区分
	// 「库里没有报告」与「这个端点坏了」。
	send(w, 200, map[string]any{
		"schema":  scoreSnapshotSchema,
		"n":       len(snapshot),
		"reports": snapshot,
	})
}