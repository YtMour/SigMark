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

// 余量只许是「小数点噪声」那个量级，不许变成「随便超都不管」。
//
// ## 为什么补这一条（变异测试发现的真空转）
//
// 2026-12-09 变异测试把 `allocated <= limit+1` 放宽成 `limit+100`，
// **整个包 84 个相关测试无一变红**——因为现有样本只有 256/256（边界）和 512/256（差 256，
// 远超 100）。于是「分配量超上限」这条判据可以在 [max+1, max+100] 这段区间上被悄悄关掉，
// 而没人知道。这正是「检验错误」：守卫还在、还是绿的，但保护面已经空了一块。
//
// 这条测试把区间**填满**：超上限 64 MiB（远超 1 MiB 余量、又远小于 256）必须出声。
func TestHeapLimitFlagsModerateOverrunNotJustHugeOne(t *testing.T) {
	gap := heapLimitFinding(scoreFixture(map[string]string{
		"runtime.heapAllocated": "320.0 MiB",
		"runtime.heapMax":       "256.0 MiB",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonHeapLimitInconsistent {
		t.Fatalf("分配 320 MiB 超过上限 256 MiB（超 64 MiB），必须报缺口：%+v", gap)
	}
}

// 另一侧同理：余量本身必须是小的。超上限 2 MiB 就该出声——
// 若哪天有人把余量放大到「几个 MiB」，这条会红，因为 2 MiB 的越界在真机上不是舍入噪声。
func TestHeapLimitToleranceStaysAtRoundingNoise(t *testing.T) {
	gap := heapLimitFinding(scoreFixture(map[string]string{
		"runtime.heapAllocated": "258.0 MiB",
		"runtime.heapMax":       "256.0 MiB",
	}, nil))
	if gap == nil {
		t.Fatalf("超上限 2 MiB 已超出 0.1 MiB 舍入噪声的范围，必须报缺口")
	}
	// 而 0.4 MiB 的越界必须沉默（那就是舍入噪声的量级）。
	if silent := heapLimitFinding(scoreFixture(map[string]string{
		"runtime.heapAllocated": "256.4 MiB",
		"runtime.heapMax":       "256.0 MiB",
	}, nil)); silent != nil {
		t.Fatalf("0.4 MiB 在舍入噪声内，不该报缺口：%+v", silent)
	}
}
