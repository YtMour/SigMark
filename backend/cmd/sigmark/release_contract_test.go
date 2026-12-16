package main

import (
	"os"
	"strings"
	"testing"
)

// 发布级契约守卫：fieldSetVersion 与字典版本一旦被动过，App 与服务端就会错位。
//
// 这条守卫存在的理由：2026-12-08 那一批 12 条新判据**全是服务端改动**，
// 理论上不需要发新版 App。但「不需要发版」这个结论必须能被验证，而不是靠我说。
// 它检查三件事：
//  1. App 侧的 LanFieldSetVersion 与 Go 侧 latestFieldSet 相等；
//  2. 字典版本字符串没变；
//  3. 新判据没有引入任何新字段（它们的输入都在字段集 34 里）。
//
// 2026-12-16 它第一次被「合法地」动到：字段集 34→35 加 sensors.fingerprint（通道九，
// 器件指纹）。这类升级必须两侧同升 + 重发 APK，正是这条守卫要逼着走的路——
// 所以数字跟着改，守卫本身一条没松。
func TestFieldSetContractIsUntouchedByJudgementWork(t *testing.T) {
	appSource, err := os.ReadFile("../../../app/src/main/java/com/sigmark/app/lan/LanReport.kt")
	if err != nil {
		t.Skip("读不到 App 侧字段集常量，跳过")
	}
	if !strings.Contains(string(appSource), "LanFieldSetVersion = 35") {
		t.Fatalf("App 侧字段集变了（不再是 35）：判定链的新判据不需要它变，" +
			"若确实要变，必须同时升 latestFieldSet 并重发 APK")
	}
	if latestFieldSet != 35 {
		t.Fatalf("服务端 latestFieldSet = %d，想要 35", latestFieldSet)
	}
	if dictionaryVersion != "sigmark-lan-fields/26" {
		t.Fatalf("字典版本变了：%q", dictionaryVersion)
	}
}

// 12 条新判据的输入字段必须**全部**来自字段集 34 已有的键。
// 这一条防的是「判据偷偷依赖一个 App 还没采集的字段」——那种判据在真机上永远沉默，
// 而我们会在日志里看到「判据存在但从不命中」，误以为是语料问题。
func TestNewJudgementsOnlyReadExistingFields(t *testing.T) {
	// 用**字段字典**判断，而不是 fixture：fixture 只覆盖一台机器的读数，
	// 字典才是「App 会采哪些键」的契约（第一版用 fixture，误报了 20 个字段）。
	known := map[string]bool{}
	for _, field := range dictionary() {
		known[field.Key] = true
	}
	// 这 12 条判据实际读取的字段（与各实现文件里的 parameterValue / read 调用一一对应）。
	inputs := []string{
		"system.buildId", "system.device", "system.model", "system.product",
		"cpu.hardware", "runtime.glesVendor", "runtime.glesRenderer", "runtime.glesProbeResult",
		"runtime.heapAllocated", "runtime.heapMax",
		"display.refresh", "display.modes", "display.resolution", "display.densityDpi",
		"display.sizeEstimate", "display.windowSize",
		"network.wifiFrequency",
		"cpu.abi64", "cpu.abis", "cpu.arch",
		"media.avcDecoder",
	}
	missing := []string{}
	for _, key := range inputs {
		if !known[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("这些字段不在字段集 34 的采集范围里（判据会在真机上永远沉默）：%v", missing)
	}
}
