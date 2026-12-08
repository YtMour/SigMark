package main

import "testing"

// 同一块屏的两次读数：DisplayMetrics vs visibleDisplays 的「默认显示」项。
//
// 实测（库里 5 份报告）：1080×2400、1440×3216、1080×2340 三组两处都一致。
func TestDisplayDefaultResolutionFlagsMismatch(t *testing.T) {
	gap := displayDefaultResolutionFinding(scoreFixture(map[string]string{
		"display.resolution":      "1080 × 2400",
		"display.visibleDisplays": "默认显示 · 1440×3216 · 120.0 Hz",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonDisplayResolutionMismatch {
		t.Fatalf("两处分辨率不同，没有报缺口：%+v", gap)
	}
}

// 反向：库里三组真实值、旋转（宽高互换）、多屏但默认项对得上、找不到默认项 → 都沉默。
func TestDisplayDefaultResolutionSilent(t *testing.T) {
	for _, values := range []map[string]string{
		{"display.resolution": "1080 × 2400", "display.visibleDisplays": "默认显示 · 1080×2400 · 90.0 Hz"},
		{"display.resolution": "1440 × 3216", "display.visibleDisplays": "默认显示 · 1440×3216 · 120.0 Hz"},
		{"display.resolution": "1080 × 2340", "display.visibleDisplays": "默认显示 · 1080×2340 · 120.0 Hz"},
		// 旋转：同一块屏，宽高互换
		{"display.resolution": "1080 × 2400", "display.visibleDisplays": "默认显示 · 2400×1080 · 60.0 Hz"},
		// 多屏：默认项对得上就沉默
		{"display.resolution": "1080 × 2400", "display.visibleDisplays": "默认显示 · 1080×2400 · 90.0 Hz；副屏 · 1920×1080 · 60.0 Hz"},
		// 找不到默认项：认不出就不判
		{"display.resolution": "1080 × 2400", "display.visibleDisplays": "副屏 · 800×600 · 60.0 Hz"},
		{"display.resolution": "1080 × 2400"},
	} {
		if gap := displayDefaultResolutionFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
