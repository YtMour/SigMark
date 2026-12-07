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
	// 判定链的全部源文件。新增判定文件时往这里加。
	judgmentFiles := []string{
		"score.go",
		"device_profile.go",
		"hardware_facts.go",
		"selinux_vendor.go",
		"file_integrity.go",
		"kernel_provenance.go",
		"authenticity.go",
		"virtual_evidence.go",
		"channel_coverage.go",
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
		body := string(data)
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
