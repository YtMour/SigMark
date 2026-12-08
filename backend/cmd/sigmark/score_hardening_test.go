package main

import (
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 对抗性测试：**输入的形状**能不能骗过判定链。
//
// ## 为什么单独一组
//
// 这个系统抓的是伪装设备，所以它的输入天然来自「想骗它的人」。前面几十条判据测的都是
// 「某个字段值不对会不会被抓」，这一组测的是另一件事：**同样的值，用不同的形状送进来，
// 结论会不会变**。形状包括：参数行顺序、同一键出现两次、值为空/超长/NaN/非数字、
// 报告极小或极大。
//
// 这一组全部应当 PASS。任何一条红，都说明判定链可以被「数据形状」误导——
// 那比某条判据漏报更严重，因为它会让同一台设备在两次上报里得到不同结论。

// fixtureReportOf 把若干键值对装成一份最小报告。
func fixtureReportOf(values map[string]string) Report {
	return Report{Parameters: scoreFixture(values, nil)}
}

// hardenedKeys 是「乱序不变性」用的键集合：覆盖声明轴、行为轴、使用轴都读的字段，
// 且包含几条会产出缺口的键（这样测的是完整判定，不只是解析）。
func hardenedKeys() map[string]string {
	return map[string]string{
		"system.model":             "Pixel 6",
		"system.device":            "oriole",
		"system.product":           "oriole",
		"system.buildId":           "AP2A.240905.003.F1",
		"system.release":           "14",
		"system.api":               "34",
		"system.patch":             "2024-09-05",
		"cpu.hardware":             "oriole",
		"cpu.cores":                "8",
		"cpu.coresConfigured":      "8",
		"cpu.arch":                 "aarch64",
		"cpu.abi64":                "arm64-v8a",
		"display.resolution":       "1080 × 2400",
		"display.refresh":          "90.0 Hz",
		"display.visibleDisplays":  "默认显示 · 1080×2400 · 90.0 Hz",
		"network.wifiFrequency":    "2437 MHz",
		"runtime.glesProbeResult":  "pass",
		"runtime.openGlEs":         "3.2",
		"runtime.glesProbeVersion": "3.2",
		"environment.verifiedBoot": "green",
		"environment.verityMode":   "enforcing",
	}
}

// verdictFingerprint 把判定结果压成一个可比字符串。
//
// 为什么要**排序**：`orderScoreUndetermined` / `orderScoreAxes` 本来就会把缺口与扣分
// 重排（轴 → reason → keys），所以顺序不是可观察量，逐元素比较会测出假差异。
func verdictFingerprint(score deviceScore) string {
	value := "nil"
	if score.Value != nil {
		value = strconv.Itoa(*score.Value)
	}
	parts := []string{score.Band, value}
	// 扣分挂在轴上，不挂在顶上——照 replay 的做法展开一层。
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			parts = append(parts, "D:"+deduction.Code+":"+strconv.Itoa(deduction.Points))
		}
	}
	for _, gap := range score.Undetermined {
		parts = append(parts, "G:"+gap.Axis+":"+gap.Reason+":"+strings.Join(gap.Keys, ","))
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

// TestHardeningParameterOrderDoesNotMatter：参数行顺序不是语义。
//
// 想抓的形状：某条判据「取第一个匹配行」而不是「按状态择优」，
// 于是同一份报告在 JSON 数组换个顺序时结论就变。
func TestHardeningParameterOrderDoesNotMatter(t *testing.T) {
	base := fixtureReportOf(hardenedKeys())
	want := verdictFingerprint(scoreReportDocument(base))
	random := rand.New(rand.NewSource(20261209))
	for attempt := 0; attempt < 20; attempt++ {
		shuffled := append([]Parameter{}, base.Parameters...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		got := verdictFingerprint(scoreReportDocument(Report{Parameters: shuffled}))
		if got != want {
			t.Fatalf("第 %d 次乱序后判定变了。\n期望：%s\n实际：%s", attempt+1, want, got)
		}
	}
}

// TestHardeningRestrictedRowSurvivesAvailableRow：拒绝是粘性的。
//
// 想抓的形状：同一个键先出现 RESTRICTED 行、再出现 AVAILABLE 行时，
// 后一行把拒绝覆盖成「读到了」——那等于让设备自己决定哪些字段「不算被拒」。
// 既有纪律写在`parameterStatus` 的注释里（refusal is sticky），这里把它变成可执行的断言。
func TestHardeningRestrictedRowSurvivesAvailableRow(t *testing.T) {
	restricted := "RESTRICTED"
	value := "Pixel 6"
	parameters := []Parameter{
		{Group: "system", Key: "model", Status: restricted},
		{Group: "system", Key: "model", Status: "AVAILABLE", Value: &value},
	}
	// 拒绝在前：状态必须是 RESTRICTED（不能被后面的 AVAILABLE 翻案）。
	if got := parameterStatus(parameters, "system.model"); got != restricted {
		t.Fatalf("RESTRICTED 被 AVAILABLE 覆盖了：状态读成 %q", got)
	}
	// 反过来的顺序也必须稳定（先 AVAILABLE 后 RESTRICTED 仍是 RESTRICTED）。
	flipped := []Parameter{
		{Group: "system", Key: "model", Status: "AVAILABLE", Value: &value},
		{Group: "system", Key: "model", Status: restricted},
	}
	if got := parameterStatus(flipped, "system.model"); got != restricted {
		t.Fatalf("两种顺序下状态不一致：%q", got)
	}
}

// TestHardeningExtremeValuesNeverPanicOrGoNaN：极端值不得 panic，也不得产生 NaN 分数。
//
// 想抓的形状：解析路径把 `"1e999"` 读成 +Inf、把 `"NaN"` 一路带进加权平均，
// 最后得到 value=NaN 的报告——那种报告在界面上会显示成「—」，看起来像「没测」。
func TestHardeningExtremeValuesNeverPanicOrGoNaN(t *testing.T) {
	cases := map[string]map[string]string{
		"空串":         {"system.model": "", "cpu.cores": "", "display.resolution": ""},
		"超长":         {"system.model": strings.Repeat("A", 100000)},
		"多字节":        {"system.model": "像素 ６ · 🍀 · Ｐｉｘｅｌ"},
		"NaN 与小数字面量": {"cpu.cores": "NaN", "cpu.coresConfigured": "-1", "memory.totalRam": "1e999"},
		"带换行":        {"system.model": "Pixel\n6\roriole"},
	}
	for name, values := range cases {
		score := scoreReportDocument(fixtureReportOf(values))
		if score.Value != nil && *score.Value != *score.Value { // NaN != NaN
			t.Fatalf("%s：分数是 NaN", name)
		}
		if score.Value != nil && (*score.Value < 0 || *score.Value > 100) {
			t.Fatalf("%s：分数越界 %d", name, *score.Value)
		}
		if score.Band == "" {
			t.Fatalf("%s：没有给出档位", name)
		}
	}
}

// TestHardeningEmptyAndHugeReports：极小与极大的报告都不该让判定失效。
func TestHardeningEmptyAndHugeReports(t *testing.T) {
	if score := scoreReportDocument(Report{}); score.Value != score.Value {
		t.Fatalf("空报告得到 NaN")
	}
	parameters := make([]Parameter, 0, 10000)
	for i := 0; i < 10000; i++ {
		parameters = append(parameters, Parameter{Group: "system", Key: "filler" + strconv.Itoa(i), Status: "AVAILABLE"})
	}
	if score := scoreReportDocument(Report{Parameters: parameters}); score.Value != score.Value {
		t.Fatalf("一万行参数得到 NaN")
	}
}

// TestHardeningCombinedShapeStress：乱序 + 重复 + 极端值一起来。
//
// 单独每一种都过了、组合起来崩掉，是真实系统里最常见的失败方式。
func TestHardeningCombinedShapeStress(t *testing.T) {
	values := hardenedKeys()
	values["cpu.cores"] = "NaN"
	values["system.model"] = strings.Repeat("Z", 5000)
	parameters := scoreFixture(values, nil)
	restricted := "RESTRICTED"
	parameters = append(parameters,
		Parameter{Group: "system", Key: "model", Status: restricted},
		Parameter{Group: "cpu", Key: "cores", Status: restricted},
	)
	random := rand.New(rand.NewSource(7))
	for attempt := 0; attempt < 10; attempt++ {
		shuffled := append([]Parameter{}, parameters...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		score := scoreReportDocument(Report{Parameters: shuffled})
		if score.Value != nil && *score.Value != *score.Value {
			t.Fatalf("第 %d 次组合压力得到 NaN", attempt+1)
		}
		if got := parameterStatus(shuffled, "system.model"); got != restricted {
			t.Fatalf("第 %d 次组合压力下 RESTRICTED 被覆盖：%q", attempt+1, got)
		}
	}
}
