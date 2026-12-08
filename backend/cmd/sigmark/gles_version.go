package main

import (
	"strconv"
	"strings"
)

// 同一个事实的两次读数：系统声明的 GLES 版本 vs 驱动实测的 GLES 版本。
//
// ## 为什么这条成立
//
//	`runtime.openGlEs`          ← PackageManager.getSystemAvailableFeatures()
//	                              （系统**声明**支持到哪个 GLES 版本）
//	`runtime.glesProbeVersion`  ← 真正建了 EGL 上下文后读到的**驱动**版本
//
// 正常情况下两者相等（系统声明就是驱动能力）。不相等有两种来源：
//   - 系统配置被改过（声明写 3.2 而驱动只有 3.1）；
//   - 驱动被换过而系统配置没跟着改。
//
// 两种都值得看一眼，所以**只记缺口、不扣分**——它也确实是偶尔能合法出现的
// （厂商声明保守、驱动比声明高一级），所以不做成罪名。
//
// ## 只在探测通过时比
//
// `runtime.glesProbeResult != pass` 时，`glesProbeVersion` 可能是失败那次的残值；
// 拿它去比会得出「版本不符」的假结论。这一条是判据能不能用的前提。
//
// 实测（库里 5 份报告）：两者都是 `3.2`，全部相等。
func glesVersionFinding(parameters []Parameter) *scoreUndetermined {
	if identityComparableForm(parameterValue(parameters, "runtime.glesProbeResult")) != "pass" {
		return nil
	}
	declared, okDeclared := parseVersionPair(parameterValue(parameters, "runtime.openGlEs"))
	actual, okActual := parseVersionPair(parameterValue(parameters, "runtime.glesProbeVersion"))
	if !okDeclared || !okActual {
		return nil
	}
	if declared == actual {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"runtime.openGlEs", "runtime.glesProbeVersion"},
		Reason: scoreReasonGlesVersionMismatch,
	}
}

// parseVersionPair 把 `3.2` / `3.2.0` / `OpenGL ES 3.2` 归一成 `主.次`。
//
// 只比主次：补丁位在驱动里常见 `3.2.0` 与 `3.2` 两种写法，比了就是噪音。
func parseVersionPair(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	// 取第一个形如 X.Y 的片段。
	for _, field := range strings.Fields(trimmed) {
		parts := strings.Split(field, ".")
		if len(parts) < 2 {
			continue
		}
		major, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		minor, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		return strconv.Itoa(major) + "." + strconv.Itoa(minor), true
	}
	return "", false
}
