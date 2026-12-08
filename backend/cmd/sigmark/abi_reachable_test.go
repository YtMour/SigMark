package main

import "testing"

// 探针：ABI_INCONSISTENT 必须能从真实载荷造出来。
// 单独成文件是因为原来的探针集（score_unparseable_ram_test.go）用的是 scoreDevice，
// 而 abiConsistencyFinding 挂在 declarationAxis 上——那条路径要求 fieldSet 足够新。
func TestAbiInconsistentIsReachableFromAPayload(t *testing.T) {
	score := scoreEvidenceAt(map[string]string{
		"cpu.abi64":     "arm64-v8a",
		"cpu.abis":      "armeabi-v7a, armeabi",
		"system.device": "oriole",
	}, nil, 2026)
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonAbiInconsistent {
			return
		}
	}
	t.Fatalf("ABI 矛盾没有变成缺口：%+v", score.Undetermined)
}
