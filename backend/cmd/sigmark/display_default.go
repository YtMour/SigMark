package main

import "strings"

// 同一块屏幕的两次读数：`display.resolution` 与 `display.visibleDisplays` 里的「默认显示」。
//
// ## 为什么这条成立
//
// 两个字段都来自显示子系统，但走不同的调用：
//
//	display.resolution       ← DisplayMetrics（默认显示的宽高像素）
//	display.visibleDisplays  ← DisplayManager.getDisplays() 逐个列出的宽高与刷新率
//
// 默认显示只有一块，所以两处的宽高必须一致。不一致只可能是「其中一处被改过」——
// 这与 BL21（GLES 版本）同型：**同一个事实的两次独立观测**。
//
// ## 只在能找到「默认显示」那一项时比
//
// `visibleDisplays` 是分号分隔的列表（多屏设备会有多项）。找不到标记为「默认显示」的那项
// （或者列表只有别的屏）时**沉默**——认不出就不判，这是本批所有判据的同一条纪律。
//
// 实测（库里 5 份报告）：两处完全一致（1080×2400 / 1440×3216 / 1080×2340）。
//
// ## 口径：只记缺口，不扣分
func displayDefaultResolutionFinding(parameters []Parameter) *scoreUndetermined {
	width, height, okMetrics := parsePixelPair(parameterValue(parameters, "display.resolution"))
	if !okMetrics {
		return nil
	}
	defaultWidth, defaultHeight, okDefault := parseDefaultDisplaySize(
		parameterValue(parameters, "display.visibleDisplays"))
	if !okDefault {
		return nil
	}
	// 允许旋转：横向与纵向是同一块屏。
	sameOrientation := width == defaultWidth && height == defaultHeight
	rotated := width == defaultHeight && height == defaultWidth
	if sameOrientation || rotated {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"display.resolution", "display.visibleDisplays"},
		Reason: scoreReasonDisplayResolutionMismatch,
	}
}

// parseDefaultDisplaySize 从 `默认显示 · 1080×2400 · 90.0 Hz`（可能多段、分号分隔）里
// 取出「默认显示」那一项的宽高。
func parseDefaultDisplaySize(raw string) (float64, float64, bool) {
	if strings.TrimSpace(raw) == "" {
		return 0, 0, false
	}
	for _, entry := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '；' || r == ';' || r == '|'
	}) {
		if !strings.Contains(entry, "默认显示") {
			continue
		}
		// 去掉标签与刷新率，只留 `1080×2400` 这一段。
		for _, field := range strings.Split(entry, "·") {
			field = strings.TrimSpace(field)
			if strings.Contains(field, "×") || strings.Contains(field, "x") {
				if width, height, ok := parsePixelPair(field); ok {
					return width, height, true
				}
			}
		}
	}
	return 0, 0, false
}
