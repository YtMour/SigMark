package main

import (
	"encoding/json"
	"os"
	"testing"
)

// 临时探针：把一份从设备拉下来的报告就地判一次。
//
// 用途：原版 Pixel 6 这台还没有网络，不能走正常上传；但「诚实设备会不会被判可疑」
// 这个问题不必等上传就能回答——判定是纯函数，喂进 parameters 就能出结果。
//
// 用完即删。真实入库仍要走设备上传（带 server-issued 挑战值），
// 这里的结论只用于立刻看到有没有误报。
func TestStockProbe(t *testing.T) {
	path := os.Getenv("STOCK_REPORT")
	if path == "" {
		t.Skip("需要 STOCK_REPORT")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读报告：%v", err)
	}
	var doc Report
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("解析报告：%v", err)
	}
	labels := profileSignals(doc.Parameters)
	score := buildDeviceScoreForFieldSet(doc.Parameters, labels, doc.CapturedAt, doc.FieldSetVersion)

	t.Logf("设备 model=%q device=%q fieldSet=%d 参数=%d",
		valueOf(doc.Parameters, "system", "model"),
		valueOf(doc.Parameters, "system", "device"),
		doc.FieldSetVersion, len(doc.Parameters))
	t.Logf("判定 band=%s value=%v 压档=%v", score.Band, score.Value, probeCapCodes(score))
	for _, axis := range score.Axes {
		for _, d := range axis.Deductions {
			t.Logf("  扣分 %s -%d keys=%v", d.Code, d.Points, d.Keys)
			t.Logf("       %s", d.Detail)
		}
	}
	gaps := make([]string, 0, len(score.Undetermined))
	for _, g := range score.Undetermined {
		gaps = append(gaps, g.Axis+":"+g.Reason)
	}
	t.Logf("缺口 %v", gaps)
}

func valueOf(params []Parameter, group, key string) string {
	for _, p := range params {
		if p.Group == group && p.Key == key && p.Value != nil {
			return *p.Value
		}
	}
	return ""
}

func probeCapCodes(score deviceScore) []string {
	out := make([]string, 0, len(score.Caps))
	for _, c := range score.Caps {
		out = append(out, c.Code)
	}
	return out
}