package main

import "strings"

// `cpu.hardware` 的代号自洽检查（BL3 剩下的那一半）。
//
// ## 为什么不能直接跟 device 比
//
// `ro.hardware` 在各家的含义不同（2026-12-08 实测库里 5 份报告）：
//
//	Pixel   → oriole（代号）
//	小米/一加 → qcom / mt6833 / mtk（SoC 平台名）
//	三星    → exynos（厂商名）
//
// 所以「hardware 必须等于 device」是错的判据——库里 3/5 的报告会被它误报。
//
// ## 判据只认一件事：hardware 是**另一台已登记机型的代号**
//
// 与 product 那条同一口径：只有当 hardware 落在 `modelCodenameExpectations` 的代号集合里、
// 且不属于本机时，才算矛盾。`qcom` / `mtk` / `exynos` 这类平台名不在集合里 → 沉默。
//
// 这一档的好处是**零新增误报面**：它只会在「设备抄了另一台已登记机型的代号」时出声，
// 而那正是我们要抓的伪装形态。
func hardwareCodenameConflict(parameters []Parameter) *scoreDeduction {
	read := func(key string) string {
		for _, parameter := range parameters {
			if parameter.Group+"."+parameter.Key != key {
				continue
			}
			if parameter.Status == "AVAILABLE" && parameter.Value != nil {
				return identityComparableForm(strings.TrimSpace(*parameter.Value))
			}
			return ""
		}
		return ""
	}
	device := read("system.device")
	hardware := read("cpu.hardware")
	if device == "" || hardware == "" {
		return nil
	}
	if codenameSameFamily(hardware, device) {
		return nil
	}
	foreign := registeredModelOfCodename(hardware)
	if foreign == "" {
		// 平台名 / 厂商名 / 未登记代号：无从判断，沉默。
		return nil
	}
	return &scoreDeduction{
		Code: scoreCodeHardwareCodenameConflict, Label: "hardware_codename_conflict",
		Axis: axisDeclaration, Points: scoreHardwareCodenamePoints,
		Keys: []string{"cpu.hardware", "system.device"},
		Detail: "cpu.hardware 写着 " + hardware + "（那是另一台已登记机型 " + foreign +
			" 的代号），设备却声明自己是 " + device +
			"。ro.hardware 由镜像决定，改属性不会跟着改",
	}
}
