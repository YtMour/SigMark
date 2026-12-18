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
	// 通道九：器件描述在 SensorService / HAL 里，内核之下、构建产物之上。
	layerDevice = "device-hal"
	// 通道十：构建日期、分区日期、补丁月、启动时刻——跨层的时间轴交叉，不属于任何单层。
	layerTime = "time"
	// 通道十二：DMI / virtio / hypervisor——固件注册出来的身份，内核之下、声明层之上。
	layerFirmware = "firmware"
)

// 通道状态。agree/conflict 进分母；unread/no-reference 不进；missing 是我们还没有这条通道。
const (
	surviveAgree       = "agree"
	surviveConflict    = "conflict"
	surviveUnread      = "unread"
	surviveNoReference = "no-reference"
	surviveMissing     = "missing"
	// G7 双样本（2026-12-17）：rro / overlay 的判定在部分 ROM 上不稳定，单样本结论会翻。
	// 同资产 overlay 样本不足两份时，行层把 build.overlaySoc 的结论改写成这一态：
	// 不进分母、缺口单列，等第二份样本来定 agree 还是 conflict。
	survivePendingRetest = "pending-retest"
)

// overlaySocChannelKey 是通道五的键。写成常量：G7 的双样本改写要按键找通道，
// 拼错的表现是「改写永远不触发」，而不是报错。
const overlaySocChannelKey = "build.overlaySoc"

// teeAttestationChannelKey 是 TEE 硬件证明通道的键。链根交叉检查（rootCrossAssetRewrite）
// 与通道本体按同一个常量找行，字符串字面量散落两处迟早漂。
const teeAttestationChannelKey = "tee.attestation"

const (
	surviveVerdictConsistent   = "consistent"
	surviveVerdictDisguised    = "disguised"
	surviveVerdictInsufficient = "insufficient"
)

// survivabilityRuleVersion 是汇总层规则版本戳（波0 口径补丁，2026-12-17）。
// 汇总层每次改判定口径就 bump 一次（G7 双样本是第一次）：趋势历史按它比相邻两天，
// 换版那天两侧不互比——否则趋势列会把规则的功劳记到机器的功绩上。
// 它进快照行、进 /history 的点、也进 /survivability 的 payload：
// 看板自己也要能说「这行数字是哪一版规则算的」。
//
// g7-20261217 → time-drift-20261217（第二次 bump）：time.consistency 的 behind 窗
// 从定罪级降注记级（MI 8 盲测集第一份误报：EOL 停更设备是合法形状）。
const survivabilityRuleVersion = "time-drift-20261217"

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
	// RootFingerprint 是这份报告证明链的链根指纹（sha256 前 16 位 hex），
	// 无链或链解不开时为空。汇总层的跨资产交叉检查读它：同一个指纹出现在
	// 两个资产名下 = 同一块硬件在演两个角色。
	RootFingerprint string `json:"rootFingerprint,omitempty"`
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

// 盲测集清单的读取状态。**必须是一个字段，而不是靠 note 里的措辞。**
//
// 空清单与「清单读失败」在数据上是同一个值（`map[string]bool{}`），所以只要下游只拿到
// 这个 map，这两种情况就永远分不开：读失败会让保留样本悄悄回到平均 S 里，而响应里
// 一个字都不会变。2026-12 的错误吞噬审计就是在这一处抓到的——注释写着「必须写进响应」，
// 代码却只写了一行日志。把「读到了没有」做成另一个字段，才让这句话有地方落。
const (
	// surviveBlindSetExcluded：清单读到了，保留样本已从计数与平均里剔除（正常路径）。
	surviveBlindSetExcluded = "excluded"
	// surviveBlindSetUnavailable：清单没读到。这一版的计数与平均**包含**保留样本，
	// 不能与前几轮对比，也不能拿来给规则打分。
	surviveBlindSetUnavailable = "unavailable"
)

// surviveBlindSet 是「哪些资产属于保留集」＋「这份清单到底读到了没有」。
//
// 两样必须一起传：只传 map 时，调用方把错误吞掉与没吞掉在类型上是同一件事，下游只能
// 靠注释自律——这条纪律已经因为「靠注释」丢过一次。
type surviveBlindSet struct {
	Excluded map[string]bool
	Err      error
}

// excludes 回答某台资产要不要剔除。读失败时清单是空的，于是**一律不剔除**——
// 这正是需要 surviveFleet.BlindSetStatus 把它标出来的原因。
func (b surviveBlindSet) excludes(assetID string) bool {
	return b.Excluded[assetID]
}

// surviveFleet 是看板顶部的总数。平均 S 剔除盲测集——这是纪律的执行点，不是注释。
type surviveFleet struct {
	Version              string   `json:"version"`
	RuleVersion          string   `json:"ruleVersion,omitempty"`
	Reports              int      `json:"reports"`
	Assets               int      `json:"assets"`
	Disguised            int      `json:"disguised"`
	Consistent           int      `json:"consistent"`
	Insufficient         int      `json:"insufficient"`
	BlindSetAssets       int      `json:"blindSetAssets"`
	BlindSetStatus       string   `json:"blindSetStatus"`
	AverageSurvivability *float64 `json:"averageSurvivability"`
	WeakestChannel       string   `json:"weakestChannel,omitempty"`
	Gaps                 []string `json:"gaps"`
	// UnreadableReports 是「body 读不懂、没能进这张表」的报告数。
	// 它与「没有这份报告」不同：前者我们看过、没看懂，后者是我们不知道有它。
	UnreadableReports int    `json:"unreadableReports"`
	Note              string `json:"note"`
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
//
// 第二个返回值是「读不懂的 body 数」。一份坏报告不该让整个看板挂掉（那会把一份坏数据
// 放大成一次故障），但它也**不能静默消失**：读失败与「这台机器没有报告」在输出里必须
// 分得开，否则平均 S 的分母少了几份，读者只会以为样本本来就这么点。
func (s server) loadSurviveCaptures(ctx context.Context) ([]assetSurviveCapture, int, error) {
	rows, err := s.db.Query(ctx, `
		SELECT coalesce(asset_id::text,''), received_at, body
		  FROM reports
		 WHERE trashed_at IS NULL AND asset_id IS NOT NULL
		 ORDER BY received_at DESC, id DESC LIMIT 2000`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]assetSurviveCapture, 0, 128)
	unreadable := 0
	for rows.Next() {
		var assetID string
		var receivedAt time.Time
		var body []byte
		if err := rows.Scan(&assetID, &receivedAt, &body); err != nil {
			return nil, 0, err
		}
		var report Report
		if err := json.Unmarshal(body, &report); err != nil {
			log.Printf("adversary survivability: report body unreadable (asset=%s): %v", assetID, err)
			unreadable++
			continue
		}
		capturedAt := receivedAt
		if report.CapturedAt > 0 {
			capturedAt = time.UnixMilli(report.CapturedAt)
		}
		out = append(out, assetSurviveCapture{
			AssetID:    assetID,
			CapturedAt: capturedAt,
			Report:     surviveOf(report.Parameters, report.Model, capturedAt.UnixMilli()),
		})
	}
	return out, unreadable, rows.Err()
}

// blindSetFlags 读盲测集并折成「按资产 id」的标记。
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
	captures, unreadable, err := s.loadSurviveCaptures(ctx)
	if err != nil {
		log.Printf("adversary survivability query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	blind := surviveBlindSet{Excluded: map[string]bool{}}
	if flags, blindErr := s.blindSetFlags(ctx, captures); blindErr != nil {
		// 盲测集读失败不该让整块看板消失，但它**必须写进响应**：否则「平均 S」会悄悄
		// 把保留集算进去，纪律就这样破了还没人知道。
		//
		// 以前这一段的注释就写着这句话，而代码只写了一行日志——空清单在数据上与
		// 「真的没有保留样本」同形，于是响应里的数字变了、说明却照旧声称已剔除。
		// 现在把错误一起往下传，由 surviveFleetOf 落成 blindSetStatus + 改口的 note。
		log.Printf("adversary blind set query failed: %v", blindErr)
		blind.Err = blindErr
	} else {
		blind.Excluded = flags
	}
	rows, fleet := surviveAggregate(captures, blind)
	// 读不懂的 body 同样要留痕：它们没进任何分母，但「没读懂」与「没采集」不是一件事。
	fleet = surviveUnreadableReports(fleet, unreadable)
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
