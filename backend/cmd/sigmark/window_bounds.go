package main

import (
	"strconv"
	"strings"
)

// 窗口不可能比屏幕大：用**面积**比较，不是逐边比较。
//
// ## 为什么用面积
//
// 逐边比较会在折叠机上误报：Galaxy Z Fold5（SM-F946B）实测 `windowSize=1080 × 2400`（外屏窗口）、
// `resolution=1812 × 2176`（内屏），2400 > 2176 但这不是缺陷——它只是外屏的窗口配内屏的分辨率。
// 面积上 2.59M < 3.94M，正常。面积还顺带解决旋转：横竖互换不改变面积。
//
// ## 容差 5%
//
// 实测最真实的偏差是 1080×2400 窗口对 1080×2340 屏幕（导航栏算进窗口高度），面积上 +2.6%。
// 2% 的容差会把这份真实报告判成缺陷——第一版就是 2%，测试立刻红。5% 能容下导航栏，
// 又抓得住「窗口翻倍」那种改写（4 倍面积）。
//
// ## 口径：只记缺口，不扣分
//
// 它证明「这份报告的两处尺寸自相矛盾」，不证明「设备是假的」。
func windowFitsDisplayFinding(parameters []Parameter) *scoreUndetermined {
	windowWidth, windowHeight, okWindow := parsePixelPair(parameterValue(parameters, "display.windowSize"))
	width, height, okDisplay := parsePixelPair(parameterValue(parameters, "display.resolution"))
	if !okWindow || !okDisplay {
		return nil
	}
	windowArea := windowWidth * windowHeight
	displayArea := width * height
	if displayArea <= 0 {
		return nil
	}
	if windowArea <= displayArea*1.05 {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"display.windowSize", "display.resolution"},
		Reason: scoreReasonWindowLargerThanDisplay,
	}
}

// parsePixelPair 读 `1080 × 2400` / `1080 × 2400 px` / `1080x2400` / `1080 * 2400`。
//
// 先统一乘号、再去掉**所有空格**：真实格式是 `1080 × 2400 px`（乘号两侧有空格），
// 按 Fields 切会把 "1080" 单独切出来，永远解析失败——第一版就这么错的，
// 探针测试立刻红（`reason code defined but no probe produced it`）。
func parsePixelPair(raw string) (float64, float64, bool) {
	normalized := strings.NewReplacer("×", "x", "*", "x", "X", "x", " ", "", "\t", "").Replace(raw)
	normalized = strings.TrimSuffix(normalized, "px")
	parts := strings.Split(normalized, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	first, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || first <= 0 {
		return 0, 0, false
	}
	second, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || second <= 0 {
		return 0, 0, false
	}
	return first, second, true
}
