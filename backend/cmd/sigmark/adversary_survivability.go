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
// 原来只有一个文件 753 行、`surviveOf` 一个函数 263 行。现在按「一份报告的内部」、
// 「多份报告之间」与「对外形状」切开：
//
//   - 本文件：**契约 + 出口**。状态/真相层的词表、surviveChannel/surviveReport/
//     surviveAsset/surviveFleet 的 JSON 形状、数据库读取、盲测集折算、HTTP 入口与路由。
//   - adversary_survivability_aggregate.go：**汇总层**。surviveAggregate 及其四个阶段。
//   - adversary_survivability_channels.go：**八条通道各自怎么读、怎么判**。
//
// 边界这么定的理由：形状与词表是两边共用的**契约**，改一个 `json:"..."` 或一个状态名会
// 同时动到判定和看板，把它放在判定旁边会让「改文案」看起来像「改判据」；而汇总类函数
// （最新一份、最差一份、平均、缺口并集、最弱通道）没有两份以上报告就不成立，和单份判定
// 是两种测试。汇总层再单独成文件，是因为 surviveAggregate 一度长到 125 行：它和契约挤
// 在一起时，只改一个状态词表也要滚过两百行纯算术，视线被拉走之后最容易改错判据。
// 仓库里的先例是 hardwareFactsLabel 470 行拆成 11 条通道后编排只剩 25 行。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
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
