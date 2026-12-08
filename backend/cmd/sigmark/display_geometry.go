package main

import (
	"math"
	"strconv"
	"strings"
)

// 屏幕几何一致性：分辨率、密度、物理尺寸三者必须自洽。
//
// ## 为什么这条是新判据（不是补缺口）
//
// 三个字段都来自 `DisplayMetrics`，但走的是不同的量：
//
//	resolution   = 宽 × 高（像素）
//	densityDpi   = 每英寸点数
//	sizeEstimate = 对角线英寸
//
// 三者满足 `对角线像素 / dpi ≈ 对角线英寸`。这是**纯几何**关系，不依赖任何登记表、
// 不需要基线——所以它能抓一种很常见的伪装手法：**改 densityDpi 来改屏幕观感**
// （把 420 改成 160，界面立刻像另一台机器），而分辨率与尺寸不会跟着变。
//
// ## 为什么只报缺口、不扣分
//
// 真机的 `densityDpi` 与 `xdpi/ydpi` 本来就不是同一个数（前者是密度桶，后者是物理 dpi），
// `sizeEstimate` 用的是后者。实测库里 5 份报告：1080×2400@420 算出 6.27 英寸、报告写 6.4；
// 1440×3216 算出 6.29、报告写 6.7——**偏差 2%~6% 是正常的**。
//
// 所以容差给到 25%：只有「差得像另一台机器」才出声。那一档已经足够说明问题
// （420→160 会让 6.4 英寸算成 16.8 英寸），但把它做成扣分仍会误伤工程机与折叠屏，
// 因此本轮只记缺口。
const displayGeometryTolerance = 0.25

// displayGeometryFinding 返回一条缺口；三者不全或解析不了时返回 nil（沉默）。
func displayGeometryFinding(parameters []Parameter) *scoreUndetermined {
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
	width, height, ok := parseDisplayResolution(read("display.resolution"))
	if !ok {
		return nil
	}
	dpi, ok := parseDisplayDpi(read("display.densityDpi"))
	if !ok {
		return nil
	}
	inches, ok := parseDisplayInches(read("display.sizeEstimate"))
	if !ok {
		return nil
	}
	diagonalPx := math.Hypot(width, height)
	computed := diagonalPx / dpi
	if computed <= 0 || inches <= 0 {
		return nil
	}
	if math.Abs(computed-inches)/inches <= displayGeometryTolerance {
		return nil
	}
	return &scoreUndetermined{
		Axis:   axisDeclaration,
		Keys:   []string{"display.resolution", "display.densityDpi", "display.sizeEstimate"},
		Reason: scoreReasonDisplayGeometryInconsistent,
	}
}

// parseDisplayResolution 读 `1080 × 2340`（乘号可能是 × / x / *）。
func parseDisplayResolution(raw string) (float64, float64, bool) {
	normalized := strings.NewReplacer("×", "x", "*", "x", "X", "x").Replace(raw)
	parts := strings.Split(normalized, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || width <= 0 {
		return 0, 0, false
	}
	height, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// parseDisplayDpi 读 `420 dpi` / `420`。
func parseDisplayDpi(raw string) (float64, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

// parseDisplayInches 读 `6.4 英寸` / `6.4 in`。
func parseDisplayInches(raw string) (float64, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}
