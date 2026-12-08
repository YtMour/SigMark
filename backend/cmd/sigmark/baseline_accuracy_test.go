package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 诚实基准：误报率的**分母**。
//
// 这组测试守的不是「计算对不对」，而是三件更容易出错的事：
//
//  1. 缺席不能算通过（没有报告的基准设备必须记 missing，不是记 band A）；
//  2. n=0 不能写成「零误报」（那是「没测」，不是「没问题」）；
//  3. 判定链不许读 ground truth（读了就是用答案改答案）。

func baselineDeviceFixture(asset, model, soc, romKind, expected string) baselineDevice {
	return baselineDevice{
		AssetID: asset, DeviceModel: model, Soc: soc,
		RomKind: romKind, ExpectedBand: expected,
	}
}

// 没有可用报告的设备必须记 missing，且**不计入通过**。
//
// 这是这张表最容易犯的错：把「还没采到」并进「通过」，
// 于是误报率的分母看起来漂亮，而实际上什么都没测。
func TestBaselineMissingIsNotPassing(t *testing.T) {
	devices := []baselineDevice{
		baselineDeviceFixture("a1", "Pixel 6", "gs101", "stock", "A"),
		baselineDeviceFixture("a2", "MI 8", "sdm845", "stock", "A"),
	}
	latest := map[string]baselineVerdict{
		"a1": {ReportID: "r1", Band: "A"},
	}
	report := baselineAccuracy(devices, latest)

	if report.N != 2 {
		t.Fatalf("N 应当是声明数 2，实际 %d", report.N)
	}
	if report.Missing != 1 {
		t.Fatalf("应记 1 台 missing，实际 %d", report.Missing)
	}
	if report.Bands["A"] != 1 {
		t.Fatalf("Bands[A] 应只统计有报告的那台（1），实际 %d", report.Bands["A"])
	}
	// missing 的那台必须标出来，而不是悄悄算成通过。
	var missingCount, passedCount int
	for _, item := range report.Items {
		if item.Missing {
			missingCount++
			if item.Band != "" {
				t.Fatalf("missing 的设备不该有 band，%s 有 %q", item.AssetID, item.Band)
			}
		} else {
			passedCount++
		}
	}
	if missingCount != 1 || passedCount != 1 {
		t.Fatalf("missing=%d passed=%d，应各为 1", missingCount, passedCount)
	}
}

// 诚实设备被判成 C/D 必须记误报。
func TestBaselineFalsePositiveIsCounted(t *testing.T) {
	devices := []baselineDevice{
		baselineDeviceFixture("a1", "Pixel 6", "gs101", "stock", "A"),
		baselineDeviceFixture("a2", "MI 8", "sdm845", "stock", "A"),
	}
	latest := map[string]baselineVerdict{
		"a1": {ReportID: "r1", Band: "A"},
		"a2": {ReportID: "r2", Band: "D"},
	}
	report := baselineAccuracy(devices, latest)
	if report.FalsePositives != 1 {
		t.Fatalf("应记 1 起误报，实际 %d", report.FalsePositives)
	}
	// C 也算误报：诚实设备没有任何理由被判「高度可疑」。
	report = baselineAccuracy(devices, map[string]baselineVerdict{
		"a1": {ReportID: "r1", Band: "C"},
		"a2": {ReportID: "r2", Band: "B"},
	})
	if report.FalsePositives != 1 {
		t.Fatalf("band C 也应当算误报，实际 %d", report.FalsePositives)
	}
}

// n=0 的 note 必须说「没测」，不许说成「零误报」。
func TestBaselineEmptySaysUntestedNotZero(t *testing.T) {
	report := baselineAccuracy(nil, nil)
	if report.N != 0 {
		t.Fatalf("N 应为 0，实际 %d", report.N)
	}
	note := report.Note
	if !strings.Contains(note, "没测") {
		t.Fatalf("n=0 的说明必须写「没测」：%q", note)
	}
	if strings.Contains(note, "零误报") && !strings.Contains(note, "不是「零误报」") {
		t.Fatalf("n=0 不许说成零误报：%q", note)
	}
}

// 样本少于 3 台时必须声明「不构成误报率」。
func TestBaselineSmallSampleDeclaresLimit(t *testing.T) {
	devices := []baselineDevice{
		baselineDeviceFixture("a1", "Pixel 6", "gs101", "stock", "A"),
		baselineDeviceFixture("a2", "MI 8", "sdm845", "stock", "A"),
	}
	latest := map[string]baselineVerdict{
		"a1": {ReportID: "r1", Band: "A"},
		"a2": {ReportID: "r2", Band: "A"},
	}
	report := baselineAccuracy(devices, latest)
	if !strings.Contains(report.Note, "不构成误报率") {
		t.Fatalf("2 台样本必须声明不构成误报率：%q", report.Note)
	}
	if report.FalsePositives != 0 {
		t.Fatalf("这两台都判 A，误报应为 0，实际 %d", report.FalsePositives)
	}
}

// 样本足够时，note 必须仍然说清「已测样本内」而不是「总体误报率」。
func TestBaselineLargeSampleStillQualifies(t *testing.T) {
	devices := []baselineDevice{
		baselineDeviceFixture("a1", "Pixel 6", "gs101", "stock", "A"),
		baselineDeviceFixture("a2", "MI 8", "sdm845", "stock", "A"),
		baselineDeviceFixture("a3", "OnePlus 9", "sm8350", "stock", "A"),
	}
	latest := map[string]baselineVerdict{
		"a1": {ReportID: "r1", Band: "A"},
		"a2": {ReportID: "r2", Band: "B"},
		"a3": {ReportID: "r3", Band: "A"},
	}
	report := baselineAccuracy(devices, latest)
	if !strings.Contains(report.Note, "已测样本内") {
		t.Fatalf("样本够时也必须限定「已测样本内」：%q", report.Note)
	}
	if report.N != 3 || report.FalsePositives != 0 {
		t.Fatalf("N=%d 误报=%d，应为 3/0", report.N, report.FalsePositives)
	}
}

// 判定链不许读 ground truth。
//
// ## 为什么这条必须有
//
// 诚实与否是**采集者的声明**，不是报告的属性。它存在 `baseline_devices`，
// 判定路径只读 `reports`——两边没有 join，所以判定代码里根本不该出现这个标识。
//
// 一旦有人为了「让准确率好看」而在判定里读它，那张准确率表立刻变成
// 用答案改答案的产物，而且**表面上更准了**，这比明显报错危险得多。
func TestJudgmentPathNeverReadsGroundTruth(t *testing.T) {
	// 判定链的源文件：**枚举整个包**，不再手写清单。
	//
	// 2026-12-09 拆分 score.go 之后，原来这份手写清单漏掉了新拆出的
	// axis_declaration.go / axis_behavior.go / axis_usage.go / score_evidence_tier.go /
	// score_helpers.go / score_reasons.go——守卫没变红，只是**保护面少了一半**。
	// 手写清单的失效方式永远是「悄悄漏掉」而不是「报错」，所以改成枚举。
	scannedPaths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("枚举包内源文件失败：%v", err)
	}
	judgmentFiles := []string{}
	// 这些文件**有权**读基准表：它们本身就是准确率工具、标注接口或路由注册，
	// 不是判定链的一部分。加进来必须写清为什么——豁免清单一旦变成「谁红就加谁」，
	// 这条守卫就死了。
	//
	// 注意方向：这里是**豁免清单**（默认扫描、点名放过），而不是原来的**包含清单**
	// （点名扫描、其余放过）。两者失效方式相反：包含清单漏掉新文件时**静默放行**，
	// 豁免清单漏写新文件时**当场变红**。守卫必须选后者。
	exempt := map[string]string{
		"accuracy.go":          "准确率端点：它本来就该读 report_truth 去算 byCode 误报账",
		"baseline_accuracy.go": "基准准确率的工具与守卫自身",
		"counterfactual.go":    "反事实探针：拿人工标注做对照实验，属于工具而非判定",
		"main.go":              "路由注册：只出现表名字符串，不读内容",
		"report_truth_api.go":  "标注接口：读写 report_truth 就是它的职责",
		"report_trash_api.go":  "回收站接口：要判断「报告是否已标注」才能拒绝删除",
	}
	for _, candidate := range scannedPaths {
		if strings.HasSuffix(candidate, "_test.go") {
			continue
		}
		if _, ok := exempt[candidate]; ok {
			continue
		}
		judgmentFiles = append(judgmentFiles, candidate)
	}
	if len(judgmentFiles) == 0 {
		t.Fatalf("一个判定源文件都没扫到——守卫失去保护面")
	}

	// 这些标识一旦出现在判定链就是违规。
	forbidden := []string{
		"baseline_devices",
		"baselineDevice",
		// 盲测集真值（accuracy.go）：判定了真值就等于用答案改答案，
		// 而且表面上更准 —— 比明显报错危险得多。
		"report_truth",
		"reportTruth",
		"ground_truth",
		"groundTruth",
		"expected_band",
		"expectedBand",
	}

	checked := 0
	for _, name := range judgmentFiles {
		path := filepath.Join(".", name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读 %s：%v（文件名改了就把新名字加进 judgmentFiles）", name, err)
		}
		checked++
		// **只在代码里查，不在注释里查。**
		// 2026-12-09 放宽扫描面后撞到一次误报：score_overlay_paths.go 的一段注释
		// 用 `baseline_devices 的 expected_band` 解释「为什么这条通道不会制造误报」，
		// 那是论述而非读取。守卫要抓的是**读**，不是**谈**——不区分就会逼着人删注释，
		// 而删掉解释恰好让下一个人更难判断这段代码该不该动。
		body := stripGoComments(string(data))
		for _, needle := range forbidden {
			if strings.Contains(body, needle) {
				t.Errorf("%s 里出现 %q：判定链读到了基准表。诚实与否是采集者的声明，"+
					"不是报告的属性；判定读了它就是拿答案改答案", name, needle)
			}
		}
	}
	if checked < 9 {
		t.Fatalf("只检查了 %d 个文件，明显少于预期", checked)
	}
}

// 基准表只允许 A/B 两个期望档位。
//
// 允许写 C/D 等于承认「我们会把诚实机器判成可疑，而且我们记下了这件事」，
// 那么这张表衡量的就不再是准确率，而是我们对误报的容忍度。
func TestBaselineSchemaOnlyAllowsHonestBands(t *testing.T) {
	data, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatalf("读 schema.sql：%v", err)
	}
	body := string(data)
	if !strings.Contains(body, "baseline_devices") {
		t.Fatal("schema.sql 里没有 baseline_devices 表")
	}
	// 抓期望档位的约束表达式。
	const want = "expected_band IN ('A', 'B')"
	if !strings.Contains(body, want) {
		t.Fatalf("expected_band 的约束必须是 %q（只允许诚实档位）", want)
	}
}

// stripGoComments 去掉行注释与块注释，只留代码。
//
// 为什么需要：这条守卫最初只扫 9 个手写的文件名，注释极少撞词；放宽到整包后，
// 一段解释「为什么不会误报」的注释立刻撞上 forbidden 词。守卫要抓的是读取动作，
// 不是关于它的讨论——否则它逼人删注释，等于把护栏当路障。
func stripGoComments(source string) string {
	var out strings.Builder
	inBlock := false
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if inBlock {
			if idx := strings.Index(trimmed, "*/"); idx >= 0 {
				inBlock = false
				out.WriteString(trimmed[idx+2:])
			}
			out.WriteString("\n")
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if idx := strings.Index(trimmed, "*/"); idx >= 0 {
				out.WriteString(trimmed[idx+2:])
			} else {
				inBlock = true
			}
			out.WriteString("\n")
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			out.WriteString("\n")
			continue
		}
		out.WriteString(line)
		out.WriteString("\n")
	}
	return out.String()
}
