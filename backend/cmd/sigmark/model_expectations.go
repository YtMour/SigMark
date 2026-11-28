package main

// 机型参考指纹的只读接口（v1 验收第 4 条：按机型查询参考指纹时，返回的每一条都是 origin=real）。
//
// 这个文件只做「读」：device_expectations 是重算时从真机样本推出来的派生数据，这里不重算、
// 不补写、不修正。它要回答的问题很窄：给定一个机型名或设备代号，这台机器量出来的
// (cpu_capacity, CmaTotal) 是多少，以及读者凭什么相信这条读数。
//
// 为什么不在这一层再过滤一次 origin：表里没有 origin 列，因为期望值只能由 origin=real 的
// 样本产生（buildModelExpectations 在写入前就把 forge/unknown 丢掉了）。但「表里只可能有
// real」是写入侧的性质，读的一侧看不见它。接口显式带 origin:"real" 是把这条保证写在
// 消费者看得见的地方：调用方不需要知道 device_expectations 是怎么算出来的，也不需要
// 反查 device_cluster_reports 才能相信一条参考指纹；如果哪天推导规则变了，origin 字段
// 会跟着改，而不是让调用方按旧假设继续用。

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// 机型名/设备代号是自由文本，80 与报告搜索的 q 上限一致；SoC id 是登记表键，
	// 长度上限 40 足够覆盖「未登记 SoC 用声明原文小写」的情况。
	modelExpectationQueryChars = 80
	modelExpectationSocChars   = 40
)

// modelExpectationFilter 是解析并去空白后的查询条件。空串表示「这一维不过滤」，
// 而不是「匹配空值」——两者在 SQL 里必须分开，否则无参数请求会返回空列表。
type modelExpectationFilter struct {
	Q   string
	Soc string
}

func parseModelExpectationFilter(q, soc string) (modelExpectationFilter, bool) {
	filter := modelExpectationFilter{Q: strings.TrimSpace(q), Soc: strings.TrimSpace(soc)}
	if !textValid(filter.Q, modelExpectationQueryChars) || !textValid(filter.Soc, modelExpectationSocChars) {
		return modelExpectationFilter{}, false
	}
	return filter, true
}

// modelExpectationPredicate 把过滤条件变成带占位符的 WHERE 片段。
//
// 句子的顺序与参数下标绑定（$1 是 soc、$2 是 q），所以两段条件共用同一个参数列表；
// 分开拼 SQL 字符串会让 q 落到 soc 的占位符上，而这种错误在空结果里看不出来。
func modelExpectationPredicate(filter modelExpectationFilter) (string, []any) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if filter.Soc != "" {
		args = append(args, filter.Soc)
		clauses = append(clauses, fmt.Sprintf("e.soc_key=$%d", len(args)))
	}
	if filter.Q != "" {
		// q 在 Go 侧先转小写，SQL 侧只需要 lower(model)/lower(device)。不把 lower() 写进
		// 参数里是为了让同一段 SQL 对大小写不同的 q 只编译一次；匹配的是「包含」而不是
		// 前缀，因为设备代号常被写成 `MI 8` / `mi 8` / `dipper` 三种。
		args = append(args, strings.ToLower(filter.Q))
		clauses = append(clauses, fmt.Sprintf(
			"(strpos(lower(e.model),$%d)>0 OR strpos(lower(e.device),$%d)>0)", len(args), len(args)))
	}
	if len(clauses) == 0 {
		return "true", args
	}
	return strings.Join(clauses, " AND "), args
}

const modelExpectationSelect = `SELECT e.model,e.device,e.soc_key,e.core_set,e.capacities,e.cma_mib,
       e.samples,e.conflicts,e.measured_at,c.cluster_key,c.soc_label,c.real_reports,c.forge_reports
  FROM device_expectations e JOIN device_clusters c ON c.id=e.cluster_id`

// modelExpectationsQuery 是列表语句。limit 用参数而不是拼进 SQL，是为了让 pageLimit
// 的 1..200 约束仍然是唯一的越界判据——两套上限会悄悄分叉。
func modelExpectationsQuery(filter modelExpectationFilter, limit int) (string, []any) {
	where, args := modelExpectationPredicate(filter)
	return modelExpectationSelect + ` WHERE ` + where +
			` ORDER BY e.model, e.device, c.cluster_key LIMIT $` + strconv.Itoa(len(args)+1),
		append(args, limit)
}

// modelExpectationCountQuery 数的是「过滤后、但没被 limit 截断」的条数。
// total 与 items 的长度因此可以不同：那正是「还有多少条没显示」的信息，不是错误。
func modelExpectationCountQuery(filter modelExpectationFilter) (string, []any) {
	where, args := modelExpectationPredicate(filter)
	return `SELECT count(*) FROM device_expectations e JOIN device_clusters c ON c.id=e.cluster_id WHERE ` + where, args
}

// usableReason 文案的全部取值，集中在这里，测试按字符串断言。
const (
	// 稳定可用：两次以上真机采样且读数一致。这一句也要写出来，否则「没有理由」和
	// 「理由被前端弄丢了」在界面上长得一样。
	usableReasonAgreeing = "两次以上真机采样读数一致，可作为该机型的比对基准。"
	// 单次采样仍可用，但只能证明这一台。期望值是机型级的，一次读数足以立这台机器自己的
	// 基准；它证明不了「同型号的其它机器也这样」，把话说明白比把这一条藏起来诚实。
	usableReasonSingle = "只有一次采样，只能证明这台机器这样，不能推广到同型号的其它机器。"
	// 冲突不下结论，也不取平均：两次互相矛盾的读数取平均，等于把矛盾抹成一次「差不多」。
	usableReasonConflict = "同一型号的两次读数互相矛盾（%s），不取平均；复采或核对 ROM 后再用。"
	// 空容量不是零、也不是「没采」：是内核/ROM 没暴露这个通道。附在可用性后面说明，
	// 免得读者把空白读成读取失败，又或者反过来把它当成 0 去比对。
	usableReasonCapacityMissing = "该 ROM 不暴露 cpu_capacity，不是没采；拿不到读数不代表读数等于零。"
)

// expectationUsability 是「这条参考指纹凭什么可信」的纯函数。
// 返回的 bool 是能不能当比对基准；理由按固定优先级拼接，测试逐条断言。
func expectationUsability(samples int, capacities string, conflicts []string) (bool, string) {
	parts := make([]string, 0, 2)
	usable := true
	switch {
	case len(conflicts) > 0:
		usable = false
		parts = append(parts, fmt.Sprintf(usableReasonConflict, strings.Join(conflicts, "、")))
	case samples < 2:
		parts = append(parts, usableReasonSingle)
	default:
		parts = append(parts, usableReasonAgreeing)
	}
	if strings.TrimSpace(capacities) == "" {
		parts = append(parts, usableReasonCapacityMissing)
	}
	return usable, strings.Join(parts, "")
}

type modelExpectationItem struct {
	// Origin 硬编码为 real：device_expectations 的每一行都只由真机样本推出。调用方拿到的
	// 是一条已经带来源的结论，而不是一个需要自己去查关系表才能信任的数字。
	Origin       string    `json:"origin"`
	Model        string    `json:"model"`
	Device       string    `json:"device"`
	SocKey       string    `json:"socKey"`
	CoreSet      string    `json:"coreSet"`
	Capacities   string    `json:"capacities"`
	CmaMiB       int       `json:"cmaMiB"`
	Samples      int       `json:"samples"`
	Conflicts    []string  `json:"conflicts"`
	MeasuredAt   time.Time `json:"measuredAt"`
	ClusterKey   string    `json:"clusterKey"`
	ClusterLabel string    `json:"clusterLabel"`
	RealReports  int       `json:"realReports"`
	ForgeReports int       `json:"forgeReports"`
	Usable       bool      `json:"usable"`
	UsableReason string    `json:"usableReason"`
}

const modelExpectationsNote = "这些期望值只由 origin=real 的真机样本产生：伪装样本的容量读数是整套复制来的模板，即使数值相同也永不计入。"

// modelExpectationQuerier 让同一套 SQL 既能被 HTTP 处理器用连接池跑，也能被集成测试
// 用单连接（临时表）跑。测试跑的是处理器那条语句，不是照着它抄的一份副本。
type modelExpectationQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func loadModelExpectations(ctx context.Context, db modelExpectationQuerier,
	filter modelExpectationFilter, limit int) ([]modelExpectationItem, int64, error) {
	var total int64
	countSQL, countArgs := modelExpectationCountQuery(filter)
	if err := db.QueryRow(ctx, countSQL, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}
	sql, args := modelExpectationsQuery(filter, limit)
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]modelExpectationItem, 0, limit)
	for rows.Next() {
		var item modelExpectationItem
		if err := rows.Scan(&item.Model, &item.Device, &item.SocKey, &item.CoreSet, &item.Capacities,
			&item.CmaMiB, &item.Samples, &item.Conflicts, &item.MeasuredAt,
			&item.ClusterKey, &item.ClusterLabel, &item.RealReports, &item.ForgeReports); err != nil {
			return nil, 0, err
		}
		// pgx 对空数组给的是空切片还是 nil 取决于驱动版本；JSON 里 null 和 [] 不是同一件事，
		// 这里统一成 []，免得前端把「没有冲突」当成「没读到冲突字段」。
		if item.Conflicts == nil {
			item.Conflicts = []string{}
		}
		item.Origin = clusterReal
		item.Usable, item.UsableReason = expectationUsability(item.Samples, item.Capacities, item.Conflicts)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// listModelExpectations 挂在 read 组：它不写库，鉴权与其它 read 接口一致。
// 路由由 Lead 统一注册（main.go 的 read.Get 区），本文件只暴露处理器。
func (s server) listModelExpectations(w http.ResponseWriter, r *http.Request) {
	limit, ok := pageLimit(w, r)
	if !ok {
		return
	}
	filter, ok := parseModelExpectationFilter(r.URL.Query().Get("q"), r.URL.Query().Get("soc"))
	if !ok {
		fail(w, 400, "invalid_query")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	items, total, err := loadModelExpectations(ctx, s.db, filter, limit)
	if err != nil {
		// 表不存在 = 这个二进制还没重算过簇（schema 是启动时 CREATE IF NOT EXISTS 建的）。
		// 把这种情况与「数据库不可用」分开，运维才知道下一步是点一次重算，而不是查连接。
		if isUndefinedTable(err) {
			fail(w, 503, "model_expectations_missing")
			return
		}
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"items": items,
		"total": total,
		"query": map[string]any{"q": filter.Q, "soc": filter.Soc, "limit": limit},
		"note":  modelExpectationsNote,
	})
}
