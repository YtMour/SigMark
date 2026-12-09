package main

import (
	"context"
	"fmt"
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
	//
	// **它会撞上。** 报告库默认长期保留，语料只会越来越多，「一个数量级余量」不是永久承诺，
	// 所以上限必须自己会说话：撞上时响应里要有 truncated，并且要说清丢的是哪一端。
	scoreSnapshotMaxReports = 1000
	// scoreSnapshotOrder 是这条查询的排序方向。ASC 是**故意保留**的。
	//
	// 改成 DESC 会让同一批报告在两次运行之间换一批（旧的那批掉出窗口），而
	// 「一次判决口径改动前后的 A/B」比的正是同一批——排序方向是复算口径的一部分，
	// 要不要改是产品决定，不是修 bug。这里只把方向写进响应，让读者自己核对：
	// 方向是 ASC 时，撞上 LIMIT 丢的是**最新**的报告。
	scoreSnapshotOrder = "received_at asc, id asc"
)

// scoreSnapshotSQLAll / scoreSnapshotSQLIDs 是两种请求形状的查询文本。
//
// 抽成常量只为一件事：让「上限多取一行」与「排序方向」可被测试逐字核对。
// 写在 handler 里的话，`limit $1` 到底传了 1000 还是 1001 只有跑起来才知道，
// 而跑起来需要库——这正是当初「ASC + LIMIT 1000 丢最新」能活下来的条件。
const (
	scoreSnapshotSQLAll = `select id::text, body from reports where trashed_at is null
		order by received_at, id limit $1`
	scoreSnapshotSQLIDs = `select id::text, body from reports where trashed_at is null and id = any($1::uuid[])
		order by received_at, id limit $2`
)

// scoreSnapshotProbe 是一次快照查询的（SQL, 参数）。
//
// 上限**永远多取一行**：只有多取一行，才能把「库里正好这么多」与「被截断」分开。
// 上限本身不写进 SQL 文本，而是当参数传——写死的话，改常量而忘改文本的那一天，
// 截断判定会永远为假，而那时候没有任何东西会报错。
func scoreSnapshotProbe(ids []string) (string, []any) {
	probeLimit := scoreSnapshotMaxReports + 1
	if len(ids) > 0 {
		return scoreSnapshotSQLIDs, []any{ids, probeLimit}
	}
	return scoreSnapshotSQLAll, []any{probeLimit}
}

// scoreSnapshotScan 是「这次快照覆盖了库里哪一段」的自述。**截断必须是显式的。**
//
// ## 它修的是什么
//
// `{"all":true}` 的排序是 received_at ASC。撞上 LIMIT 时被砍掉的是**最新**的报告，
// 而旧响应只有一个 `n`——运维读到的是「全量复算过了」，实际算的是一批旧数据。
// 这是台账 N 类：验证方法自己在骗人。A/B 的结论于是写成「新口径没让任何一份改变」，
// 而真正会变的那几份根本没进窗口。
//
// ## 为什么不改成 DESC
//
// 见 scoreSnapshotOrder：方向属于既有复算口径。改了会把「同一批」换成另一批，
// 那是产品决定。这里只把事实说清：**最早 N 份**、**最新的没算**。
type scoreSnapshotScan struct {
	Truncated bool   `json:"truncated"`
	ScanLimit int    `json:"scanLimit"`
	OrderedBy string `json:"orderedBy"`
	// Note 是给人读的那句话。没截断时为空——恒存在的好消息会被读成装饰。
	Note string `json:"note"`
}

// scoreSnapshotScanOf 是纯函数：给定抓到的行数（上限+1 的探测查询结果）与请求形状，
// 产出截断判定与那句必须读的话。
func scoreSnapshotScanOf(byIDs bool, fetched, limit int) scoreSnapshotScan {
	scan := scoreSnapshotScan{
		Truncated: fetched > limit,
		ScanLimit: limit,
		OrderedBy: scoreSnapshotOrder,
	}
	switch {
	case !scan.Truncated:
		return scan
	case byIDs:
		scan.Note = fmt.Sprintf(
			"ids 超过一次上限 %d：只算了按 %s 排序的前 %d 份，请求里其余的 id 这次**没有结果**；"+
				"那不是「库里没有这份报告」。", limit, scoreSnapshotOrder, limit)
	default:
		scan.Note = fmt.Sprintf(
			"截断了：all=true 取的是按 %s 排序的**最早** %d 份，库里**最新的报告没有算**。"+
				"所以这份快照回答的是「旧的那一批按当前口径算成什么样」，不是「现在全量怎么算」。"+
				"要核对最新的一批，请用 ids 显式点名。", scoreSnapshotOrder, limit)
	}
	return scan
}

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
		score := scoreReportDocument(input.Report)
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
	// 「设备变了」和「查询顺序变了」长得一模一样。方向与上限见 scoreSnapshotOrder /
	// scoreSnapshotProbe：上限多取一行，截断才判得出来。
	query, args := scoreSnapshotProbe(request.IDs)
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
	// 截断判定必须用「取回来几行」，而且要在裁掉探测行**之前**算：
	// 先裁再数的话，1001 行与 1000 行会长得一模一样，truncated 就永远为假。
	fetched := len(inputs)
	scan := scoreSnapshotScanOf(len(request.IDs) > 0, fetched, scoreSnapshotMaxReports)
	if fetched > scoreSnapshotMaxReports {
		// 第 1001 行只是「还有更多」的证据，不进判定——它本来就不该被算分。
		inputs = inputs[:scoreSnapshotMaxReports]
	}
	snapshot := scoreSnapshotOf(inputs)
	send(w, 200, scoreSnapshotBody(snapshot, scan))
}

// scoreSnapshotBody 组装响应体。
//
// 抽出来只有一个理由：让「响应里到底有哪些字段」可被测试。测试里手抄一份 map 等于
// 什么都没测——把 handler 那一侧的 truncated 删掉，抄的那份照样绿。
// 空结果也必须是**明确的空数组**，而不是缺字段：调用方要能区分
// 「库里没有报告」与「这个端点坏了」。
func scoreSnapshotBody(rows []scoreSnapshotRow, scan scoreSnapshotScan) map[string]any {
	return map[string]any{
		"schema":    scoreSnapshotSchema,
		"n":         len(rows),
		"truncated": scan.Truncated,
		"scanLimit": scan.ScanLimit,
		"orderedBy": scan.OrderedBy,
		"note":      scan.Note,
		"reports":   rows,
	}
}
