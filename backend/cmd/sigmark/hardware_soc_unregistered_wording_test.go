// H8：同一份报告里 SOC_UNREGISTERED 与 FOREIGN_PROFILE 不许互相打脸。
//
// 缺口代码、Keys 与分数都是既有契约，所以修正只能走 Detail：FOREIGN_PROFILE 已经
// 指认了某颗登记芯片时，缺口文案要改口成「声明名未登记，但实测画像有归属」；
// 没有指认时保持空 Detail，前端继续用原来的通用标签。
package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func socUnregisteredGapOf(t *testing.T, score deviceScore) scoreUndetermined {
	t.Helper()
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonSocUnregistered {
			return gap
		}
	}
	t.Fatalf("没有 SOC_UNREGISTERED 缺口：%+v", score.Undetermined)
	return scoreUndetermined{}
}

// 反证一：声明名未登记 + 实测画像匹配 gs101。同一份报告里 FOREIGN_PROFILE 已经
// 点名 gs101，缺口就必须承认「不是无基准」，并说出声明值与被指认的芯片。
func TestSocUnregisteredGapNamesTheChipForeignProfileIdentified(t *testing.T) {
	score := scoreDevice(unregisteredDisguise("pineapple"), nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if len(scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")) != 1 {
		t.Fatalf("fixture 没有 FOREIGN_PROFILE，测不到同屏打脸：%+v", declaration.Deductions)
	}

	gap := socUnregisteredGapOf(t, score)
	if gap.Detail == "" {
		t.Fatalf("FOREIGN_PROFILE 已指认 gs101，SOC_UNREGISTERED 却还是通用文案")
	}
	if strings.Contains(gap.Detail, "没有可对照的基准") {
		t.Fatalf("缺口仍在说「没有可对照的基准」：%q", gap.Detail)
	}
	for _, want := range []string{"system.socModel=SM8650", "gs101", "FOREIGN_PROFILE", "声明名与实测画像不一致"} {
		if !strings.Contains(gap.Detail, want) {
			t.Errorf("缺口文案 %q 少了 %q：读者不知道它和 FOREIGN_PROFILE 是同一件事的两个面向", gap.Detail, want)
		}
	}
	if gap.Reason != scoreReasonSocUnregistered {
		t.Errorf("reason = %q，必须保持 %q（前端标签按它查表）", gap.Reason, scoreReasonSocUnregistered)
	}
	if len(gap.Keys) != 4 {
		t.Errorf("keys = %v，必须保持四条被跳过的通道不变", gap.Keys)
	}
	raw, err := json.Marshal(score)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"detail":"system.socModel=SM8650`) {
		t.Errorf("缺口 detail 没有出现在判定 JSON 里：%s", raw)
	}
}

// 反证二：声明名未登记 + 没有任何已登记画像命中。此时「登记表没有基准」是事实，
// 缺口不许编出一个不存在的归属；Detail 留空，通用标签原样生效。
func TestSocUnregisteredGapKeepsGenericWordingWithoutAForeignChip(t *testing.T) {
	score := scoreDevice(map[string]string{
		"system.boardPlatform": "pineapple",
		"system.socModel":      "SM9999",
		"cpu.cpuParts":         "0x41:0xd85×1 / 0x41:0xd87×3 / 0x41:0xd88×4",
		"cpu.cpuCapacity":      "111/222/333",
		"memory.cmaTotal":      "999 MiB",
		"runtime.glesRenderer": "Xclipse 940",
	}, nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if len(scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")) != 0 {
		t.Fatalf("fixture 不该命中 FOREIGN_PROFILE：%+v", declaration.Deductions)
	}

	gap := socUnregisteredGapOf(t, score)
	if gap.Detail != "" {
		t.Fatalf("没有画像命中时不许改口，Detail = %q", gap.Detail)
	}
	// Keys 在 orderScoreUndetermined 里排序，所以期望值也按字典序。
	wantKeys := []string{"cpu.cpuCapacity", "cpu.cpuParts", "memory.cmaTotal", "runtime.glesRenderer"}
	if !sameStrings(gap.Keys, wantKeys) {
		t.Fatalf("keys = %v，want %v（这条缺口的 Keys 契约不变）", gap.Keys, wantKeys)
	}
	if gap.Reason != scoreReasonSocUnregistered {
		t.Fatalf("reason = %q，want %q", gap.Reason, scoreReasonSocUnregistered)
	}
}
