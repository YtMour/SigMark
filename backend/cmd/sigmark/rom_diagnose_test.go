package main

// Tests for `sigmark romcheck`. The four properties the task calls out are pinned here:
// both wire shapes decode, the three statuses are classified (and NOT_ARCHIVED never
// lands in the ROM impact group), the truncation rule differs between the human view and
// --json, and an empty report is diagnosed instead of crashing.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func romTestReport(fieldSetVersion int, parameters ...Parameter) Report {
	return Report{
		SchemaVersion:    4,
		RequestID:        "3f2a1b4c-5d6e-4f70-8123-9abcdef01234",
		CapturedAt:       1795000000000,
		Model:            "Pixel 6",
		AndroidAPI:       34,
		AppVersion:       "1.21.2",
		CollectorVersion: "1.0.0",
		FieldSetVersion:  fieldSetVersion,
		Network:          "wifi",
		WifiBand:         "5",
		Radio:            "lte",
		Parameters:       parameters,
	}
}

// romTestParam builds one archived row. An empty value with a non-AVAILABLE status is
// the normal shape of a refused read: the row exists, the value does not.
func romTestParam(group, key, status, value, source string) Parameter {
	field := Parameter{Group: group, Key: key, Label: key, Status: status, Source: source}
	if status == "AVAILABLE" {
		copied := value
		field.Value = &copied
	}
	return field
}

func romTestRun(t *testing.T, payload []byte, extra ...string) (string, string, int) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatalf("写入临时报告：%v", err)
	}
	args := append([]string{"--report", path}, extra...)
	var stdout, stderr bytes.Buffer
	code := runROMCheck(args, strings.NewReader(""), &stdout, &stderr)
	return stdout.String(), stderr.String(), code
}

func romTestResult(t *testing.T, payload []byte) romCheckResult {
	t.Helper()
	stdout, stderr, code := romTestRun(t, payload, "--json")
	if code != romCheckExitOK {
		t.Fatalf("romcheck --json 退出码 %d，stderr=%s", code, stderr)
	}
	var result romCheckResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("解析 --json 输出：%v", err)
	}
	return result
}

func romTestMarshal(t *testing.T, report Report) []byte {
	t.Helper()
	payload, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal 报告：%v", err)
	}
	return payload
}

func TestROMCheckParsesBothInputShapes(t *testing.T) {
	report := romTestReport(29,
		romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"),
		romTestParam("system", "selinux", "RESTRICTED", "", "/proc/self/attr/current"),
		romTestParam("cpu", "cpuCapacity", "AVAILABLE", "160/498/1024", "/sys/devices/system/cpu/cpu0/cpu_capacity"),
		romTestParam("memory", "availableRam", "AVAILABLE", "1.2 GiB", "ActivityManager.MemoryInfo"),
		romTestParam("display", "refresh", "AVAILABLE", "120.0 Hz", "Display.Mode"),
		romTestParam("environment", "hookSignals", "AVAILABLE", "frida", "/proc/self/maps"),
		romTestParam("system", "romHint", "AVAILABLE", "corot", "ro.build.version.incremental"),
		romTestParam("system", "model", "AVAILABLE", "Pixel 6", "Build.MODEL"),
		romTestParam("system", "device", "AVAILABLE", "oriole", "Build.DEVICE"),
		romTestParam("system", "board", "UNAVAILABLE", "", "Build.BOARD"),
		romTestParam("cpu", "cpufreqTable", "ERROR", "", "/sys/devices/system/cpu/cpu0/cpufreq/scaling_available_frequencies"),
		romTestParam("sensors", "count", "AVAILABLE", "12", "SensorManager"),
	)
	body := romTestMarshal(t, report)
	wrapped, err := json.Marshal(map[string]any{
		"id":         "3f2a1b4c-5d6e-4f70-8123-9abcdef01234",
		"batch":      "lan-direct",
		"receivedAt": "2026-11-27T12:00:00Z",
		"report":     report,
	})
	if err != nil {
		t.Fatalf("marshal 详情形状：%v", err)
	}

	direct, shape, err := decodeROMCheckInput(body)
	if err != nil {
		t.Fatalf("解析契约本体：%v", err)
	}
	if shape != "report" {
		t.Fatalf("契约本体形状 = %q，想要 report", shape)
	}
	detail, shape, err := decodeROMCheckInput(wrapped)
	if err != nil {
		t.Fatalf("解析详情形状：%v", err)
	}
	if shape != "detail" {
		t.Fatalf("详情形状 = %q，想要 detail", shape)
	}
	if direct.FieldSetVersion != detail.FieldSetVersion || len(direct.Parameters) != len(detail.Parameters) {
		t.Fatalf("两种形状解析结果不一致：%d/%d vs %d/%d",
			direct.FieldSetVersion, len(direct.Parameters), detail.FieldSetVersion, len(detail.Parameters))
	}

	// The same report through the CLI must produce the same verdict either way.
	fromBody := romTestResult(t, body)
	fromDetail := romTestResult(t, wrapped)
	if fromBody.Verdict.Sentence != fromDetail.Verdict.Sentence {
		t.Fatalf("两种形状的结论不一致：%q vs %q", fromBody.Verdict.Sentence, fromDetail.Verdict.Sentence)
	}
	if fromBody.Totals.Archived != 12 {
		t.Fatalf("归档通道 %d，想要 12", fromBody.Totals.Archived)
	}

	// An editor may prepend a UTF-8 BOM; that is not a broken report.
	withBOM := append([]byte("\xef\xbb\xbf"), body...)
	if _, shape, err := decodeROMCheckInput(withBOM); err != nil || shape != "report" {
		t.Fatalf("带 BOM 的契约本体解析失败：shape=%q err=%v", shape, err)
	}
}

// TestROMCheckExplainsAppSnapshotExport pins the one input shape that looks like a
// report but is not: the App's device export (sections/items). Decoding it silently
// would print "0 channels", which reads as "this ROM exposes nothing".
func TestROMCheckExplainsAppSnapshotExport(t *testing.T) {
	snapshot := []byte(`{"schemaVersion":1,"collectorVersion":"1.21.2","app":"SigMark",
		"collectedAtEpochMs":1795000000000,"sections":[{"key":"system","title":"系统",
		"items":[{"key":"model","value":"Pixel 6","source":"Build.MODEL","status":"AVAILABLE"}]}]}`)
	_, stderr, code := romTestRun(t, snapshot)
	if code != romCheckExitInput {
		t.Fatalf("App 快照导出的退出码 %d，想要 %d", code, romCheckExitInput)
	}
	for _, want := range []string{"本机快照", "上传契约", "sections"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("错误说明缺少 %q：%s", want, stderr)
		}
	}
}

func TestROMCheckClassifiesThreeStatuses(t *testing.T) {
	report := romTestReport(29,
		romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"),
		romTestParam("system", "romHint", "AVAILABLE", "corot", "ro.build.version.incremental"),
		romTestParam("system", "selinux", "RESTRICTED", "", "/proc/self/attr/current"),
		romTestParam("cpu", "cpuCapacity", "RESTRICTED", "", "/sys/devices/system/cpu/cpu0/cpu_capacity"),
		romTestParam("memory", "availableRam", "AVAILABLE", "1.2 GiB", "ActivityManager.MemoryInfo"),
		romTestParam("display", "refresh", "AVAILABLE", "120.0 Hz", "Display.Mode"),
		romTestParam("environment", "hookSignals", "AVAILABLE", "frida", "/proc/self/maps"),
	)
	// cpu.cpufreqTable is a field-set-28 ROM channel that this report does not carry.
	report.Parameters = append(report.Parameters,
		romTestParam("cpu", "cpuParts", "AVAILABLE", "0xd05,0xd44", "/proc/cpuinfo"))
	body := romTestMarshal(t, report)
	result := romTestResult(t, body)

	if result.Totals.Available != 6 || result.Totals.Restricted != 2 {
		t.Fatalf("状态计数 = 可用 %d / 拒绝 %d，想要 6 / 2",
			result.Totals.Available, result.Totals.Restricted)
	}
	restricted := filterROMStatus(result.Channels, "RESTRICTED")
	if len(restricted) != 2 {
		t.Fatalf("RESTRICTED 归类 %d 条，想要 2", len(restricted))
	}
	if result.Gates.VerdictAllowed != true || result.Gates.EnvironmentJudged != true {
		t.Fatalf("字段集 29 的闸门不对：%+v", result.Gates)
	}

	// NOT_ARCHIVED is its own list and never one of the archived channels.
	missing := map[string]bool{}
	for _, channel := range result.NotArchived {
		if channel.Status != romStatusNotArchived {
			t.Fatalf("%s 在 notArchived 里但状态是 %q", channel.Key, channel.Status)
		}
		if channel.Impact != "" {
			t.Fatalf("NOT_ARCHIVED 的 %s 带了 impact=%q，会和归档通道混为一谈", channel.Key, channel.Impact)
		}
		missing[channel.Key] = true
	}
	if !missing["cpu.cpufreqTable"] {
		t.Fatalf("cpu.cpufreqTable 没有被记为 NOT_ARCHIVED")
	}
	for _, channel := range result.Channels {
		if channel.Status == romStatusNotArchived {
			t.Fatalf("归档通道 %s 不该是 NOT_ARCHIVED", channel.Key)
		}
	}

	// The ROM impact group contains archived channels only.
	romGroup := map[string]string{}
	for _, entry := range result.Impact.ROM {
		romGroup[entry.Key] = entry.Status
	}
	for key := range missing {
		if status, ok := romGroup[key]; ok {
			t.Fatalf("NOT_ARCHIVED 的 %s 出现在「改 ROM 能影响」组里（status=%s）", key, status)
		}
	}
	if _, ok := romGroup["cpu.cpufreqTable"]; ok {
		t.Fatalf("cpu.cpufreqTable 本份报告没归档，却出现在 ROM 影响组里")
	}
	if _, ok := romGroup["cpu.cpuCapacity"]; !ok {
		t.Fatalf("cpu.cpuCapacity 归档且 ROM 相关，应该出现在 ROM 影响组里")
	}
	foundMissingROM := false
	for _, key := range result.Impact.MissingROM {
		if key == "cpu.cpufreqTable" {
			foundMissingROM = true
		}
	}
	if !foundMissingROM {
		t.Fatalf("cpu.cpufreqTable 应该被单独列为「缺的 ROM 通道」")
	}

	// Human view: the missing channel is named in the NOT_ARCHIVED section and the
	// restricted sentence is the actionable one, not a hardware claim.
	stdout, stderr, code := romTestRun(t, body)
	if code != romCheckExitOK {
		t.Fatalf("人类可读输出退出码 %d，stderr=%s", code, stderr)
	}
	for _, want := range []string{"诊断结论", "系统拒绝读取", "这份报告没这个字段", "ROM 影响面", "字段集闸门"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("人类可读输出缺少 %q", want)
		}
	}
	if !strings.Contains(stdout, "cpu: abis, coresConfigured, cpuInfo, cpufreqTable, hardware") {
		t.Fatalf("NOT_ARCHIVED 分组行没有列出缺失的 cpu 通道：\n%s", stdout)
	}
	if !strings.Contains(stdout, "这颗 ROM 暴露了 6/") {
		t.Fatalf("结论文案不是「这颗 ROM 暴露了 X/Y 个通道」：\n%s", stdout)
	}
}

func TestROMCheckTruncatesHumanButKeepsJSON(t *testing.T) {
	long := strings.Repeat("a", 120)
	report := romTestReport(29,
		romTestParam("cpu", "cpuInfo", "AVAILABLE", long, "/proc/cpuinfo"),
		romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"),
		romTestParam("system", "device", "AVAILABLE", "oriole", "Build.DEVICE"),
	)
	body := romTestMarshal(t, report)
	stdout, stderr, code := romTestRun(t, body)
	if code != romCheckExitOK {
		t.Fatalf("人类可读输出退出码 %d，stderr=%s", code, stderr)
	}
	if strings.Contains(stdout, long) {
		t.Fatalf("人类可读输出打印了完整的长值")
	}
	if !strings.Contains(stdout, strings.Repeat("a", romValueDisplayLimit)+"…") {
		t.Fatalf("人类可读输出没有把长值截断到 %d 字符并加省略号", romValueDisplayLimit)
	}

	result := romTestResult(t, body)
	var found *romChannel
	for i := range result.Channels {
		if result.Channels[i].Key == "cpu.cpuInfo" {
			found = &result.Channels[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("--json 里没有 cpu.cpuInfo")
	}
	if found.Value == nil || *found.Value != long {
		t.Fatalf("--json 没有保留完整值（value 长度 %d）", len(*found.Value))
	}
	if !found.Truncated {
		t.Fatalf("--json 没有标出 truncated")
	}
	if runes := []rune(found.DisplayValue); len(runes) != romValueDisplayLimit+1 {
		t.Fatalf("displayValue 长度 %d，想要 %d（48 + 省略号）", len(runes), romValueDisplayLimit+1)
	}
	if !strings.HasSuffix(found.DisplayValue, "…") {
		t.Fatalf("displayValue 没有省略号：%q", found.DisplayValue)
	}
}

func TestROMCheckEmptyReportDoesNotPanic(t *testing.T) {
	report := romTestReport(29)
	body := romTestMarshal(t, report)
	result := romTestResult(t, body)

	if result.Totals.Archived != 0 || result.Totals.Available != 0 {
		t.Fatalf("空报告的计数不为零：%+v", result.Totals)
	}
	expected := len(expectedROMFields(4, 29))
	if result.Totals.Expected != expected || result.Totals.NotArchived != expected {
		t.Fatalf("空报告的期望通道 = %d / 未上报 %d，想要 %d / %d",
			result.Totals.Expected, result.Totals.NotArchived, expected, expected)
	}
	if !strings.HasPrefix(result.Verdict.Sentence, "这颗 ROM 暴露了 0/") {
		t.Fatalf("空报告结论 = %q", result.Verdict.Sentence)
	}
	if len(result.Channels) != 0 || len(result.Impact.ROM) != 0 || len(result.Impact.Runtime) != 0 {
		t.Fatalf("空报告不该产生任何归档通道或影响组条目")
	}
	if result.Impact.Why != impactWhyText {
		t.Fatalf("空报告丢了「为什么这个分法重要」的解释")
	}

	stdout, stderr, code := romTestRun(t, body)
	if code != romCheckExitOK {
		t.Fatalf("空报告人类可读输出退出码 %d，stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "按 group 分段的通道表") {
		t.Fatalf("空报告人类可读输出缺少标题")
	}
}

// TestROMChannelSpecsAreRealKeys is the anti-fabrication pin: every key this tool
// explains must exist in the repository's own field tables. A key that only lives in
// this map would be a claim about a channel the collector never produces.
func TestROMChannelSpecsAreRealKeys(t *testing.T) {
	known := make(map[string]bool)
	for _, key := range coverageFieldKeys() {
		known[key] = true
	}
	for key, spec := range romChannelSpecs {
		if !known[key] {
			t.Fatalf("romChannelSpecs 里的 %s 不在字段字典里——这个 key 是编的", key)
		}
		if strings.TrimSpace(spec.role) == "" {
			t.Fatalf("%s 没有 role 文案", key)
		}
		if spec.impact != romImpactROM && spec.impact != romImpactRuntime {
			t.Fatalf("%s 的 impact=%q 不是合法取值", key, spec.impact)
		}
	}
	for _, key := range []string{"system.buildId", "system.selinux", "system.romHint",
		"cpu.cpuCapacity", "memory.cmaTotal", "cpu.cpufreqTable", "runtime.glesRenderer"} {
		if _, ok := romChannelSpecs[key]; !ok {
			t.Fatalf("%s 是判定/ROM 相关的真实通道，但没有写进 romChannelSpecs", key)
		}
	}
}

func TestROMCheckFieldSetGates(t *testing.T) {
	cases := []struct {
		fieldSet    int
		verdict     bool
		environment bool
		reason      string
	}{
		{fieldSet: 20, verdict: false, environment: false, reason: scoreUndecidedFieldSetTooOld},
		{fieldSet: minFieldSetForVerdict, verdict: true, environment: false, reason: scoreUndecidedFieldSetNoEnvironment},
		{fieldSet: minFieldSetForEnvironment, verdict: true, environment: true, reason: ""},
		{fieldSet: latestFieldSet, verdict: true, environment: true, reason: ""},
	}
	for _, testCase := range cases {
		report := romTestReport(testCase.fieldSet,
			romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"))
		result := romTestResult(t, romTestMarshal(t, report))
		if result.Gates.VerdictAllowed != testCase.verdict || result.Gates.EnvironmentJudged != testCase.environment {
			t.Fatalf("字段集 %d 的闸门 = %+v，想要 verdict=%v environment=%v",
				testCase.fieldSet, result.Gates, testCase.verdict, testCase.environment)
		}
		switch {
		case testCase.reason == "":
			if len(result.Gates.UndecidedReasons) != 0 {
				t.Fatalf("字段集 %d 不该有原因码：%v", testCase.fieldSet, result.Gates.UndecidedReasons)
			}
		default:
			if len(result.Gates.UndecidedReasons) != 1 || result.Gates.UndecidedReasons[0] != testCase.reason {
				t.Fatalf("字段集 %d 的原因码 = %v，想要 %q",
					testCase.fieldSet, result.Gates.UndecidedReasons, testCase.reason)
			}
		}
	}
}

func TestROMCheckUsageErrors(t *testing.T) {
	cases := [][]string{
		nil,                               // 两个都不给
		{"--report", "x.json", "--stdin"}, // 两个都给
		{"--report", "x.json", "extra"},   // 多余的参数
		{"--unknown-flag"},                // 不认识的参数
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := runROMCheck(args, strings.NewReader(""), &stdout, &stderr); code != romCheckExitUsage {
			t.Fatalf("参数 %v 的退出码 %d，想要 %d", args, code, romCheckExitUsage)
		}
		if !strings.Contains(stderr.String(), "用法") && !strings.Contains(stderr.String(), "flag provided") {
			t.Fatalf("参数 %v 没有打印用法：%s", args, stderr.String())
		}
	}

	// --stdin path, including the two-shape decoder, must work from a pipe.
	report := romTestReport(29,
		romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"),
		romTestParam("system", "selinux", "RESTRICTED", "", "/proc/self/attr/current"))
	payload, err := json.Marshal(map[string]any{"report": report})
	if err != nil {
		t.Fatalf("marshal：%v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := runROMCheck([]string{"--stdin", "--json"}, bytes.NewReader(payload), &stdout, &stderr); code != romCheckExitOK {
		t.Fatalf("--stdin 退出码 %d，stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"shape": "detail"`) {
		t.Fatalf("--stdin 没有识别详情形状：%s", stdout.String())
	}
}

// TestROMCheckInputWithoutFieldSet keeps the pre-field-set shape diagnosable: a schema 3
// report has no fieldSetVersion at all, and the tool must say so instead of guessing one
// or treating every modern key as missing.
func TestROMCheckInputWithoutFieldSet(t *testing.T) {
	report := Report{
		SchemaVersion: 3,
		RequestID:     "3f2a1b4c-5d6e-4f70-8123-9abcdef01234",
		CapturedAt:    1795000000000,
		Model:         "Pixel 6",
		AndroidAPI:    34,
		AppVersion:    "0.9.0",
		Network:       "wifi",
		WifiBand:      "5",
		Radio:         "lte",
		Parameters: []Parameter{
			romTestParam("system", "buildId", "AVAILABLE", "TQ3A.230805.001", "ro.build.id"),
			romTestParam("system", "model", "AVAILABLE", "Pixel 6", "Build.MODEL"),
		},
	}
	result := romTestResult(t, romTestMarshal(t, report))
	if result.Report.FieldSetCarried {
		t.Fatalf("schema 3 报告不该声称携带字段集")
	}
	if result.Gates.VerdictAllowed || result.Gates.EnvironmentJudged {
		t.Fatalf("未携带字段集时闸门应为关闭：%+v", result.Gates)
	}
	expectedModern := len(expectedROMFields(4, latestFieldSet))
	expectedLegacy := len(expectedROMFields(3, 0))
	if result.Totals.Expected != expectedLegacy {
		t.Fatalf("schema 3 期望通道 %d，想要 %d（不能按新字段集算）", result.Totals.Expected, expectedLegacy)
	}
	if expectedLegacy >= expectedModern {
		t.Fatalf("字段集闸门没有生效：schema 3 期望 %d ≥ 字段集 %d 期望 %d",
			expectedLegacy, latestFieldSet, expectedModern)
	}
	for _, channel := range result.Channels {
		if channel.Key == "cpu.cpuCapacity" {
			t.Fatalf("schema 3 报告不该有 cpu.cpuCapacity")
		}
	}
	if !strings.Contains(fmt.Sprint(result.Gates.Notes), "不携带 fieldSetVersion") {
		t.Fatalf("没有解释字段集缺失：%v", result.Gates.Notes)
	}
}
