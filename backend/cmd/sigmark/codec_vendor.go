package main

import "strings"

// 编解码器厂商前缀必须与 SoC 厂商一致。
//
// ## 为什么这条成立
//
// Android 的 Codec2 组件名带厂商前缀，由 SoC 厂商决定：
//
//	c2.qti.*    → Qualcomm
//	c2.exynos.* → Samsung Exynos（含 Google Tensor：G1/G2 的视频编解码沿用 Exynos 组件）
//	c2.mtk.*    → MediaTek
//
// 实测（库里 5 份报告）：
//
//	Pixel 6（hardware=oriole）→ c2.exynos.h264.decoder   ← Tensor 沿用 Exynos 组件
//	NE2213（hardware=qcom）   → c2.qti.avc.decoder
//	SM-S911B（hardware=qcom） → c2.exynos.h264.decoder   ← **矛盾**
//
// ## 判据只在「厂商关键字明确」时出声
//
// 只认 `qcom` / `exynos` / `mtk` 三个明确关键字：`hardware` 是代号（`oriole`）或空时一律沉默——
// 认不出不等于矛盾（BL5 那次把 Imagination 当「认不出」写错期望，就是这条纪律的来源）。
//
// 口径：只记缺口，不扣分。它证明「这份报告的两处声明指向不同厂商」，不证明「设备是假的」。
func codecVendorFinding(parameters []Parameter) *scoreUndetermined {
	hardware := identityComparableForm(parameterValue(parameters, "cpu.hardware"))
	if hardware == "" {
		return nil
	}
	// 只认明确的厂商关键字。
	vendor := ""
	switch {
	case strings.Contains(hardware, "qcom") || strings.Contains(hardware, "qualcomm"):
		vendor = "qti"
	case strings.Contains(hardware, "exynos"):
		vendor = "exynos"
	case strings.Contains(hardware, "mtk") || strings.Contains(hardware, "mediatek"):
		vendor = "mtk"
	default:
		return nil
	}

	// 逐个编解码器字段检查：只要有一个**明确是别家**的前缀，就算矛盾。
	keys := []string{}
	// 只读 `media.avcDecoder`：字段字典核对过，`avcEncoder` / `hevcDecoder` / `hevcEncoder`
	// **不在字段集 34 里**（语料 75 份也没有）。列进循环等于写了三条永不执行的分支。
	for _, key := range []string{
		"media.avcDecoder",
	} {
		component := identityComparableForm(parameterValue(parameters, key))
		if component == "" || !strings.HasPrefix(component, "c2.") {
			continue
		}
		actual := codecVendorOf(component)
		if actual == "" || actual == vendor {
			continue
		}
		keys = append(keys, key, "cpu.hardware")
	}
	if len(keys) == 0 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: dedupeStrings(keys),
		Reason: scoreReasonCodecVendorMismatch,
	}
}

// codecVendorOf 从 `c2.qti.avc.decoder` 里取出厂商段；认不出返回空串。
func codecVendorOf(component string) string {
	parts := strings.Split(component, ".")
	if len(parts) < 3 || parts[0] != "c2" {
		return ""
	}
	switch parts[1] {
	case "qti", "exynos", "mtk":
		return parts[1]
	}
	return ""
}
