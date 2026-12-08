package main

import (
	"strconv"
	"strings"
)

// Wi-Fi 频率必须落在某个合法频段里，且与声明的频段字符串一致。
//
// ## 为什么这条成立（不是凭想象）
//
// Wi-Fi 的频段是**标准**规定的，不是厂商自由发挥：
//
//	2.4 GHz：2401–2495 MHz（信道 1–14）
//	5 GHz  ：5150–5925 MHz
//	6 GHz  ：5925–7125 MHz（Wi-Fi 6E）
//
// 实测（库里 5 份报告）：2437 / 2462 MHz（2.4G）、5220 MHz（5G）——全部落在合法区间。
// 所以判据是：**频率落在哪个区间，就必须与声明的 wifiBand 一致**；落在任何区间之外
// （例如 900 MHz、13000 MHz）就是改写。
//
// ## 口径：只记缺口，不扣分
//
// 它证明「这份报告自相矛盾」或「频率不像任何合法频段」，不证明「设备是假的」。
// 另外 `network.wifiBand` 在库里是空/`unknown` 居多，所以只在**两侧都有值**时才比。
func wifiBandFinding(parameters []Parameter) *scoreUndetermined {
	frequency, okFrequency := parseMhz(parameterValue(parameters, "network.wifiFrequency"))
	if !okFrequency {
		return nil
	}
	band := wifiBandOf(frequency)
	if band == "" {
		// 不在任何合法频段：单凭这一条就够说话了。
		return &scoreUndetermined{
			Axis: axisDeclaration, Keys: []string{"network.wifiFrequency"},
			Reason: scoreReasonWifiFrequencyOutOfBand,
		}
	}
	declared := identityComparableForm(parameterValue(parameters, "network.wifiBand"))
	if declared == "" || declared == "unknown" {
		return nil
	}
	if bandMatchesDeclared(band, declared) {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"network.wifiFrequency", "network.wifiBand"},
		Reason: scoreReasonWifiBandMismatch,
	}
}

// wifiBandOf 把频率归到频段；不在任何合法区间返回空串。
func wifiBandOf(mhz float64) string {
	switch {
	case mhz >= 2401 && mhz <= 2495:
		return "2.4"
	case mhz >= 5150 && mhz <= 5925:
		return "5"
	case mhz > 5925 && mhz <= 7125:
		return "6"
	}
	return ""
}

// bandMatchesDeclared 判断声明的频段字符串与算出来的频段是否一致。
//
// 声明的写法在真实报告里有 `2.4GHz` / `5GHz` / `6GHz` / `2.4` / `5`，也可能带 `wifi` 前缀。
// 只做前缀匹配：`2.4` 认 `2.4`，`5` 认 `5`，其余一律当作「写法不认识」→ 沉默（不误报）。
func bandMatchesDeclared(band, declared string) bool {
	switch band {
	case "2.4":
		return strings.Contains(declared, "2.4")
	case "5":
		// 注意 5.9 也是 5 GHz 频段的一部分，但声明写 `5` 才认；写 `5.9` 也认。
		return strings.Contains(declared, "5") && !strings.Contains(declared, "2.4")
	case "6":
		return strings.Contains(declared, "6")
	}
	return false
}

// parseMhz 读 `2437 MHz` / `5220MHz` / `2437`。
func parseMhz(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimSuffix(trimmed, "MHz")
	trimmed = strings.TrimSuffix(trimmed, "mhz")
	trimmed = strings.TrimSpace(trimmed)
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}
