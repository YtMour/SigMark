package main

import (
	"strconv"
	"strings"
)

// Wi-Fi 频率必须落在某个合法频段里。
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
// 落在任何区间之外（例如 900 MHz、13000 MHz）就是改写。
//
// ## 第 18 轮删掉的那一半
//
// 第一版还想比「频率算出的频段 ↔ 声明的 `network.wifiBand`」。核对字段字典时发现
// **`network.wifiBand` 根本不在字段集 34 的采集范围里**（语料 75 份也没有一份有它）。
// 依赖一个不存在的字段，写出来的就是**永不触发的判据**——那比没有判据更糟：
// 台账上它「已修」，实际一次都不会出声。`TestNewJudgementsOnlyReadExistingFields` 抓住了它。
//
// 口径：只记缺口，不扣分。它证明「这个读数不像任何合法频段」，不证明「设备是假的」。
func wifiBandFinding(parameters []Parameter) *scoreUndetermined {
	frequency, okFrequency := parseMhz(parameterValue(parameters, "network.wifiFrequency"))
	if !okFrequency {
		return nil
	}
	if wifiBandOf(frequency) != "" {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"network.wifiFrequency"},
		Reason: scoreReasonWifiFrequencyOutOfBand,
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
