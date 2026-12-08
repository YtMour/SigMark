package main

import "strings"

// CPU ABI 自洽：`abi64` 必须是 `abis` 的子集，且与 `arch` 相符。
//
// ## 为什么这条成立
//
// ABI 名是**标准枚举**（Android NDK 的固定列表），不是厂商自由发挥：
//
//	arm64-v8a  → 64 位 ARM  → arch 应含 aarch64 / arm64
//	armeabi-v7a → 32 位 ARM → arch 应含 armv7 / arm
//	x86_64 / x86
//
// 实测（库里 5 份报告）：`abi64=arm64-v8a`、`abi32=armeabi-v7a, armeabi`、
// `abis=arm64-v8a, armeabi-v7a, armeabi`、`arch=aarch64`——完全自洽。
//
// ## 判据只有两条（都是集合关系，不是猜测）
//
//  1. `abi64` 里的每一项都必须出现在 `abis` 里（`abis` 是设备支持的全部 ABI）。
//  2. `arch` 与 `abi64` 的位数必须一致：abi64 非空 → arch 不能是 32 位名（armv7 / x86 / i686）。
//
// 只记缺口不扣分：它证明「这份报告的三处声明互相对不上」，不证明「设备是假的」。
func abiConsistencyFinding(parameters []Parameter) *scoreUndetermined {
	abi64 := splitAbiList(parameterValue(parameters, "cpu.abi64"))
	abis := splitAbiList(parameterValue(parameters, "cpu.abis"))
	arch := identityComparableForm(parameterValue(parameters, "cpu.arch"))
	if len(abi64) == 0 || len(abis) == 0 {
		return nil
	}

	keys := []string{}
	// ① abi64 ⊆ abis
	if len(abis) > 0 {
		set := map[string]bool{}
		for _, abi := range abis {
			set[abi] = true
		}
		for _, abi := range abi64 {
			if !set[abi] {
				keys = append(keys, "cpu.abi64", "cpu.abis")
				break
			}
		}
	}
	// ② arch 与 abi64 的位数必须一致
	if arch != "" && isThirtyTwoBitArch(arch) && containsAny(abi64, "arm64-v8a", "x86_64") {
		keys = append(keys, "cpu.arch", "cpu.abi64")
	}
	if len(keys) == 0 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: dedupeStrings(keys),
		Reason: scoreReasonAbiInconsistent,
	}
}

// splitAbiList 把 `arm64-v8a, armeabi-v7a` 拆成小写集合（去空项）。
func splitAbiList(raw string) []string {
	out := []string{}
	for _, chunk := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '，'
	}) {
		value := identityComparableForm(strings.TrimSpace(chunk))
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

// isThirtyTwoBitArch 判断 arch 名是否是 32 位。
//
// 只认明确写法的 32 位名：`armv7l` / `armv7` / `i686` / `x86`（注意 `x86_64` 不算——
// 它是 64 位，用前缀匹配会把它误判成 32 位，所以这里用精确匹配加后缀排除）。
func isThirtyTwoBitArch(arch string) bool {
	switch arch {
	case "armv7", "armv7l", "armv8l", "i386", "i686", "x86":
		return true
	}
	return false
}

func containsAny(values []string, wanted ...string) bool {
	for _, value := range values {
		for _, candidate := range wanted {
			if value == candidate {
				return true
			}
		}
	}
	return false
}
