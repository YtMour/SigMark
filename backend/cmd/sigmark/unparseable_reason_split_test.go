package main

import (
	"strings"
	"testing"
)

// 「值读不懂」这条出口覆盖的不只是内存。
//
// 2026-12-08 审计（原因码错名）：`basisKeys(hardware, unparseableBasisPrefix)` 一条口子
// 把所有键都报成 `UNPARSEABLE_RAM`，而那条文案说的是「读到内存值，但按它声明的单位读不出数」。
// 运维看到 `environment.fileIntegrity` 被归成「内存解析不了」，只会去查一个不存在的解析器。
func TestUnparseableReasonIsSplitByFieldFamily(t *testing.T) {
	// 内存字段：仍然是 UNPARSEABLE_RAM（文案与字段对得上）。
	memScore := scoreEvidenceAt(map[string]string{
		"system.device":      "oriole",
		"memory.totalRam":    "not-a-size",
		"memory.physicalRam": "not-a-size",
	}, nil, 2026)
	memKeys := gapKeysByReason(memScore, scoreReasonUnparseable)
	if joined := strings.Join(memKeys, ","); !strings.Contains(joined, "memory.totalRam") {
		t.Fatalf("内存字段的垃圾值没有归进 UNPARSEABLE_RAM：%+v", memScore.Undetermined)
	}

	// 非内存字段：走 UNPARSEABLE_VALUE，且**不许**同时出现在 UNPARSEABLE_RAM 里。
	otherScore := scoreEvidenceAt(map[string]string{
		"system.device":        "oriole",
		fileIntegrityParameter: "garbage",
	}, nil, 2026)
	otherKeys := strings.Join(gapKeysByReason(otherScore, scoreReasonUnparseableValue), ",")
	if !strings.Contains(otherKeys, fileIntegrityParameter) {
		t.Fatalf("非内存字段的垃圾值没有归进 UNPARSEABLE_VALUE：%+v", otherScore.Undetermined)
	}
	if again := strings.Join(gapKeysByReason(otherScore, scoreReasonUnparseable), ","); strings.Contains(again, fileIntegrityParameter) {
		t.Fatalf("非内存字段同时被归进了 UNPARSEABLE_RAM：%q", again)
	}
}
