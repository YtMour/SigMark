package main

import "testing"

// 同一块屏的刷新率：display.refresh 必须等于 visibleDisplays 里默认项的刷新率。
//
// 实测（库里 5 份报告）：90.0/90.0、120.0/120.0 全部一致。
func TestDefaultDisplayRefreshFlagsMismatch(t *testing.T) {
	gap := defaultDisplayRefreshFinding(scoreFixture(map[string]string{
		"display.refresh":         "120.0 Hz",
		"display.visibleDisplays": "默认显示 · 1080×2400 · 90.0 Hz",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonDisplayRefreshMismatch {
		t.Fatalf("两处刷新率不同，没有报缺口：%+v", gap)
	}
}

// 反向：库里真实值、0.5Hz 内的标称差、多屏、找不到默认项 → 都沉默。
func TestDefaultDisplayRefreshSilent(t *testing.T) {
	for _, values := range []map[string]string{
		{"display.refresh": "90.0 Hz", "display.visibleDisplays": "默认显示 · 1080×2400 · 90.0 Hz"},
		{"display.refresh": "120.0 Hz", "display.visibleDisplays": "默认显示 · 1440×3216 · 120.0 Hz"},
		{"display.refresh": "60.0 Hz", "display.visibleDisplays": "默认显示 · 1080×2400 · 59.94 Hz"},
		{"display.refresh": "120.0 Hz", "display.visibleDisplays": "默认显示 · 1080×2340 · 120.0 Hz；副屏 · 800×600 · 60.0 Hz"},
		{"display.refresh": "120.0 Hz", "display.visibleDisplays": "副屏 · 800×600 · 60.0 Hz"},
		{"display.refresh": "120.0 Hz"},
	} {
		if gap := defaultDisplayRefreshFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
