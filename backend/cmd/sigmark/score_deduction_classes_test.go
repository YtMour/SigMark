package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// V3-W3 扣分分类 + R11 作用域。三组边界：
//
//  1. 分类：冲突对两个值都在代号栏 → disagreement；有一侧只是目录名 → observation；
//  2. R11：observation 扣分不压 A；disagreement 与**未分类**（空 Class）都压——
//     未分类压 A 是旧文档的逐字节兼容线；
//  3. golden：四份真机报告从参数表复算，分数与档位钉死——以后改判定链，
//     band 不许无故漂移。

func TestOverlayPathConflictClass(t *testing.T) {
	observation := overlayPathConflictIn(
		"rro:oriole / rroMulti:lemonadep,ym / product_dir:ym / conflict:rro:oriole!=product_dir:ym")
	if !observation.Hit {
		t.Fatal("Hit 应为真")
	}
	if observation.Class != classObservation {
		t.Errorf("Class = %q，想要 observation（ym 只登记在 productDirs 栏）", observation.Class)
	}

	disagreement := overlayPathConflictIn(
		"rro:oriole / product_dir:lemonadep / conflict:rro:oriole!=product_dir:lemonadep")
	if disagreement.Class != classDisagreement {
		t.Errorf("Class = %q，想要 disagreement（oriole 与 lemonadep 都是代号）", disagreement.Class)
	}

	if got := overlayPathConflictIn("rro:oriole / product_dir:ym").Class; got != "" {
		t.Errorf("没有 conflict 行时 Class = %q，想要零值", got)
	}
}

func TestR11ObservationDeductionKeepsBandA(t *testing.T) {
	guard := func(deductions ...scoreDeduction) string {
		out := deviceScore{Band: bandA, BandLabel: scoreBandLabels[bandA],
			Axes: []scoreAxis{{Code: axisDeclaration, Deductions: deductions}}}
		scoreApplyBandGuards(&out, "")
		return out.Band
	}
	if got := guard(scoreDeduction{Code: "OVERLAY_PATH_CONFLICT", Class: classObservation}); got != bandA {
		t.Errorf("observation 扣分后 band = %s，想要 A", got)
	}
	if got := guard(scoreDeduction{Code: "OVERLAY_PATH_CONFLICT", Class: classDisagreement}); got != bandB {
		t.Errorf("disagreement 扣分后 band = %s，想要 B", got)
	}
	if got := guard(scoreDeduction{Code: "MODEL_CODENAME_CONFLICT"}); got != bandB {
		t.Errorf("未分类扣分后 band = %s，想要 B（旧文档兼容线）", got)
	}
	if got := guard(); got != bandA {
		t.Errorf("无扣分时 band = %s，想要 A", got)
	}
}

// goldenV3 是四份真机报告的复算锚点。期望值抄自 2026-12-16 真机验证轮归档读数
// （8642a78a 的 A 是 W3 校准后的档位：唯一扣分 OVERLAY_PATH_CONFLICT 是 observation）。
func TestGoldenV3RealReportsRescore(t *testing.T) {
	expected := map[string]struct {
		value int
		band  string
	}{
		"8642a78a": {value: 94, band: bandA}, // 诚实真机：94 从 B 校准回 A
		"a7e80f99": {value: 72, band: bandB},
		"e8029606": {value: 82, band: bandB},
		"8b92d8dd": {value: 78, band: bandB},
	}
	dir := filepath.Join("testdata", "golden_v3")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读 fixture 目录：%v", err)
	}
	for _, entry := range entries {
		short := entry.Name()[:len(entry.Name())-len(".json")]
		want, ok := expected[short]
		if !ok {
			t.Errorf("fixture %s 没有期望值：golden 表该加一条还是文件该删？", short)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("%s：%v", entry.Name(), err)
		}
		var doc struct {
			ReportID string            `json:"reportId"`
			Values   map[string]string `json:"values"`
			Statuses map[string]string `json:"statuses"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s：%v", entry.Name(), err)
		}
		score := scoreDevice(doc.Values, doc.Statuses)
		if score.Value == nil || *score.Value != want.value {
			t.Errorf("%s：value = %v，想要 %d", short, score.Value, want.value)
		}
		if score.Band != want.band {
			t.Errorf("%s：band = %s，想要 %s", short, score.Band, want.band)
		}
	}
}

// TestGoldenV3HonestKeepsObservationClass 钉住校准的理由本身：诚实真机那一份的
// 唯一扣分必须是 OVERLAY_PATH_CONFLICT 且 Class = observation——否则上面 94/A
// 的期望值就只是巧合。
func TestGoldenV3HonestKeepsObservationClass(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "golden_v3", "8642a78a.json"))
	if err != nil {
		t.Fatalf("%v", err)
	}
	var doc struct {
		Values   map[string]string `json:"values"`
		Statuses map[string]string `json:"statuses"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%v", err)
	}
	score := scoreDevice(doc.Values, doc.Statuses)
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == "OVERLAY_PATH_CONFLICT" && deduction.Class != classObservation {
				t.Fatalf("诚实真机的 OVERLAY_PATH_CONFLICT Class = %q，想要 observation", deduction.Class)
			}
		}
	}
}