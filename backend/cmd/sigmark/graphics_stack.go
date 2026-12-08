package main

import (
	"strings"
)

// 图形栈自洽检查：`glesVendor` / `glesRenderer` / `glesProbeResult` 三者要能对上。
//
// ## 为什么这条值得做
//
// 伪装机最省事的做法之一是把 GPU 字符串改成另一家的（`Mali-G78` → `Adreno (TM) 740`），
// 而 `glesVendor` 与探测结果不一定跟着改。三者关系是：
//
//	vendor=Qualcomm  ↔  renderer 里应出现 Adreno
//	vendor=ARM       ↔  renderer 里应出现 Mali / Immortalis / PowerVR(部分)
//	probeResult=pass ↔  至少 vendor 与 renderer 都读到了
//
// ## 口径：只报缺口，不扣分
//
// 因为 vendor 与 renderer 的对应不是硬规则：PowerVR 的 vendor 可能报 `Imagination`，
// 也可能报 `ARM`（历史原因）；模拟器的 vendor 常是 `Google (Android Emulator)`。
// 所以只记缺口，让读者看到「这一对没对上」，由人判断。
//
// `gpu_family` 那条（身份级、能压档）仍然只看 renderer 与声明 SoC 的对应，
// 这条不碰它——两者回答不同问题：那条问「是不是换了芯片」，这条问「图形栈自己前后一致吗」。
func graphicsStackFinding(parameters []Parameter) *scoreUndetermined {
	read := func(key string) string {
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
	vendor := identityComparableForm(read("runtime.glesVendor"))
	renderer := identityComparableForm(read("runtime.glesRenderer"))
	probe := identityComparableForm(read("runtime.glesProbeResult"))
	if vendor == "" || renderer == "" {
		// 缺一侧：那是别的缺口的事（glesRenderer 读不到已有 unparseable 出口）。
		return nil
	}

	keys := []string{}
	// ① vendor 与 renderer 是否指向同一家。
	if !graphicsVendorMatchesRenderer(vendor, renderer) {
		keys = append(keys, "runtime.glesVendor", "runtime.glesRenderer")
	}
	// ② 探测结果为 pass，但两条读数之一其实是垃圾（数字串/空）：那次 pass 是假的。
	if probe == "pass" && (!hasASCIILetter(renderer) || !hasASCIILetter(vendor)) {
		keys = append(keys, "runtime.glesProbeResult")
	}
	if len(keys) == 0 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: dedupeStrings(keys),
		Reason: scoreReasonGraphicsStackInconsistent,
	}
}

// graphicsVendorMatchesRenderer 是「同一家」的宽松判断。
//
// 宽松是刻意的：它只抓**明显矛盾**（Qualcomm 的 vendor 配 Mali 的 renderer）。
// 认不出的厂商名（模拟器、小众 IP）一律返回 true——认不出不等于矛盾。
func graphicsVendorMatchesRenderer(vendor, renderer string) bool {
	switch {
	case strings.Contains(vendor, "qualcomm") || strings.Contains(vendor, "adreno"):
		return strings.Contains(renderer, "adreno")
	case strings.Contains(vendor, "arm"):
		return strings.Contains(renderer, "mali") || strings.Contains(renderer, "immortalis")
	case strings.Contains(vendor, "imagination") || strings.Contains(vendor, "powervr"):
		return strings.Contains(renderer, "powervr")
	}
	// 认不出的厂商：不下结论。
	return true
}
