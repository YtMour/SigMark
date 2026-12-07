package main

import (
	"strings"
	"testing"
)

// 「单位读懂了，但数值不可能是 RAM」是第三种形状，既不是 unparseable 也不是 profile_unset。
//
// 2026-12-08 审计：`gibValue` 能解析 `0.10 GiB`，旧实现直接把它从离散度比较里丢掉——
// 于是「四份内存读数一起被改成 0.1」与「一切正常」在报告上一模一样：
// 没有通道、没有缺口、覆盖率也不低。
func TestImplausibleRamValueIsRecordedNotDropped(t *testing.T) {
	values := map[string]string{
		"system.device":      "oriole",
		"system.model":       "Pixel 6",
		"memory.totalRam":    "0.10 GiB",
		"memory.physicalRam": "0.10 GiB",
	}
	score := scoreEvidenceAt(values, nil, 2026)
	found := ""
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonImplausibleRam {
			found = strings.Join(gap.Keys, ",")
		}
	}
	if found == "" {
		t.Fatalf("不合理的 RAM 数值被静默丢掉了：%+v", score.Undetermined)
	}
	if !strings.Contains(found, "memory.totalRam") || !strings.Contains(found, "memory.physicalRam") {
		t.Fatalf("缺口没点出是哪几行：%q", found)
	}
	// 它不许被当成 unparseable：两者修法不同，混在一起会让运维去补解析器。
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonUnparseable && strings.Contains(strings.Join(gap.Keys, ","), "memory.totalRam") {
			t.Fatalf("不合理值被归进了 UNPARSEABLE_RAM：%+v", gap)
		}
	}
}

// 反向：正常量级（≥0.5 GiB）不许产生这条缺口，否则每份报告都会多一条噪音。
func TestPlausibleRamValuesStayQuiet(t *testing.T) {
	values := map[string]string{
		"system.device":         "oriole",
		"system.model":          "Pixel 6",
		"memory.totalRam":       "7.44 GiB",
		"memory.physicalRam":    "7.44 GiB",
		"memory.kernelMemTotal": "7.44 GiB",
	}
	for _, gap := range scoreEvidenceAt(values, nil, 2026).Undetermined {
		if gap.Reason == scoreReasonImplausibleRam {
			t.Fatalf("正常量级报了不合理值：%+v", gap)
		}
	}
}
