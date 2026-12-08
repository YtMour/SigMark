package main

import "strings"

// 启动状态与 dm-verity 的自洽。
//
// ## 两条判据
//
// ① **`verifiedBoot` 的取值必须在已知词表里**（green / orange / yellow / red）。
//
//	它是 `ro.boot.verifiedbootstate` 的枚举，词表在 `propertyBootVocabulary` 里已经有一份
//	（attestation 那条判据用的就是它）——这里**复用**，不重抄。
//	取值不认识时记缺口：那要么是采集器写错，要么是被改过。
//
// ② **`verifiedBoot=green` 时 `verityMode` 必须是 enforcing**。
//
//	green 的含义是「启动链验证通过且 dm-verity 在强制执行」——这是同一个状态的两个面，
//	不是两个独立观测。green + logging/disabled 在真机上不会同时出现。
//
// ## 实测（库里 5 份报告）
//
//	orange + enforcing   ×2
//	green  + enforcing   ×3
//
// 两种组合都满足这两条。
//
// ## 口径：只记缺口，不扣分
//
// 它们证明「这份报告的启动状态自相矛盾或不认识」，不证明「设备是假的」。
func bootStateFinding(parameters []Parameter) *scoreUndetermined {
	raw := parameterValue(parameters, "environment.verifiedBoot")
	state := identityComparableForm(raw)
	if state == "" {
		return nil
	}
	// ① 词表：复用 attestation 那边的唯一一份定义。
	if _, _, known := propertyBootVocabulary(state); !known {
		return &scoreUndetermined{
			Axis: axisDeclaration, Keys: []string{"environment.verifiedBoot"},
			Reason: scoreReasonBootStateUnknown,
		}
	}
	// ② green ⇒ enforcing
	if state != "green" {
		return nil
	}
	verity := identityComparableForm(parameterValue(parameters, "environment.verityMode"))
	if verity == "" || verity == "enforcing" {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"environment.verifiedBoot", "environment.verityMode"},
		Reason: scoreReasonVerityNotEnforcingWhileVerified,
	}
}

// verityVocabularyKnown 判断 verityMode 的取值是否是 Android 的已知枚举。
//
// 单独抽出来是因为它只有一个用处：把「读到一个奇怪的 verity 值」与「读不到」分开。
// 不做的原因：`verityMode` 的取值集合随 Android 版本有增补，硬枚举会在新版上误报——
// 所以这里只用于**文档与测试**，不进判据。
func verityVocabularyKnown(value string) bool {
	switch identityComparableForm(strings.TrimSpace(value)) {
	case "enforcing", "logging", "disabled":
		return true
	}
	return false
}
