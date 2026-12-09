package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// 跨报告一致性：同一台机器不该出现两种互斥的编解码器族。
//
// ## 为什么这条比单份报告内的判据更硬
//
// 单份报告里 `hw=qcom` + `c2.exynos.*` 已经能被 BL11 抓到。但还有更隐蔽的一种：
// **同一台机器前后两份报告，一份报 `c2.qti.*`、另一份报 `c2.exynos.*`**——
// 两份各自都自洽（各自的 hardware 与解码器对得上），只有把它们放在一起看才矛盾。
//
// 2026-12-08 实测就出现了这个形状：同一台自定义 ROM 机的 29 个型号声明里，
// 13 份用 `c2.qti.avc.decoder`、7 份用 `c2.exynos.h264.decoder`。
// 编解码器族由 SoC 决定，一台机器不可能同时是 Qualcomm 和 Exynos。
//
// ## 口径：只报缺口，且只在「同一资产」内比
//
// 判据需要多份报告，所以它是**批量函数**而不是单份报告的判定：输入是一组同资产的报告，
// 输出一条结论。它不进单份报告的 undetermined（那会让同一份报告在不同批次里有不同结论），
// 而是作为独立端点的结果，由人看。
//
// 只在同一 `assetId` 内比：跨资产比毫无意义（那本来就是不同机器）。
type codecFamilyTally struct {
	Family  string   `json:"family"` // qti / exynos / mtk / unknown
	Reports int      `json:"reports"`
	Models  []string `json:"models"`
}

type codecFamilyConflict struct {
	Schema   string             `json:"schema"`
	AssetID  string             `json:"assetId"`
	Families []codecFamilyTally `json:"families"`
	// Conflicting 为真表示出现了两种以上**明确**的厂商族。
	Conflicting bool   `json:"conflicting"`
	Verdict     string `json:"verdict"`
	// 下面四项回答「这个结论看了这份资产的几份报告」。
	//
	// 它们不是装饰：判据要**多份报告放在一起**才成立，而读取有上限。窗口外的报告
	// 看不见时，结论会退回 single-family —— 那是「干净」两个字，比一条报出来的冲突
	// 更容易被当成「这台机器没问题」。所以撞上上限必须自报，而不是少给一半数据
	// 然后照常给一个 verdict。
	ScanLimit int    `json:"scanLimit"`
	Scanned   int    `json:"scannedReports"`
	Truncated bool   `json:"truncated"`
	Note      string `json:"note,omitempty"`
}

// codecFamilyScanLimit 是一次参与比较的报告上限。
//
// 线上同一资产最多 41 份（2026-12-08 伪装机批次），200 留了一个数量级余量。查询按
// received_at DESC 取，撞上限时被砍掉的是最早的那些——而「这台机器以前用过另一个
// 编解码器族」只可能藏在最早的那几份里。截断方向正好对着「干净的假象」。
const codecFamilyScanLimit = 200

// codecFamilySQL 的 LIMIT 必须是参数：写回字面量 200 的那天，truncated 就永远
// 说不出一句话（取回的条数恒等于上限，分不出「正好 200」和「还有第 201 份」）。
// id DESC 是并列时的确定性次序，保证被砍掉的是哪一份是固定的。
const codecFamilySQL = `
	select body from reports
	where trashed_at is null and asset_id = $1
	order by received_at desc, id desc
	limit $2`

// codecFamilyOfReport 取一份报告的编解码器族（按第一个可读的 avc 解码器）。
func codecFamilyOfReport(doc Report) string {
	for _, key := range []string{"media.avcDecoder"} {
		component := identityComparableForm(parameterValue(doc.Parameters, key))
		if component == "" {
			continue
		}
		if family := codecVendorOf(component); family != "" {
			return family
		}
		// 有值但认不出（`OMX.qcom.*` / `c2.android.*`）：按 unknown 计，不参与冲突判断。
		return "unknown"
	}
	return ""
}

// codecFamilyConflictOf 汇总同资产下的编解码器族。
//
// 只有出现 **两种以上明确的族**（qti / exynos / mtk）才算冲突；unknown 一律不参与，
// 否则「一半报告用 legacy 前缀」会被误判成冲突。
func codecFamilyConflictOf(assetID string, docs []Report) codecFamilyConflict {
	out := codecFamilyConflict{
		Schema: "sigmark-codec-family/1", AssetID: assetID,
		Families: []codecFamilyTally{}, Verdict: "insufficient",
	}
	index := map[string]int{}
	for _, doc := range docs {
		family := codecFamilyOfReport(doc)
		if family == "" {
			continue
		}
		i, ok := index[family]
		if !ok {
			out.Families = append(out.Families, codecFamilyTally{Family: family, Models: []string{}})
			i = len(out.Families) - 1
			index[family] = i
		}
		out.Families[i].Reports++
		if model := strings.TrimSpace(parameterValue(doc.Parameters, "system.model")); model != "" {
			seen := false
			for _, existing := range out.Families[i].Models {
				if existing == model {
					seen = true
					break
				}
			}
			if !seen {
				out.Families[i].Models = append(out.Families[i].Models, model)
			}
		}
	}
	explicit := 0
	for _, tally := range out.Families {
		if tally.Family != "unknown" {
			explicit++
		}
	}
	switch {
	case explicit >= 2:
		out.Conflicting = true
		out.Verdict = "conflicting-families"
	case explicit == 1:
		out.Verdict = "single-family"
	default:
		out.Verdict = "insufficient"
	}
	return out
}

// codecFamilyScan 把取回的报告裁到上限，并把「只看了最近 N 份」写进结论。
//
// 为什么单独成纯函数：这是本端点唯一会少给数据的地方，而少给数据的表现是
// 「verdict 更干净」——那正是最难被发现的错误方向。它必须能被直接测到（构造 201 条），
// 而不是靠一个塞了 201 份报告的真库。
func codecFamilyScan(assetID string, docs []Report) codecFamilyConflict {
	truncated := len(docs) > codecFamilyScanLimit
	if truncated {
		docs = docs[:codecFamilyScanLimit]
	}
	out := codecFamilyConflictOf(assetID, docs)
	out.ScanLimit = codecFamilyScanLimit
	out.Scanned = len(docs)
	out.Truncated = truncated
	if truncated {
		out.Note = fmt.Sprintf("这份资产有超过 %d 份活跃报告：只比较了最近 %d 份（按接收时间）。"+
			"更早的报告没有参与比较，所以 verdict 只在这个窗口内成立——"+
			"如果窗口外的那几份用过另一个编解码器族，这里看不见。",
			codecFamilyScanLimit, codecFamilyScanLimit)
	}
	return out
}

// codecFamilyHandler 是「同一资产下的编解码器族」端点。
//
// 为什么单独成端点而不是塞进单份报告的判定：它需要**多份**报告，
// 塞进单份会让同一份报告在不同批次里得到不同结论——那是「结论取决于你问了谁」，
// 比没有结论更糟。
func (s server) codecFamilyHandler(w http.ResponseWriter, r *http.Request) {
	assetID := strings.TrimSpace(r.URL.Query().Get("asset"))
	if !uuidShaped(assetID) {
		fail(w, 400, "invalid_asset_id")
		return
	}
	if s.db == nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	// 多取一行：200 份和「还有第 201 份」是两种不同的事实，只取整 200 分不出来。
	rows, err := s.db.Query(ctx, codecFamilySQL, assetID, codecFamilyScanLimit+1)
	if err != nil {
		log.Printf("codec family query failed: %v", err)
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	docs := []Report{}
	for rows.Next() {
		var doc Report
		if err := rows.Scan(&doc); err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		docs = append(docs, doc)
	}
	if err := rows.Err(); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, codecFamilyScan(assetID, docs))
}
