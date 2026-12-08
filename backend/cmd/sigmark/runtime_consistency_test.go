package main

import "testing"

// 堆：分配量不可能超过上限。真机实测 50.3–256.0 MiB，max 恒为 256.0。
func TestHeapLimitFlagsAllocationAboveCap(t *testing.T) {
	gap := heapLimitFinding(scoreFixture(map[string]string{
		"runtime.heapAllocated": "512.0 MiB",
		"runtime.heapMax":       "256.0 MiB",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonHeapLimitInconsistent {
		t.Fatalf("分配量超上限没有报缺口：%+v", gap)
	}
}

// 反向：库里的真实组合必须沉默（含 allocated == max 的边界）。
func TestHeapLimitSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"256.0 MiB", "256.0 MiB"}, {"50.3 MiB", "256.0 MiB"},
		{"62.8 MiB", "256.0 MiB"}, {"70.2 MiB", "256.0 MiB"},
	} {
		values := map[string]string{"runtime.heapAllocated": pair[0], "runtime.heapMax": pair[1]}
		if gap := heapLimitFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", pair, gap)
		}
	}
}

// 明确**不**检查 allocated + free ≤ max：实测 256.0 + 251.3 = 507.3 > 256，
// 说明 heapFree 的口径不是「上限减已用」。这条测试把那个「顺手加上」的诱惑钉死。
func TestHeapFreeIsNotCheckedAgainstMax(t *testing.T) {
	values := map[string]string{
		"runtime.heapAllocated": "256.0 MiB",
		"runtime.heapFree":      "251.3 MiB",
		"runtime.heapMax":       "256.0 MiB",
	}
	if gap := heapLimitFinding(scoreFixture(values, nil)); gap != nil {
		t.Fatalf("把 heapFree 也算进去会误报真实报告：%+v", gap)
	}
}

// 刷新率必须在模式列表里。
func TestRefreshModeFlagsRateOutsideModes(t *testing.T) {
	gap := refreshModeFinding(scoreFixture(map[string]string{
		"display.refresh": "120.0 Hz",
		"display.modes":   "1080×2400 @ 60.0 Hz；1080×2400 @ 90.0 Hz",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonRefreshNotInModes {
		t.Fatalf("120Hz 不在 60/90 的模式列表里，没有报缺口：%+v", gap)
	}
}

// 反向：库里三种真实组合必须沉默。
func TestRefreshModeSilentOnRealValues(t *testing.T) {
	for _, pair := range [][2]string{
		{"120.0 Hz", "1080×2340 @ 120.0 Hz"},
		{"90.0 Hz", "1080×2400 @ 60.0 Hz；1080×2400 @ 90.0 Hz"},
		{"120.0 Hz", "1440×3216 @ 120.0 Hz"},
	} {
		values := map[string]string{"display.refresh": pair[0], "display.modes": pair[1]}
		if gap := refreshModeFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 是真实组合，却被报了缺口：%+v", pair, gap)
		}
	}
}
