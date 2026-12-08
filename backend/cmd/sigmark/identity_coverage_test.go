package main

import "testing"

// 身份与构建类字段读不到 → 缺口；行不在档 → 沉默；已被点名 → 不重复。
//
// 这三条来自 2026-12-08 的盲区扫描：system.buildId / system.brand / system.type
// 在 5 份报告上改了都没人发现，因为它们只在「有值」时才被 rom-review 与配置一致码使用，
// 「读不到」这件事从来没人说。
func TestIdentityCoverageGapNamesUnreadableFields(t *testing.T) {
	values := map[string]string{
		"system.device": "oriole",
		"system.model":  "Pixel 6",
	}
	statuses := map[string]string{
		"system.buildId": "UNAVAILABLE",
		"system.brand":   "RESTRICTED",
		"system.type":    "AVAILABLE",
	}
	score := scoreEvidenceAt(values, statuses, 2026)

	found := map[string]bool{}
	for _, gap := range score.Undetermined {
		for _, key := range gap.Keys {
			found[key] = true
		}
	}
	if !found["system.buildId"] {
		t.Fatalf("buildId 读不到却没被点名：%+v", score.Undetermined)
	}
	if !found["system.brand"] {
		t.Fatalf("brand 被拒读却没被点名：%+v", score.Undetermined)
	}
	// 不许变成扣分：缺口回答的是「核过没有」，不是「是不是假的」。
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == "IDENTITY_COVERAGE" {
				t.Fatalf("覆盖缺口被当成了扣分：%+v", deduction)
			}
		}
	}
}

// 反向：字段全可读时，这条缺口一条都不许出现（否则每份报告都多一条噪音）。
func TestIdentityCoverageGapSilentWhenEverythingReadable(t *testing.T) {
	values := map[string]string{
		"system.device":  "oriole",
		"system.model":   "Pixel 6",
		"system.buildId": "AP2A.240905.003.F1",
		"system.brand":   "google",
		"system.type":    "user",
		"system.board":   "oriole",
		"system.product": "oriole",
		"cpu.hardware":   "oriole",
	}
	for _, gap := range scoreEvidenceAt(values, nil, 2026).Undetermined {
		for _, key := range gap.Keys {
			switch key {
			case "system.buildId", "system.brand", "system.type", "system.board", "system.product", "cpu.hardware":
				// 只有「不在档」或「已被别的缺口点名」时才允许出现，这里全部可读，不该出现。
				if gap.Reason == scoreReasonUnparseable || gap.Reason == "UNAVAILABLE" {
					t.Fatalf("全部可读却报了 %s（reason=%s）", key, gap.Reason)
				}
			}
		}
	}
}

// 去重：同一个键被别的缺口点过名，就不再重复报。
func TestIdentityCoverageGapDoesNotDuplicateNamedKeys(t *testing.T) {
	existing := []scoreUndetermined{
		{Axis: axisDeclaration, Keys: []string{"system.buildId"}, Reason: "UNAVAILABLE"},
	}
	gap := identityCoverageGap([]Parameter{
		{Group: "system", Key: "buildId", Status: "UNAVAILABLE"},
	}, existing)
	if gap != nil {
		t.Fatalf("已被点名的键又报了一次：%+v", gap)
	}
}
