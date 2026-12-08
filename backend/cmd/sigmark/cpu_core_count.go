package main

import (
	"strconv"
	"strings"
)

// CPU 核数：可用核数不可能超过内核配置的核数。
//
// ## 这条为什么成立
//
// `cpu.coresConfigured` 是内核配置出来的核数（硬件的），`cpu.cores` 是
// `Runtime.availableProcessors()`（能用的）。有核被 hotplug 掉时 `cores < configured`，
// 但**反过来的情形不存在**：能用的核不可能是硬件里没有的。
//
// 实测（库里 5 份报告）：两组都是 `cores=8 / configured=8`，另有 3 份 `9/9`——全部满足。
//
// ## 为什么**不做**「核集之和 == cores」那条
//
// 第一版写的就是它，语料立刻抓到 3 份反例：`cores=9` 而 `cpu.cpuParts` 合计只有 8。
// 原因是逐核读 MIDR 时某一核可能读失败，于是签名只有 8 段。这个形状与
// 「把 cores 从 8 改成 9 来伪造档次」**在算术上完全无法区分**——两个都是 sum < cores。
// 判据若无法区分「读少了一个」与「声明多了一个」，就不能做。
//
// 这与 BL8（电池电流方向不是不变量）同类：**关系不成立就不做**，而不是调阈值。
// 真正能守住的是「可用 ≤ 配置」这个方向，它只有一种失败可能：声明了硬件里没有的核。
//
// ## 口径：只记缺口，不扣分
func coresConfiguredFinding(parameters []Parameter) *scoreUndetermined {
	cores, okCores := parseInteger(parameterValue(parameters, "cpu.cores"))
	configured, okConfigured := parseInteger(parameterValue(parameters, "cpu.coresConfigured"))
	if !okCores || !okConfigured || configured == 0 {
		return nil
	}
	if cores <= configured {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"cpu.cores", "cpu.coresConfigured"},
		Reason: scoreReasonCoreCountMismatch,
	}
}

// parseInteger 读 `8` / `8 核`。
func parseInteger(raw string) (int, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.Atoi(fields[0])
	if err != nil || value < 0 {
		return 0, false
	}
	return value, true
}
