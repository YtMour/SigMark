package main

import "testing"

// 审计 backlog 里的一条：**已登记 SoC，而 cpu.cpuParts 读不到 → 静默**。
//
// 2026-12-08 第三轮复盘：这条**已经被**同一天的「hardware 的 not_observed 分支补缺口出口」
// 覆盖了（那段改动让聚合状态不再是唯一出口：读不到的通道会被单独点名）。
// 这里把它钉成永久守卫，免得下一次审计再从「代码里没有 cores 通道的分支」推出「它静默」。
//
// 判据：缺口里必须出现 `cpu.cpuParts` 这个**字段名**——不是 `cpu_core_set` 这个通道名。
// 两套名字并存是这个仓库的常态，写错一次会让缺口指着一个查不到的字段。
func TestRegisteredSocWithUnreadableCoresIsNamed(t *testing.T) {
	values := map[string]string{
		"system.socModel": "Tensor", // 已登记：gs101
		"system.device":   "oriole",
		"cpu.hardware":    "oriole",
		"system.board":    "oriole",
	}
	score := scoreEvidenceAt(values, map[string]string{"cpu.cpuParts": "UNAVAILABLE"}, 2026)
	for _, gap := range score.Undetermined {
		for _, key := range gap.Keys {
			if key == "cpu.cpuParts" {
				return
			}
		}
	}
	t.Fatalf("cpu.cpuParts 读不到却没被点名（静默）：%+v", score.Undetermined)
}
