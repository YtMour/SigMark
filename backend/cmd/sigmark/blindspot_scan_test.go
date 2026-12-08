package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// honestBlindspotDoc 是「已知诚实」的输入：原版 Pixel 6 的归档读数（零扣分）+ 一个真实的字段集版本。
//
// 字段集必须给（-1 之外的 0 也不行）：fs=0 会被结论闸门拦住，分值与档位都不出版，
// 而盲区扫描要问的是「改一处会不会动判定」——得让判定完整跑起来。
func honestBlindspotDoc() Report {
	return Report{
		SchemaVersion:   4,
		FieldSetVersion: 34,
		RequestID:       "00000000-0000-4000-8000-0000000000aa",
		Parameters:      scoreFixture(honestPixel6Evidence(), nil),
	}
}

// 硬要求：诚实样本上把 system.device 换成另一个代号，必须被判出来，不能进 Silent。
func TestBlindspotDetectsDeviceSwapOnHonestReport(t *testing.T) {
	doc := honestBlindspotDoc()

	trial, ok := blindspotTrialValue("system.device", "oriole")
	if !ok {
		t.Fatal("system.device=oriole 给不出试算值：同族代号表漏了 Pixel 6")
	}
	if trial != "raven" {
		t.Fatalf("system.device 的试算值 = %q，想要同族的 raven（Pixel 6 Pro）", trial)
	}
	// 试算值必须还是**合法代号**：换成垃圾串会被格式判据拦住，那时「被发现」证明的是
	// 格式校验在工作，而不是语义判据在看这个字段——测不出盲区。
	if !productDeviceCode.MatchString(trial) {
		t.Fatalf("试算值 %q 不像代号，这条探针测的不是语义判据", trial)
	}

	result := counterfactualOf(doc, []counterfactualOverride{{Key: "system.device", Value: trial}})
	if !blindspotDetected(result) {
		t.Fatalf("改了代号却没有任何扣分/缺口变化：+%v -%v +%v -%v",
			result.AddedCodes, result.RemovedCodes, result.AddedGaps, result.RemovedGaps)
	}

	scan := blindspotScanOf(doc)
	for _, row := range scan.Silent {
		if row.Key == "system.device" {
			t.Fatalf("system.device 被列进了 Silent（试算值 %q）：型号↔代号的矛盾没被判出", row.Trial)
		}
	}
	if scan.Detected == 0 {
		t.Fatal("整份诚实样本一个字段都没被发现，扫描多半没跑起来")
	}
}

// Silent 按 Key 升序，计数自洽：Probes = Detected + len(Silent)。
func TestBlindspotSilentIsSortedAndCountsAgree(t *testing.T) {
	doc := honestBlindspotDoc()
	scan := blindspotScanOf(doc)

	if scan.Schema != "sigmark-blindspot/1" {
		t.Fatalf("schema = %q", scan.Schema)
	}
	if scan.ReportID != doc.RequestID {
		t.Fatalf("reportId = %q，想要 %q", scan.ReportID, doc.RequestID)
	}
	if scan.Probes == 0 {
		t.Fatal("Probes = 0：一个字段都没探到")
	}
	if scan.Detected+len(scan.Silent) != scan.Probes {
		t.Fatalf("计数不自洽：Probes=%d Detected=%d Silent=%d",
			scan.Probes, scan.Detected, len(scan.Silent))
	}
	if scan.Silent == nil {
		t.Fatal("Silent 是 nil：契约要求是数组（JSON 里是 [] 而不是 null）")
	}

	for i, row := range scan.Silent {
		if row.Detected {
			t.Fatalf("%s 进了 Silent 却标着 Detected=true", row.Key)
		}
		if row.Trial == "" {
			t.Fatalf("%s 的 Trial 是空串：没换值就不该算探过", row.Key)
		}
		if row.AddedCodes == nil {
			t.Fatalf("%s 的 AddedCodes 是 nil：契约要求是数组", row.Key)
		}
		if i > 0 && scan.Silent[i-1].Key >= row.Key {
			t.Fatalf("Silent 没按 Key 升序：%q 之后是 %q", scan.Silent[i-1].Key, row.Key)
		}
	}

	// Note 必须说清三个数，并且把「沉默」的边界讲出来——否则读者会把清单读成「可以随便改」。
	for _, want := range []string{
		strconv.Itoa(scan.Probes) + " 个字段",
		strconv.Itoa(scan.Detected) + " 个被发现",
		strconv.Itoa(len(scan.Silent)) + " 个沉默",
		"沉默 ≠ 无害",
		"没有判据在看这个字段",
	} {
		if !strings.Contains(scan.Note, want) {
			t.Fatalf("Note 缺少 %q：%s", want, scan.Note)
		}
	}

	t.Logf("诚实样本：探了 %d 个，被发现 %d 个，沉默 %d 个", scan.Probes, scan.Detected, len(scan.Silent))
	for i, row := range scan.Silent {
		if i >= 5 {
			break
		}
		t.Logf("Silent[%d] %s = %q", i, row.Key, row.Trial)
	}
}

// 试算值的选取规则：身份类换同族兄弟、量级类换另一个量级、其它换 unknown、给不出就跳过。
func TestBlindspotTrialValues(t *testing.T) {
	cases := []struct {
		key   string
		value string
		want  string
		ok    bool
	}{
		// 身份类：同一条产品线的相邻型号。
		{"system.device", "oriole", "raven", true},
		{"system.propertyDevice", "oriole", "raven", true},
		{"system.model", "Pixel 6", "Pixel 6 Pro", true},
		{"system.model", "Pixel 6 Pro", "Pixel 6", true},
		{"system.sku", "GB7N6", "GLUOG", true},
		{"system.hardwareSku", "gb7n6", "GLUOG", true},
		// 量级类：同档位、但不是原值。
		{"memory.totalRam", "7.44 GiB", "5.80 GiB", true},
		{"memory.physicalRam", "7.44 GiB", "5.80 GiB", true},
		{"memory.cmaTotal", "652 MiB", "509 MiB", true},
		{"cpu.cpuCapacity", "160/498/1024", "125/388/799", true},
		{"cpu.cpuParts", "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
			"0x41:0xd46×4 / 0x41:0xd47×2 / 0x41:0xd48×2", true},
		// 其它：格式合法、语义上等于「不知道」。
		{"system.api", "34", "unknown", true},
		{"environment.selinuxDomain", "untrusted_app", "unknown", true},
		// 给不出的跳过，不硬造。
		{"system.device", "unknown-device", "", false},
		{"system.device", "some-unregistered-codename", "", false},
		{"system.model", "M2102J20SG", "", false},
		{"memory.swap", "unknown", "", false},
		{"cpu.cpuParts", "0x41:0x123×8", "", false},
		{"system.device", "", "", false},
	}
	for _, tc := range cases {
		got, ok := blindspotTrialValue(tc.key, tc.value)
		if ok != tc.ok {
			t.Fatalf("%s=%q：ok = %v，想要 %v（got %q）", tc.key, tc.value, ok, tc.ok, got)
		}
		if ok && got != tc.want {
			t.Fatalf("%s=%q：试算值 = %q，想要 %q", tc.key, tc.value, got, tc.want)
		}
		if ok && got == tc.value {
			t.Fatalf("%s=%q：试算值和原值一样，等于没探", tc.key, tc.value)
		}
	}
}

// 扫出来的身份类试算值必须仍然是合法读数：这才是「改了但看起来合理」的意思。
func TestBlindspotIdentityTrialsStayParseable(t *testing.T) {
	doc := honestBlindspotDoc()
	patterns := map[string]func(string) bool{
		"system.device":         productDeviceCode.MatchString,
		"system.propertyDevice": productDeviceCode.MatchString,
		"system.product":        productDeviceCode.MatchString,
		"system.board":          productDeviceCode.MatchString,
		"cpu.hardware":          productDeviceCode.MatchString,
		"system.model":          productModelCode.MatchString,
		"system.propertyModel":  productModelCode.MatchString,
		"system.sku":            skuCode.MatchString,
		"system.hardwareSku":    skuCode.MatchString,
	}
	checked := 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		match, ok := patterns[key]
		if !ok || parameter.Value == nil {
			continue
		}
		trial, ok := blindspotTrialValue(key, strings.TrimSpace(*parameter.Value))
		if !ok {
			continue // 给不出同族兄弟值就跳过，这是设计的一部分。
		}
		if !match(trial) {
			t.Fatalf("%s 的试算值 %q 过不了本字段的格式校验：这探的是格式判据，不是语义判据", key, trial)
		}
		if strings.EqualFold(trial, "unknown") {
			t.Fatalf("%s 的身份类试算值退化成了 unknown：身份字段换垃圾串证明不了盲区", key)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("一个身份类字段都没探到：试算值选取退化了")
	}
}

// 纯函数：不改原报告、两次结果逐字节相同（Silent 的排序必须确定）。
func TestBlindspotScanIsPureAndDeterministic(t *testing.T) {
	doc := honestBlindspotDoc()
	before := map[string]string{}
	for _, parameter := range doc.Parameters {
		before[parameter.Group+"."+parameter.Key] = *parameter.Value
	}

	first := blindspotScanOf(doc)
	second := blindspotScanOf(doc)

	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		if *parameter.Value != before[key] {
			t.Fatalf("%s 被扫描改掉了：%q → %q", key, before[key], *parameter.Value)
		}
	}

	left, err := json.Marshal(first)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	right, err := json.Marshal(second)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(left) != string(right) {
		t.Fatalf("两次扫描结果不同（排序不确定？）\n%s\n%s", left, right)
	}
}

// 空报告不该 panic，也不该编出一个 Probes>0 的清单。
func TestBlindspotEmptyReport(t *testing.T) {
	scan := blindspotScanOf(Report{})
	if scan.Probes != 0 || scan.Detected != 0 || len(scan.Silent) != 0 {
		t.Fatalf("空报告不该有探针结果：%+v", scan)
	}
	if scan.Silent == nil {
		t.Fatal("Silent 是 nil")
	}
	if !strings.Contains(scan.Note, "0 个字段") {
		t.Fatalf("Note 没说明什么都没探：%s", scan.Note)
	}
}
