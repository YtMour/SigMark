package main

import (
	"context"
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
}

// codecFamilyOfReport 取一份报告的编解码器族（按第一个可读的 avc 解码器）。
func codecFamilyOfReport(doc Report) string {
	for _, key := range []string{"media.avcDecoder", "media.avcEncoder", "media.hevcDecoder"} {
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
	rows, err := s.db.Query(ctx, `
		select body from reports
		where trashed_at is null and asset_id = $1
		order by received_at desc limit 200`, assetID)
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
	send(w, 200, codecFamilyConflictOf(assetID, docs))
}
