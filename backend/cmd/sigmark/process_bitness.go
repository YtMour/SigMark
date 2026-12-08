package main

import "strings"

// 进程位宽与架构能力自洽：64 位进程必须跑在 64 位能力上。
//
// ## 为什么这条成立
//
// `cpu.processBitness` 来自 `Process.is64Bit()`——它说的是**我们这个进程自己是几位**。
// 一个 64 位进程只能跑在支持 64 位 ABI 的设备上，所以：
//
//	processBitness=64  ⇒  arch 是 64 位名（aarch64 / arm64 / x86_64）
//	                  且 cpu.abi64 里至少有一个 64 位 ABI（arm64-v8a / x86_64）
//
// 反方向**不判**：32 位进程可以跑在 64 位内核上（很多应用至今只有 armeabi-v7a 包），
// 那是正常的，不是矛盾。
//
// 实测（库里 5 份报告）：全部 `64 / aarch64 / arm64-v8a`，满足。
//
// ## 它与 BL10（ABI 集合）的分工
//
// BL10 比的是「abi64 ⊆ abis」与「64 位 ABI 配 32 位 arch」。这条补的是另一半：
// 即使把 arch 与 abi64 **一起**改成 32 位的自洽组合，`processBitness` 仍会说「我是 64 位」——
// 那时只有这条判据能发现。
//
// ## 口径：只记缺口，不扣分
func processBitnessFinding(parameters []Parameter) *scoreUndetermined {
	bitness := parameterValue(parameters, "cpu.processBitness")
	if strings.TrimSpace(bitness) != "64" {
		return nil
	}
	arch := identityComparableForm(parameterValue(parameters, "cpu.arch"))
	abi64 := splitAbiList(parameterValue(parameters, "cpu.abi64"))

	keys := []string{}
	if arch != "" && !isSixtyFourBitArch(arch) {
		keys = append(keys, "cpu.processBitness", "cpu.arch")
	}
	if len(abi64) > 0 && !containsAny(abi64, "arm64-v8a", "x86_64") {
		keys = append(keys, "cpu.processBitness", "cpu.abi64")
	}
	if len(keys) == 0 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: dedupeStrings(keys),
		Reason: scoreReasonBitnessMismatch,
	}
}

// isSixtyFourBitArch 只认明确的 64 位 arch 名。
func isSixtyFourBitArch(arch string) bool {
	switch arch {
	case "aarch64", "arm64", "armv8", "x86_64", "amd64":
		return true
	}
	return false
}
