package main

// 身份存活率 S —— 红蓝两边共用的一块记分板。
//
// 背景：检测器（蓝方）与自定义系统（红方）互相攻坚时，最容易退化的状态是「各说各话」：
// 蓝方说「我加了三条通道」，红方说「我改了十处属性」，没人能回答一个简单问题——
// **这次伪装之后，还剩几条独立通道在说同一个谎？**
//
// S 就是这个问题的数：S = 一致的通道数 / (一致 + 冲突)。未读、无参照、我们还没做的通道
// 都不进分母（诚实：算不出来就别假装算过），单独列成缺口。
//
// 三条设计约束：
//
//  1. **只统计「有参照」的通道**。声明一颗未登记的 SoC 时，核集无从判定，记 no-reference，
//     不是「一致」也不是「冲突」。把无法判定算成一致，是这套记分板最容易被自欺的地方。
//  2. **每个通道标注真相层**（declared / kernel / build-artifact / vendor-blob / tee）。
//     红方要伪造某一层的代价完全不同：这比 S 本身更有用，它直接就是红方的攻坚清单。
//  3. **盲测集不参与平均**。留作打分的那台设备/那个 ROM 版本，只能被看，不能被用来调规则。
//     看板里照样显示它，但从「平均 S」里剔除——否则纪律会在一周内消失。
//
// ## 这个文件里放什么（拆分依据）
//
// 原来只有一个文件 753 行、`surviveOf` 一个函数 263 行。现在按「一份报告的内部」与
// 「多份报告之间 + 对外形状」切开：
//
//   - 本文件：**契约 + 汇总 + 出口**。状态/真相层的词表、surviveChannel/surviveReport 的
//     JSON 形状、资产行与舰队总数、数据库读取、HTTP 入口。
//   - adversary_survivability_channels.go：**八条通道各自怎么读、怎么判**。
//
// 边界这么定的理由：形状与词表是两边共用的**契约**，改一个 `json:"..."` 或一个状态名会
// 同时动到判定和看板，把它放在判定旁边会让「改文案」看起来像「改判据」；而汇总类函数
// （最新一份、最差一份、平均、缺口并集、最弱通道）没有两份以上报告就不成立，和单份判定
// 是两种测试。仓库里的先例是 hardwareFactsLabel 470 行拆成 11 条通道后编排只剩 25 行。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const adversarySurvivabilityVersion = "sigmark-survivability/1"

// 真相层：这条通道的值是从哪儿来的，也就决定了伪造它的代价。
const (
	layerDeclared = "declared"
	layerKernel   = "kernel"
	layerBuild    = "build-artifact"
	layerVendor   = "vendor-blob"
	layerTEE      = "tee"
)

// 通道状态。agree/conflict 进分母；unread/no-reference 不进；missing 是我们还没有这条通道。
const (
	surviveAgree       = "agree"
	surviveConflict    = "conflict"
	surviveUnread      = "unread"
	surviveNoReference = "no-reference"
	surviveMissing     = "missing"
)

const (
	surviveVerdictConsistent   = "consistent"
	surviveVerdictDisguised    = "disguised"
	surviveVerdictInsufficient = "insufficient"
)

type surviveChannel struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Layer  string `json:"layer"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

type surviveReport struct {
	Status        string           `json:"status"`
	Reason        string           `json:"reason,omitempty"`
	Model         string           `json:"model,omitempty"`
	Device        string           `json:"device,omitempty"`
	SocDeclared   string           `json:"socDeclared,omitempty"`
	SocMeasured   string           `json:"socMeasured,omitempty"`
	CoreSet       string           `json:"coreSet,omitempty"`
	Channels      []surviveChannel `json:"channels"`
	Survivability *float64         `json:"survivability"`
	Evaluated     int              `json:"evaluated"`
	Agree         int              `json:"agree"`
	Conflicts     int              `json:"conflicts"`
	Gaps          []string         `json:"gaps,omitempty"`
}

// surviveAsset 是一台机器（资产）的当前状态 + 身份统计。
//
// S 取「最近一份报告」：红方每改一次，看板要动；把历史混进平均会让改进看起来永远不动。
// 身份数与核集数是**历史折叠**，因为它们要回答「这台机器一共演过多少个角色」。
type surviveAsset struct {
	AssetID     string        `json:"assetId"`
	Reports     int           `json:"reports"`
	Identities  []string      `json:"identities"`
	CoreSets    []string      `json:"coreSets"`
	LastCapture string        `json:"lastCapturedAt,omitempty"`
	Latest      surviveReport `json:"latest"`
	BlindSet    bool          `json:"blindSet"`
	// Worst / Mean 是这台机器历次采样的 S 区间：只看最新一份会被「换回清白身份」骗过，
	// 而这正是伪装实验台最常做的动作。
	Worst       *float64 `json:"worstSurvivability"`
	Mean        *float64 `json:"meanSurvivability"`
	Disguised   int      `json:"disguisedReports"`
	VerdictText string   `json:"verdictText"`
}

// surviveFleet 是看板顶部的总数。平均 S 剔除盲测集——这是纪律的执行点，不是注释。
type surviveFleet struct {
	Version              string   `json:"version"`
	Reports              int      `json:"reports"`
	Assets               int      `json:"assets"`
	Disguised            int      `json:"disguised"`
	Consistent           int      `json:"consistent"`
	Insufficient         int      `json:"insufficient"`
	BlindSetAssets       int      `json:"blindSetAssets"`
	AverageSurvivability *float64 `json:"averageSurvivability"`
	WeakestChannel       string   `json:"weakestChannel,omitempty"`
	Gaps                 []string `json:"gaps"`
	Note                 string   `json:"note"`
}

// surviveAggregate 把报告折成资产行。纯函数，测试直接喂数据。
func surviveAggregate(captures []assetSurviveCapture, blind map[string]bool) ([]surviveAsset, surviveFleet) {
	type bucket struct {
		reports    int
		identities map[string]bool
		coreSets   map[string]bool
		latest     surviveReport
		latestAt   time.Time
		values     []float64
		disguised  int
	}
	buckets := map[string]*bucket{}
	order := []string{}
	for _, capture := range captures {
		if capture.AssetID == "" {
			continue
		}
		item, ok := buckets[capture.AssetID]
		if !ok {
			item = &bucket{identities: map[string]bool{}, coreSets: map[string]bool{}}
			buckets[capture.AssetID] = item
			order = append(order, capture.AssetID)
		}
		item.reports++
		identity := strings.TrimSpace(capture.Report.Model) + "|" + capture.Report.Device
		if strings.Trim(identity, "|") != "" {
			item.identities[identity] = true
		}
		if capture.Report.CoreSet != "" {
			item.coreSets[capture.Report.CoreSet] = true
		}
		if capture.Report.Survivability != nil {
			item.values = append(item.values, *capture.Report.Survivability)
		}
		if capture.Report.Status == surviveVerdictDisguised {
			item.disguised++
		}
		if item.latestAt.IsZero() || capture.CapturedAt.After(item.latestAt) {
			item.latestAt = capture.CapturedAt
			item.latest = capture.Report
		}
	}

	rows := make([]surviveAsset, 0, len(buckets))
	for _, assetID := range order {
		item := buckets[assetID]
		row := surviveAsset{
			AssetID:     assetID,
			Reports:     item.reports,
			Disguised:   item.disguised,
			Identities:  sortedSet(item.identities),
			CoreSets:    sortedSet(item.coreSets),
			Latest:      item.latest,
			BlindSet:    blind[assetID],
			VerdictText: surviveVerdictText(item.latest, len(item.identities), len(item.coreSets)),
		}
		if len(item.values) > 0 {
			// 最差的那一份才是这台机器的真实战绩：只报告最新一份，红方换回「清白身份」
			// 就能把看板刷绿，而这恰恰是伪装实验台最常做的事。
			sum, worst := 0.0, item.values[0]
			for _, value := range item.values {
				sum += value
				if value < worst {
					worst = value
				}
			}
			mean := sum / float64(len(item.values))
			row.Worst, row.Mean = &worst, &mean
		}
		if !item.latestAt.IsZero() {
			row.LastCapture = item.latestAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, row)
	}
	// 排序：先按 S 从低到高（最惨的最需要看），再按报告数降序。
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rows[i].Latest.Survivability, rows[j].Latest.Survivability
		if left == nil || right == nil {
			return (left == nil) != (right == nil) && right == nil
		}
		if *left != *right {
			return *left < *right
		}
		return rows[i].Reports > rows[j].Reports
	})

	fleet := surviveFleet{
		Version: adversarySurvivabilityVersion,
		Assets:  len(rows),
		Gaps:    missingChannelGaps(rows),
		Note: "S = 一致通道 / (一致 + 冲突)。未读与无参照的通道不进分母，单列为缺口。" +
			"盲测集计入行数但不计入平均——那是用来打分的，不是用来调规则的。",
	}
	// 计数按**报告**而不是按资产：一个资产下混着「清白样本」和「伪装样本」时，
	// 按资产数会把两者折成一个数，红方只要多跑一份干净样本就能稀释战绩。
	total, counted := 0.0, 0
	for _, row := range rows {
		if row.BlindSet {
			fleet.BlindSetAssets++
		}
	}
	for _, capture := range captures {
		if blind[capture.AssetID] {
			continue
		}
		fleet.Reports++
		switch capture.Report.Status {
		case surviveVerdictDisguised:
			fleet.Disguised++
		case surviveVerdictConsistent:
			fleet.Consistent++
		default:
			fleet.Insufficient++
		}
		if capture.Report.Survivability != nil {
			total += *capture.Report.Survivability
			counted++
		}
	}
	if counted > 0 {
		value := total / float64(counted)
		fleet.AverageSurvivability = &value
	}
	fleet.WeakestChannel = weakestChannelOf(rows)
	return rows, fleet
}

var blindSetLabels = map[string]bool{}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for key := range set {
		if strings.TrimSpace(key) != "" {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func surviveVerdictText(report surviveReport, identities, coreSets int) string {
	switch report.Status {
	case surviveVerdictDisguised:
		return "伪装没守住：" + strconv.Itoa(report.Conflicts) + " 条独立通道与声明冲突（声明 " +
			strconv.Itoa(identities) + " 个身份，实测 " + strconv.Itoa(coreSets) + " 套核集）"
	case surviveVerdictConsistent:
		return "这一轮伪装在 " + strconv.Itoa(report.Evaluated) + " 条可判定通道上自洽；不能推出「是真的」"
	default:
		return "没有可判定通道：这台机器的读数为空或 SoC 未登记，先补采集再谈存活率"
	}
}

// missingChannelGaps 收齐所有行里「我们还没实现」的通道，去重后返回。这就是蓝方的待办清单。
func missingChannelGaps(rows []surviveAsset) []string {
	seen := map[string]bool{}
	for _, row := range rows {
		for _, gap := range row.Latest.Gaps {
			seen[gap] = true
		}
	}
	return sortedSet(seen)
}

// weakestChannelOf 找出冲突最多的通道。红方看这个知道往哪打，蓝方看这个知道哪里薄。
func weakestChannelOf(rows []surviveAsset) string {
	counts := map[string]int{}
	for _, row := range rows {
		for _, channel := range row.Latest.Channels {
			if channel.State == surviveConflict {
				counts[channel.Key]++
			}
		}
	}
	best, bestCount := "", 0
	for key, count := range counts {
		if count > bestCount || (count == bestCount && key < best) {
			best, bestCount = key, count
		}
	}
	return best
}

type assetSurviveCapture struct {
	AssetID    string
	CapturedAt time.Time
	Report     surviveReport
}

// loadSurviveCaptures 取所有未删除、已关联资产的报告，算出每份的通道状态。
//
// 只取已关联资产的报告：S 是「同一台机器演了多少个角色」的指标，没关联的报告连
// 「同一台」都无从谈起，混进来只会把分母弄脏。
func (s server) loadSurviveCaptures(ctx context.Context) ([]assetSurviveCapture, error) {
	rows, err := s.db.Query(ctx, `
		SELECT coalesce(asset_id::text,''), received_at, body
		  FROM reports
		 WHERE trashed_at IS NULL AND asset_id IS NOT NULL
		 ORDER BY received_at DESC, id DESC LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]assetSurviveCapture, 0, 128)
	for rows.Next() {
		var assetID string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&assetID, &receivedAt, &body); err != nil {
			return nil, err
		}
		var report Report
		if err := json.Unmarshal(body, &report); err != nil {
			continue // 一份坏报告不该让整个看板挂掉
		}
		capturedAt := receivedAt
		if report.CapturedAt > 0 {
			capturedAt = time.UnixMilli(report.CapturedAt)
		}
		out = append(out, assetSurviveCapture{
			AssetID:    assetID,
			CapturedAt: capturedAt,
			Report:     surviveOf(report.Parameters, report.Model),
		})
	}
	return out, rows.Err()
}

// blindSetLabels 读盲测集并折成「按资产 id」的标记。
//
// 三种登记方式都支持：整台机器（asset）、一个机型名单（model）、一个 ROM 版本（rom）。
// 机型与 ROM 要靠最近一份报告去匹配，所以这里同时拿到 captures。
func (s server) blindSetFlags(ctx context.Context, captures []assetSurviveCapture) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT label, kind FROM adversary_blind_set`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := map[string]bool{} // 机型/ROM 标签
	assets := map[string]bool{} // 直接按资产登记
	for rows.Next() {
		var label, kind string
		if err := rows.Scan(&label, &kind); err != nil {
			return nil, err
		}
		label = strings.ToLower(strings.TrimSpace(label))
		if label == "" {
			continue
		}
		if kind == "asset" {
			assets[label] = true
			continue
		}
		labels[label] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flags := map[string]bool{}
	for assetID := range assets {
		flags[assetID] = true
	}
	if len(labels) == 0 {
		return flags, nil
	}
	for _, capture := range captures {
		if flags[capture.AssetID] {
			continue
		}
		model := strings.ToLower(strings.TrimSpace(capture.Report.Model))
		device := strings.ToLower(strings.TrimSpace(capture.Report.Device))
		if labels[model] || labels[device] {
			flags[capture.AssetID] = true
		}
	}
	return flags, nil
}

// adversarySurvivability 是看板的 HTTP 入口。
func (s server) adversarySurvivability(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	captures, err := s.loadSurviveCaptures(ctx)
	if err != nil {
		log.Printf("adversary survivability query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	blind, err := s.blindSetFlags(ctx, captures)
	if err != nil {
		// 盲测集读失败不该让整块看板消失，但必须写进响应：否则「平均 S」会悄悄
		// 把保留集算进去，纪律就这样破了还没人知道。
		log.Printf("adversary blind set query failed: %v", err)
		blind = map[string]bool{}
	}
	rows, fleet := surviveAggregate(captures, blind)
	// 顺手记一笔当天的快照（adversary_history.go）：没有历史，这块看板只能回答「现在是多少」，
	// 回答不了红蓝双方真正要决定的那个问题——这一轮比上一轮好还是差。
	// 写失败只记日志、绝不改动下面这行：指标是给人看的，不该因为写历史失败而消失。
	s.recordAdversarySnapshot(ctx, fleet)
	send(w, 200, map[string]any{
		"schema": "sigmark-adversary-survivability/1",
		"fleet":  fleet,
		"assets": rows,
	})
}

func (s server) mountAdversaryRoutes(r chi.Router) {
	r.Get("/adversary/survivability", s.adversarySurvivability)
	r.Get("/adversary/history", s.adversaryHistory)
	r.Get("/adversary/moves", s.adversaryMoves)
	r.Post("/adversary/moves", s.appendAdversaryMove)
	r.Get("/adversary/blind-set", s.adversaryBlindSet)
	r.Post("/adversary/blind-set", s.appendBlindSet)
}
