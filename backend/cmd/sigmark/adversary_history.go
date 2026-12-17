package main

// 存活率的按天快照 —— 回答「这一轮比上一轮好还是差」。
//
// 为什么要有这份历史：S 原本只有当前快照。于是红蓝两边每天都看得到「现在是多少」，
// 却回答不了唯一能决定下一步的那个问题——**刚做的这一招，是把通道守住了还是打漏了**。
// 更麻烦的是「换回清白身份」这类动作：最新一份报告的 S 漂亮得刺眼，而没有历史就看不出
// 它是从哪一天的什么位置爬上来的。
//
// 四条设计约束：
//  1. **一天一行**。看板会被几个人反复刷新，一次浏览不是一次实验；按请求落行的话，
//     采样频率就由谁按了几次 F5 决定，趋势会退化成访问量图。
//  2. **日界交给数据库时钟**（UTC）。应用进程的本地时区各不相同，两个写入方会把同一天
//     写成两行，而那两行会被当成两天的一次「变化」。
//  3. **落库失败绝不影响看板返回**。这些数字是给人看的决策依据，历史只是附带的账；
//     反过来（为了记账让看板消失）就是拿主功能给附加功能陪葬。
//  4. **只跟紧邻的上一行比**。跨过空档去比「上一轮」，会把三天前说成上一轮，
//     而那句话会被当成本轮改动的效果读走。

import (
	"context"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	adversaryHistorySchema       = "sigmark-adversary-history/1"
	adversaryHistoryDefaultDays  = 30
	adversaryHistoryMaxDays      = 180
	adversaryDayLayout           = "2006-01-02"
	adversarySDecimals           = 3
	adversarySnapshotWriteBudget = 2 * time.Second
)

// 方向只用三个词。空字符串表示「这一行没有可比的上一行」，不是一个省略的第四种状态：
// 把它写成 flat（打平）等于声称「这一轮和上一轮一样」，而实际上根本没有上一轮。
const (
	adversaryTrendUp   = "up"
	adversaryTrendDown = "down"
	adversaryTrendFlat = "flat"
)

// adversarySnapshot 是 adversary_snapshots 的一行。
//
// `AverageS` 落库类型是 real（float32，见 schema.sql）：回读成 float64 会带上 -1e-8 级别的
// 尾巴。不归一化的话，「上升 0.0000001」会被当成一次进步，看板从此每天都有结论。
type adversarySnapshot struct {
	Day            time.Time
	Reports        int
	Assets         int
	Disguised      int
	Consistent     int
	Insufficient   int
	AverageS       *float64
	WeakestChannel string
	// BlindSetStatus 是这一刻盲测集清单读没读到（§1738）：excluded=保留样本已剔除，
	// unavailable=清单没读到、平均 S 把保留样本也算了进去，空串=这一列存在之前的行。
	// 它不进分母也不进 S，只回答一件事：**这一行的数字和邻居比，还是同一个总体吗**。
	BlindSetStatus string
	// RuleVersion 是这一行的 S 出自哪一版汇总规则（波0 口径补丁）：
	// 规则换版那天同一台资产的 S 会跳一格，趋势列照比就会把规则的功劳记到机器头上。
	// 与 BlindSetStatus 同族，只是换的总体是「规则」而不是「样本」。
	RuleVersion string
}

// adversaryTrendPoint 是趋势块的每一行，也是 /history 的 item。
//
// 前五个字段是接口契约；`direction` / `delta` 是**加法**上来的，因为这一块存在的理由
// 就是「好还是差」。方向若留给前端各算一次，两份实现早晚对不齐，最后会出现
// 「箭头朝上、delta 为负」这种没人敢往群里贴的看板。
type adversaryTrendPoint struct {
	Day                  string   `json:"day"`
	Reports              int      `json:"reports"`
	Disguised            int      `json:"disguised"`
	AverageSurvivability *float64 `json:"averageSurvivability"`
	WeakestChannel       string   `json:"weakestChannel,omitempty"`
	Direction            string   `json:"direction"`
	Delta                *float64 `json:"delta"`
	// BlindSetStatus 随行走（omitempty：excluded 之前的行不印）：趋势图上一天
	// 「清单没读到」的行，平均 S 换一个总体，没有这个字段读者无从分辨。
	BlindSetStatus string `json:"blindSetStatus,omitempty"`
	// RuleVersion 同理（波0）：规则换版前后的两行不互比，读者要能分辨
	// 「没有上一轮」「总体换了」「规则换了」这三种空方向。
	RuleVersion string `json:"ruleVersion,omitempty"`
}

// roundS 把 S 归一到 3 位小数。
//
// S 是「一致 / 可判定」这类小整数的商（实测最多 5 条通道），3 位小数已远超数据本身的
// 精度。写库与判定都用同一份归一化后的值：存一个数、比另一个数的话，每次回读都会在
// 「上升 / 打平」之间抖。
func roundS(value float64) float64 {
	scale := math.Pow(10, adversarySDecimals)
	return math.Round(value*scale) / scale
}

// adversaryTrendSummary 把快照行折成趋势摘要。纯函数：不碰数据库，测试直接喂行。
func adversaryTrendSummary(rows []adversarySnapshot) []adversaryTrendPoint {
	// 空切片而不是 nil：JSON 要输出 [] 而不是 null。前端的「还没有历史快照」
	// 与 JSON 里的 null 必须能被同一个判断区分开。
	points := make([]adversaryTrendPoint, 0, len(rows))
	if len(rows) == 0 {
		return points
	}
	ordered := make([]adversarySnapshot, len(rows))
	copy(ordered, rows)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Day.Before(ordered[j].Day) })

	for _, row := range ordered {
		point := adversaryTrendPoint{
			Day:            row.Day.UTC().Format(adversaryDayLayout),
			Reports:        row.Reports,
			Disguised:      row.Disguised,
			WeakestChannel: strings.TrimSpace(row.WeakestChannel),
			BlindSetStatus: blindSetStatusNorm(row.BlindSetStatus),
			RuleVersion:    strings.TrimSpace(row.RuleVersion),
		}
		if row.AverageS != nil {
			value := roundS(*row.AverageS)
			point.AverageSurvivability = &value
		}
		// 同一天只该有一行（day 是主键）。真出现重复，说明这批行是从别处抄来的：
		// 后者覆盖前者，因为「后抄的」至少比先抄的新。
		if last := len(points) - 1; last >= 0 && points[last].Day == point.Day {
			points[last] = point
			continue
		}
		points = append(points, point)
	}

	// 比较单独走一遍：让「方向」只依赖相邻两行。混在拼接循环里，读代码的人就得同时
	// 跟踪排序、去重、比较三件事，而这里每一件都出过事实层面的错。
	for i := 1; i < len(points); i++ {
		previous, current := points[i-1].AverageSurvivability, points[i].AverageSurvivability
		if previous == nil || current == nil {
			// 有一边算不出 S 就不下结论。把缺口读成「持平」，等于替这一天编了一个数字。
			continue
		}
		// §1738：总体换过的两天不互比。清单没读到的那一天平均 S 含保留样本，
		// 和邻居比 delta 等于把总体的变化读成红蓝的推进。空串归一成 excluded
		// （这一列存在之前的行走的就是正常路径），所以 legacy→excluded 不算换总体。
		if points[i-1].BlindSetStatus != points[i].BlindSetStatus {
			continue
		}
		// 波0：规则换版的那道缝不互比。空串自成一版——legacy 行与 legacy 行照比，
		// legacy 与盖章行不互比，盖章行与盖章行照比。
		if points[i-1].RuleVersion != points[i].RuleVersion {
			continue
		}
		delta := roundS(*current - *previous)
		points[i].Delta = &delta
		switch {
		case delta > 0:
			points[i].Direction = adversaryTrendUp
		case delta < 0:
			points[i].Direction = adversaryTrendDown
		default:
			points[i].Direction = adversaryTrendFlat
		}
	}
	return points
}

// blindSetStatusNorm 把空串（这一列存在之前写的行）归一成 excluded：
// 那些行写入时清单读失败的路径还没有状态词，行为上就是正常路径。
func blindSetStatusNorm(status string) string {
	if strings.TrimSpace(status) == "" {
		return surviveBlindSetExcluded
	}
	return status
}

// adversaryHistoryDays 解析 ?days=。越界一律夹回区间，不报 400：
// 这是个只读的展示参数，为了它让整块趋势消失不值得；但也不能不夹——
// 一个手写的 ?days=1000000 会把整张表搬进内存。
func adversaryHistoryDays(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value <= 0 {
		return adversaryHistoryDefaultDays
	}
	if value > adversaryHistoryMaxDays {
		return adversaryHistoryMaxDays
	}
	return value
}

// recordAdversarySnapshot 把当天这一行的看板总数写进 adversary_snapshots。
//
// 没有返回值、错误只进日志：看板是主功能，历史是副账。写历史失败时正确的行为是
// 「看板照常出现、日志里留一行」，而不是让几秒前刚算出来的 S 因为一行 upsert 消失。
// 独立超时也是同一个理由：单行 upsert 正常是亚毫秒级，2 秒还没回来就说明库这边有事，
// 那就放弃这一次记账，不拿看板的响应时间陪它等。
func (s server) recordAdversarySnapshot(ctx context.Context, fleet surviveFleet) {
	ctx, cancel := context.WithTimeout(ctx, adversarySnapshotWriteBudget)
	defer cancel()
	var average *float64
	if fleet.AverageSurvivability != nil {
		value := roundS(*fleet.AverageSurvivability)
		average = &value
	}
	// 日期在 SQL 里算：应用进程的本地时区各不相同，两个实例会把同一天写成两天。
	_, err := s.db.Exec(ctx, `
		INSERT INTO adversary_snapshots (day, reports, assets, disguised, consistent,
		                                 insufficient, average_s, weakest_channel, blindset_status,
		                                 rule_version, captured_at)
		VALUES ((now() AT TIME ZONE 'utc')::date, $1,$2,$3,$4,$5,$6,nullif($7,''), nullif($8,''),
		        coalesce(nullif($9,''),''), now())
		ON CONFLICT (day) DO UPDATE SET
			reports         = excluded.reports,
			assets          = excluded.assets,
			disguised       = excluded.disguised,
			consistent      = excluded.consistent,
			insufficient    = excluded.insufficient,
			average_s       = excluded.average_s,
			weakest_channel = excluded.weakest_channel,
			blindset_status = excluded.blindset_status,
			rule_version    = excluded.rule_version,
			captured_at     = excluded.captured_at`,
		fleet.Reports, fleet.Assets, fleet.Disguised, fleet.Consistent,
		fleet.Insufficient, average, fleet.WeakestChannel, fleet.BlindSetStatus, fleet.RuleVersion)
	if err != nil {
		log.Printf("adversary snapshot upsert failed: %v", err)
	}
}

// loadAdversarySnapshots 取最近 days 天（含今天）的快照行。
func (s server) loadAdversarySnapshots(ctx context.Context, days int) ([]adversarySnapshot, error) {
	// 下界是开区间：days=30 要覆盖「今天在内的最近 30 天」，所以从「今天减 30」之后取。
	//
	// `average_s::float8` 是刻意写的：这一列在表里是 real，读出 `*float64` 要靠 pgx 的
	// float32 包装层兜底。把「口径统一成 float64」这句话落在 SQL 里，比依赖库版本的行为可靠——
	// 换一次 pgx 就悄悄改掉回读语义的话，症状会是「趋势某天开始天天变」，没人查得到类型上。
	rows, err := s.db.Query(ctx, `
		SELECT day, reports, assets, disguised, consistent, insufficient,
		       average_s::float8, coalesce(weakest_channel,''), coalesce(blindset_status,''),
		       coalesce(rule_version,'')
		  FROM adversary_snapshots
		 WHERE day > (now() AT TIME ZONE 'utc')::date - ($1::int)
		 ORDER BY day`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]adversarySnapshot, 0, days)
	for rows.Next() {
		var item adversarySnapshot
		if err := rows.Scan(&item.Day, &item.Reports, &item.Assets, &item.Disguised,
			&item.Consistent, &item.Insufficient, &item.AverageS, &item.WeakestChannel,
			&item.BlindSetStatus, &item.RuleVersion); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// adversaryHistory 是趋势区块的数据入口。
func (s server) adversaryHistory(w http.ResponseWriter, r *http.Request) {
	days := adversaryHistoryDays(r.URL.Query().Get("days"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := s.loadAdversarySnapshots(ctx, days)
	if err != nil {
		log.Printf("adversary history query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{
		"schema": adversaryHistorySchema,
		// 回显夹取之后的区间：前端要能说「最近 N 天」而不说谎。
		"days":  days,
		"items": adversaryTrendSummary(rows),
		"note": "一天一行，同一天被反复刷新也只留一行——采样频率该由人定，不该由谁按了几次 F5 决定。" +
			"delta 与 direction 只跟紧邻的上一行比；中间有一天算不出 S，那一天之后的第一行不会拿更早的值当「上一轮」。",
	})
}
