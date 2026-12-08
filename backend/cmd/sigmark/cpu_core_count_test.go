package main

import "testing"

// 可用核数不可能超过内核配置的核数。
//
// 实测（库里 5 份报告）：8/8 与 9/9 全部满足。这个方向只有一种失败可能：
// 声明了硬件里没有的核。
func TestCoresCannotExceedConfigured(t *testing.T) {
	gap := coresConfiguredFinding(scoreFixture(map[string]string{
		"cpu.cores": "12", "cpu.coresConfigured": "8",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonCoreCountMismatch {
		t.Fatalf("可用核数 12 > 配置 8，没有报缺口：%+v", gap)
	}
}

// 反向：库里两组真实组合必须沉默（含 hotplug 掉核的情形）。
func TestCoresSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"8", "8"}, {"9", "9"}, {"6", "8"}, // 6 可用 / 8 配置：有核被 hotplug 掉，正常
	} {
		values := map[string]string{"cpu.cores": pair[0], "cpu.coresConfigured": pair[1]}
		if gap := coresConfiguredFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是合理组合，却报了缺口：%+v", pair, gap)
		}
	}
}

// 读不到或为 0 → 沉默。
func TestCoresSilentWhenMissing(t *testing.T) {
	for _, values := range []map[string]string{
		{"cpu.cores": "8"},
		{"cpu.coresConfigured": "8"},
		{"cpu.cores": "8", "cpu.coresConfigured": "0"},
	} {
		if gap := coresConfiguredFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
