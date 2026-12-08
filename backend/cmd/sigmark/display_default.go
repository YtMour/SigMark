package main

import "strings"

// 同一块屏的两次读数：`display.resolution` / `display.refresh` 与
// `display.visibleDisplays` 里「默认显示」那一项的宽高与刷新率。
//
// ## 为什么这两条成立
//
// 两类字段都来自显示子系统，但走不同的调用：
//
//	display.resolution / refresh  ← DisplayMetrics / Display.getRefreshRate()
//	display.visibleDisplays       ← DisplayManager.getDisplays() 逐个列出的宽高与刷新率
//
// 默认显示只有一块，所以两处的宽高与刷新率必须一致。不一致只可能是「其中一处被改过」——
// 这与 BL21（GLES 版本）同型：**同一个事实的两次独立观测**。
//
// 改刷新率（90 → 120）能让机器看起来更新，而 `visibleDisplays` 里的当前模式不会跟着改；
// 改分辨率同理。
//
// ## 只在能找到「默认显示」那一项时比
//
// `visibleDisplays` 是分号分隔的列表（多屏设备会有多项）。找不到标记为「默认显示」的那项时
// **沉默**——认不出就不判，这是本批所有判据的同一条纪律。
//
// 实测（库里 5 份报告）：宽高与刷新率两处全部一致。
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

// defaultDisplayRefreshFinding：`display.refresh` 必须等于「默认显示」那一项的刷新率。
func defaultDisplayRefreshFinding(parameters []Parameter) *scoreUndetermined {
	declared, okDeclared := parseHz(parameterValue(parameters, "display.refresh"))
	actual, okActual := defaultDisplayRefreshHz(parameterValue(parameters, "display.visibleDisplays"))
	if !okDeclared || !okActual {
		return nil
	}
	// 0.5 Hz 容差：60.0 与 59.94 这类标称差在真机上存在。
	if diff := declared - actual; diff < 0.5 && diff > -0.5 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"display.refresh", "display.visibleDisplays"},
		Reason: scoreReasonDisplayRefreshMismatch,
	}
}

// defaultDisplayEntry 取出 visibleDisplays 里标记为「默认显示」的那一段（没有则空串）。
func defaultDisplayEntry(raw string) string {
	for _, entry := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '；' || r == ';' || r == '|'
	}) {
		if strings.Contains(entry, "默认显示") {
			return entry
		}
	}
	return ""
}

// parseDefaultDisplaySize 从 `默认显示 · 1080×2400 · 90.0 Hz` 里取出宽高。
func parseDefaultDisplaySize(raw string) (float64, float64, bool) {
	entry := defaultDisplayEntry(raw)
	if entry == "" {
		return 0, 0, false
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
	return 0, 0, false
}

// defaultDisplayRefreshHz 从同一段里取刷新率。
func defaultDisplayRefreshHz(raw string) (float64, bool) {
	entry := defaultDisplayEntry(raw)
	if entry == "" {
		return 0, false
	}
	for _, field := range strings.Split(entry, "·") {
		field = strings.TrimSpace(field)
		if !strings.Contains(field, "Hz") {
			continue
		}
		if rate, ok := parseHz(field); ok {
			return rate, true
		}
	}
	return 0, false
}
