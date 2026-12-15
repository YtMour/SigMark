package main

import (
	"strings"
	"testing"
)

// R1③（2026-12-15）：型号 ↔ 代号 那张表顺手核 overlay 的 product_dir。
//
// 语料形状（2026-12-15 普查 75 份）：NE2213 的 14 份真机采集 product_dir=ym、
// Pixel 6 的 2 份 product_dir=oriole、NE2213 的 7 份 product_dir=unknown、
// SM-S911B 的 1 份 product_dir=oriole（型号不在表里 → 沉默，留观察项）。
// 缺口只有一档：目录名与代号不同名是真实存在的，矛盾档跟 R1② 一起等标定。

func productDirValues(values map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range values {
		out[k] = v
	}
	return out
}

func TestModelProductDirMismatch(t *testing.T) {
	cases := []struct {
		name  string
		values map[string]string
		want  bool
	}{
		// 语料真机形状：NE2213 + ym（目录栏登记过）→ 沉默。
		{"ne2213 ym", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:ym / product_dir:ym",
		}), false},
		{"pixel 6 oriole", productDirValues(map[string]string{
			"system.model":                "Pixel 6",
			"system.device":               "oriole",
			"environment.overlayEvidence": "rro:oriole / product_dir:oriole",
		}), false},
		// 目录名不在两栏里 → 缺口。
		{"ne2213 foreign dir", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:ym / product_dir:oriole",
		}), true},
		// 代号栏也算登记：NE2213 的目录栏没有 ovaltine，但代号栏有 → 沉默。
		{"ne2213 codename as dir", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:x / product_dir:ovaltine",
		}), false},
		// unknown / denied 不是回答 → 沉默。
		{"ne2213 unknown dir", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:ym / product_dir:unknown",
		}), false},
		{"ne2213 denied dir", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:denied / product_dir:denied",
		}), false},
		// 型号不在表里 → 沉默（SM-S911B 的 oriole 留观察项）。
		{"sm-s911b oriole", productDirValues(map[string]string{
			"system.model":                "SM-S911B",
			"system.device":               "dm1q",
			"environment.overlayEvidence": "rro:oriole / product_dir:oriole",
		}), false},
		// 行不存在 / 没有 product_dir 通道 → 沉默。
		{"no overlay row", productDirValues(map[string]string{
			"system.model":  "NE2213",
			"system.device": "ovaltine",
		}), false},
		{"overlay without product_dir", productDirValues(map[string]string{
			"system.model":                "NE2213",
			"system.device":               "ovaltine",
			"environment.overlayEvidence": "rro:ym / sku:ym",
		}), false},
	}
	for _, tc := range cases {
		gap := modelProductDirMismatch(scoreFixture(tc.values, nil))
		if (gap != nil) != tc.want {
			t.Errorf("%s：gap=%v，应为 %v", tc.name, gap != nil, tc.want)
			continue
		}
		if gap == nil {
			continue
		}
		if gap.Reason != scoreReasonModelProductDirMismatch {
			t.Errorf("%s：reason=%q", tc.name, gap.Reason)
		}
		joined := strings.Join(gap.Keys, ",")
		if !strings.Contains(joined, "system.model") || !strings.Contains(joined, "overlayEvidence") {
			t.Errorf("%s：keys=%v 应点名型号与 overlay 证据行", tc.name, gap.Keys)
		}
	}
}

// 端到端一层：缺口真的进得分文档，且 0 分（不压档、不进扣分表）。
func TestModelProductDirMismatchIsAGapNotAPenalty(t *testing.T) {
	values := map[string]string{
		"system.model":                "NE2213",
		"system.device":               "ovaltine",
		"environment.overlayEvidence": "rro:ym / product_dir:somethingelse",
	}
	score := scoreDevice(values, nil)
	found := false
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonModelProductDirMismatch {
			found = true
		}
	}
	if !found {
		reasons := []string{}
		for _, gap := range score.Undetermined {
			reasons = append(reasons, gap.Reason)
		}
		t.Fatalf("端到端没出声：undetermined=%v", reasons)
	}
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == scoreReasonModelProductDirMismatch {
				t.Fatal("这一档只该有缺口，不该有扣分")
			}
		}
	}
}

// 语料真机形状端到端：NE2213 + ym 一份报告里不许出现这条缺口
//（14 份真机采集同时报缺口 = 表写错的现场）。
func TestModelProductDirMismatchSilentOnCorpusShapes(t *testing.T) {
	for _, dir := range []string{"ym", "oriole"} {
		model, device := "NE2213", "ovaltine"
		if dir == "oriole" {
			model, device = "Pixel 6", "oriole"
		}
		score := scoreDevice(map[string]string{
			"system.model":                model,
			"system.device":               device,
			"environment.overlayEvidence": "rro:" + dir + " / product_dir:" + dir,
		}, nil)
		for _, gap := range score.Undetermined {
			if gap.Reason == scoreReasonModelProductDirMismatch {
				t.Fatalf("%s + %s：真机形状报了缺口（目录栏没登记上的现场）", model, dir)
			}
		}
	}
}