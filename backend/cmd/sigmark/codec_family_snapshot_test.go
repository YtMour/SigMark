package main

import (
	"encoding/json"
	"os"
	"testing"
)

// 离线证据：快照里那台「29 个型号」的机器，跨报告确实有两种编解码器族。
//
// 这条测试用 backend/var/report-bodies.json 的真实快照（75 份，含已进回收站的），
// 按**编解码器族**分组，证明 BL12 的判据在真实语料上会命中——而不只是单元测试里编的 fixture。
//
// 为什么不用资产 ID 分组：快照里没有 asset_id（那是库里的列，不在报告体里）。
// 所以这里按「族 × 型号集合」看，能证明的结论是**同一批采集里两种族并存**，
// 而资产级的结论由 `GET /api/admin/device-assets/codec-family` 在线给出。
func TestCodecFamiliesCoexistInTheRealSnapshot(t *testing.T) {
	// 快照不是常驻资产（它是某次采样的产物），所以读不到就跳过，而不是失败。
	raw, err := os.ReadFile("../../var/report-bodies.json")
	if err != nil {
		t.Skip("没有快照文件，跳过")
	}
	var payload []struct {
		ID   string `json:"id"`
		Body Report `json:"body"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("快照解析失败：%v", err)
	}
	docs := make([]Report, 0, len(payload))
	for _, item := range payload {
		docs = append(docs, item.Body)
	}
	families := map[string]int{}
	models := map[string]map[string]bool{}
	for _, doc := range docs {
		family := codecFamilyOfReport(doc)
		if family == "" || family == "unknown" {
			continue
		}
		families[family]++
		if models[family] == nil {
			models[family] = map[string]bool{}
		}
		if model := parameterValue(doc.Parameters, "system.model"); model != "" {
			models[family][model] = true
		}
	}
	if len(families) < 2 {
		t.Fatalf("快照里只有一种编解码器族（%v）：BL12 的判据在真实语料上没有命中，"+
			"这条测试的前提变了，需要重新核对", families)
	}
	t.Logf("族分布：%v", families)
	for family := range models {
		if len(models[family]) > 1 {
			t.Logf("族 %s 覆盖 %d 个不同型号声明", family, len(models[family]))
		}
	}
}
