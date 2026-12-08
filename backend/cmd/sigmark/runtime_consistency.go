package main

import (
	"strconv"
	"strings"
)

// 两条「不可能」的自洽检查：堆上限与刷新率。
//
// 它们都不是登记表判据，而是**同一条报告内部的算术**——所以不需要基线、不需要扩表，
// 也不会因为机型不同而误报。这正是 BL4（屏幕几何）那条被验证有效的形状，这里复用。
//
// ## ① 堆：分配量不可能超过上限
//
// ART 的 `heapMax` 是进程堆的增长上限，`heapAllocated` 是当前堆大小。
// `heapAllocated > heapMax` 在真机上不可能出现。实测库里 5 份报告：allocated 50.3–256.0 MiB、
// max 恒为 256.0 MiB，全部满足。改 `heapMax` 把它改小，这条立刻出声。
//
// 注意**不检查** `heapAllocated + heapFree ≤ heapMax`：实测 256.0 + 251.3 = 507.3 > 256，
// 说明 `heapFree` 的口径不是「上限减去已用」（它是 ART 内部的可分配余量）。
// 拿它做判据会在真机上误报——这条注释就是防止下一个人「顺手」把它加上。
//
// ## ② 刷新率必须在模式列表里
//
// `display.refresh` 是当前模式的刷新率，`display.modes` 是可用模式列表。
// 实测库里 5 份：`120.0 Hz` 配 `@ 120.0 Hz`、`90.0 Hz` 配 `@ 60.0 Hz；@ 90.0 Hz`，全部对得上。
// 把 refresh 改成 120 而 modes 里只有 60/90，就是「改了一处没改另一处」。
//
// 两条都只报缺口、不扣分：它们证明「这份报告自相矛盾」，不证明「设备是假的」。
func heapLimitFinding(parameters []Parameter) *scoreUndetermined {
	allocated, okAllocated := parseMiB(parameterValue(parameters, "runtime.heapAllocated"))
	limit, okLimit := parseMiB(parameterValue(parameters, "runtime.heapMax"))
	if !okAllocated || !okLimit {
		return nil
	}
	// 留 1 MiB 余量：四舍五入到 0.1 MiB 的两个数相等时不该判矛盾。
	if allocated <= limit+1 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"runtime.heapAllocated", "runtime.heapMax"},
		Reason: scoreReasonHeapLimitInconsistent,
	}
}

func refreshModeFinding(parameters []Parameter) *scoreUndetermined {
	refresh, okRefresh := parseHz(parameterValue(parameters, "display.refresh"))
	modes := parseModeRates(parameterValue(parameters, "display.modes"))
	if !okRefresh || len(modes) == 0 {
		return nil
	}
	for _, rate := range modes {
		// 0.5 Hz 容差：60.0 / 59.94 这类标称差在真机上存在。
		if diff := refresh - rate; diff < 0.5 && diff > -0.5 {
			return nil
		}
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"display.refresh", "display.modes"},
		Reason: scoreReasonRefreshNotInModes,
	}
}

// parameterValue 取一个参数的可读值（读不到返回空串）。
func parameterValue(parameters []Parameter, key string) string {
	for _, parameter := range parameters {
		if parameter.Group+"."+parameter.Key != key {
			continue
		}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			return strings.TrimSpace(*parameter.Value)
		}
		return ""
	}
	return ""
}

// parseMiB 读 `256.0 MiB` / `256 MiB` / `1.5 GiB`。
func parseMiB(raw string) (float64, bool) {
	fields := strings.Fields(raw)
	if len(fields) < 2 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value < 0 {
		return 0, false
	}
	switch strings.ToLower(fields[1]) {
	case "mib", "mb":
		return value, true
	case "gib", "gb":
		return value * 1024, true
	case "kib", "kb":
		return value / 1024, true
	}
	return 0, false
}

// parseHz 读 `120.0 Hz` / `120`。
func parseHz(raw string) (float64, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

// parseModeRates 从 `1080×2400 @ 60.0 Hz；1080×2400 @ 90.0 Hz` 里抽出所有刷新率。
func parseModeRates(raw string) []float64 {
	out := []float64{}
	for _, chunk := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '；' || r == ';' || r == '|'
	}) {
		at := strings.Index(chunk, "@")
		if at < 0 {
			continue
		}
		if rate, ok := parseHz(chunk[at+1:]); ok {
			out = append(out, rate)
		}
	}
	return out
}
