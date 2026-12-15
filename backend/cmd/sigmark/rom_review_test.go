package main

// ROM 复核接口的测试。重点不在「JSON 里有几个字段」，而在三件会真正误导人的事：
//   1. 只改了 ROM 该改的通道，却被判成可疑（会让 ROM 团队忽略这个接口）；
//   2. 改了硬件常量，却被判成正常（会让伪装通过）；
//   3. 基线不足时给出确定结论（会让「没数据」被读成「没问题」）。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// reviewReport 造一份最小报告：只填比对清单里用得到的通道。
func reviewReport(model string, fieldSet int, capturedAt int64, kv map[string]string) Report {
	report := Report{Model: model, FieldSetVersion: fieldSet, CapturedAt: capturedAt}
	for key, value := range kv {
		group, short, ok := strings.Cut(key, ".")
		if !ok {
			group, short = "system", key
		}
		text := value
		report.Parameters = append(report.Parameters, Parameter{
			Group: group, Key: short, Status: "AVAILABLE", Value: &text,
		})
	}
	return report
}

// pixelGS101 是一组「真实 Google Tensor 机器」的固件常量。
func pixelConstants() map[string]string {
	return map[string]string{
		"cpu.cpuParts":             "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":          "160/498/1024",
		"memory.cmaTotal":          "652 MiB",
		"runtime.glesRenderer":     "Mali-G78",
		"system.socModel":          "gs101",
		"system.buildId":           "UP1A.231005.007",
		"system.release":           "14",
		"system.patch":             "2024-01-05",
		"system.selinux":           "enforcing",
		"system.selinuxPolicy":     "33.2",
		"environment.verifiedBoot": "green",
	}
}

func withOverrides(base map[string]string, overrides map[string]string) map[string]string {
	out := make(map[string]string, len(base))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overrides {
		out[key] = value
	}
	return out
}

func factsOf(model string, fieldSet int, capturedAt int64, kv map[string]string) reviewFacts {
	return reviewFactsOf(reviewReport(model, fieldSet, capturedAt, kv))
}

func checkByChannel(review romReview, channel string) (reviewCheck, bool) {
	for _, check := range review.Checks {
		if check.Channel == channel {
			return check, true
		}
	}
	return reviewCheck{}, false
}

// 只改了 ROM 该改的通道 → plausible。这条是所有告警的对照组：
// 如果它失败，说明接口会把正常迭代判成可疑。
func TestReviewPlausibleWhenOnlyROMChannelsDiffer(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, withOverrides(pixelConstants(), map[string]string{"system.buildId": "A"})),
		factsOf("Pixel 6", 29, 1_700_000_100_000, withOverrides(pixelConstants(), map[string]string{"system.buildId": "B"})),
	}
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"system.buildId": "custom-rom-20261130",
		"system.release": "14",
		"system.patch":   "2024-06-05",
		"system.selinux": "permissive",
	}))

	review := buildROMReview(target, library, "auto")
	if review.Verdict != reviewVerdictPlausible {
		t.Fatalf("只改 ROM 通道却判成 %s：%s", review.Verdict, review.VerdictText)
	}
	if review.Baseline.Segment != "same-model" || review.Baseline.Reports != 2 {
		t.Fatalf("基线段选错：%s/%d", review.Baseline.Segment, review.Baseline.Reports)
	}
	for _, channel := range []string{"system.buildId", "system.patch", "system.selinux"} {
		check, ok := checkByChannel(review, channel)
		if !ok {
			t.Fatalf("缺少 %s", channel)
		}
		if check.Status != reviewDiffers || check.Severity != reviewSeverityLow {
			t.Fatalf("%s 应该是「变了但不告警」：%s/%s", channel, check.Status, check.Severity)
		}
	}
	if check, _ := checkByChannel(review, "cpu.cpuCapacity"); check.Status != reviewSame {
		t.Fatalf("算力没变却报成 %s", check.Status)
	}
}

// 硬件常量变了 → suspicious。这是这个接口存在的主要理由。
func TestReviewFlagsConstantChannelChange(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"cpu.cpuCapacity": "300/700/1500",
	}))

	review := buildROMReview(target, library, "auto")
	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("算力变了却判成 %s", review.Verdict)
	}
	if !strings.Contains(review.VerdictText, "cpu.cpuCapacity") {
		t.Fatalf("结论必须点名通道：%s", review.VerdictText)
	}
	check, _ := checkByChannel(review, "cpu.cpuCapacity")
	if check.Severity != reviewSeverityHigh {
		t.Fatalf("算力变化应是 high：%s/%s", check.Status, check.Severity)
	}
	// 登记表里 gs101 的算力是 160/498/1024，所以这条会先命中「声明讲不通」；
	// 若登记表没有该字段，才退回「与基线不同」。两种都算对，但不能是 same/info。
	if check.Status != reviewContradictsDeclared && check.Status != reviewDiffers {
		t.Fatalf("算力变化的状态不对：%s", check.Status)
	}
	if !strings.Contains(check.Advice, "内核") && !strings.Contains(check.Advice, "讲不通") {
		t.Fatalf("建议要指出成因方向：%s", check.Advice)
	}
}

// 命中另一台机器的真实值 → matches-another-hardware。这是伪装最典型的形状。
func TestReviewDetectsValueFromAnotherHardware(t *testing.T) {
	library := []reviewFacts{
		// 真机：Pixel 6（gs101）
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		// 真机：另一台（声明 sm8550，常量完全不同）
		factsOf("SM-S911B", 29, 1_700_000_100_000, withOverrides(pixelConstants(), map[string]string{
			"cpu.cpuParts":         "0x41:0xd4d×1 / 0x41:0xd4e×3 / 0x41:0xd4f×4",
			"cpu.cpuCapacity":      "256/1024/2048",
			"memory.cmaTotal":      "312 MiB",
			"runtime.glesRenderer": "Adreno 740",
			"system.socModel":      "sm8550",
		})),
	}
	// 目标：声明 sm8550，却带着 Pixel 6 的算力/CMA（线上真实出现过这种组合）
	target := factsOf("SM-S911B", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"system.socModel": "sm8550",
	}))

	review := buildROMReview(target, library, "auto")
	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("抄来的常量却判成 %s：%s", review.Verdict, review.VerdictText)
	}
	found := false
	for _, check := range review.Checks {
		if check.Status == reviewOtherDevice {
			found = true
			// 要把「值是从哪来的」说清。旧实现的 advice 只抄基线里的机型（Pixel 6），
			// 而 H10 之后 cpu.cpuParts / 算力 / CMA 改由登记表正面定名：值命中的是
			// gs101（Tensor G1），基线里那台 Pixel 6 只是同一批值的出现位置。
			// 两句都指向同一颗芯片，所以两种写法都算说清了来源；新写法的可复核性更强
			// （机型可以改，登记表里的画像值不能）。
			if !strings.Contains(check.Advice, "Pixel 6") && !strings.Contains(check.Advice, "gs101") {
				t.Fatalf("%s 应该指出值来自哪颗已登记芯片：%s", check.Channel, check.Advice)
			}
			break
		}
	}
	if !found {
		t.Fatal("没有任何通道被标成 matches-another-hardware")
	}
}

// 基线不足 → insufficient-baseline，不许给「一致」。
func TestReviewSaysInsufficientWhenBaselineThin(t *testing.T) {
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants())
	review := buildROMReview(target, nil, "auto")
	if review.Verdict != reviewVerdictInsufficient {
		t.Fatalf("空基线却判成 %s", review.Verdict)
	}
	if !strings.Contains(review.VerdictText, "不足以支撑") {
		t.Fatalf("结论要说清不足以支撑：%s", review.VerdictText)
	}
	joined := strings.Join(review.Caveats, " / ")
	if !strings.Contains(joined, "少于 2 份") {
		t.Fatalf("基线不足必须进 caveats：%s", joined)
	}
	// 即使没有基线，也不能把「基线没数据」渲染成 high。
	for _, check := range review.Checks {
		if check.Severity == reviewSeverityHigh {
			t.Fatalf("空基线下 %s 不该是 high", check.Channel)
		}
	}
}

// 基线段选择：同机型优先，其次同 SoC，再次全库；显式指定要照办。
func TestReviewBaselineSegmentSelection(t *testing.T) {
	target := factsOf("Pixel 6", 29, 1, withOverrides(pixelConstants(), map[string]string{"system.socModel": "gs101"}))
	otherModelSameSoc := factsOf("Pixel 6 Pro", 29, 2, pixelConstants())
	otherModelSameSoc.DeclaredSoc = "gs101"
	sameModel := factsOf("Pixel 6", 29, 3, pixelConstants())
	// 同机型但不同 SoC：用来证明显式 baseline=soc 只按芯片过滤，不会把同机型顺手带进来。
	sameModel.DeclaredSoc = "gs201"

	cases := []struct {
		name    string
		library []reviewFacts
		request string
		segment string
		reports int
	}{
		{"同机型两份 → same-model", []reviewFacts{sameModel, sameModel}, "auto", "same-model", 2},
		{"只有同 SoC 两份 → same-soc", []reviewFacts{otherModelSameSoc, otherModelSameSoc}, "auto", "same-soc", 2},
		{"什么都没有 → whole-library", nil, "auto", "whole-library", 0},
		{"显式 soc", []reviewFacts{sameModel, otherModelSameSoc}, "soc", "same-soc", 1},
		{"显式 model", []reviewFacts{sameModel, otherModelSameSoc}, "model", "same-model", 1},
		{"显式 all", []reviewFacts{sameModel, otherModelSameSoc}, "all", "whole-library", 2},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			review := buildROMReview(target, testCase.library, testCase.request)
			if review.Baseline.Segment != testCase.segment || review.Baseline.Reports != testCase.reports {
				t.Fatalf("得到 %s/%d，想要 %s/%d",
					review.Baseline.Segment, review.Baseline.Reports, testCase.segment, testCase.reports)
			}
		})
	}
}

// 模拟器痕迹出现即告警；真机「没有这一条」不能被当成缺口。
func TestReviewEmulatorSignalAndAbsence(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	clean := buildROMReview(factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants()), library, "auto")
	check, ok := checkByChannel(clean, "system.bootQemu")
	if !ok {
		t.Fatal("缺少 system.bootQemu")
	}
	if check.Status != reviewTargetSilent || check.Severity != reviewSeverityInfo {
		t.Fatalf("真机没有 qemu 痕迹应是 target-silent/info：%s/%s", check.Status, check.Severity)
	}
	if !strings.Contains(check.Advice, "正常形状") {
		t.Fatalf("要说明这是正常形状：%s", check.Advice)
	}
	if clean.Verdict == reviewVerdictSuspicious {
		t.Fatalf("没有模拟器痕迹却判成可疑：%s", clean.VerdictText)
	}

	dirty := buildROMReview(
		factsOf("Pixel 6", 29, 1_700_000_300_000, withOverrides(pixelConstants(), map[string]string{"system.bootQemu": "qemu"})),
		library, "auto")
	if dirty.Verdict != reviewVerdictSuspicious {
		t.Fatalf("有 qemu 痕迹却判成 %s", dirty.Verdict)
	}
	qemu, _ := checkByChannel(dirty, "system.bootQemu")
	if qemu.Severity != reviewSeverityHigh {
		t.Fatalf("qemu 痕迹应是 high：%s", qemu.Severity)
	}
}

// 字段集更旧导致的缺失是版本差异，不是异常。
func TestReviewOldFieldSetIsVersionGap(t *testing.T) {
	old := withOverrides(pixelConstants(), nil)
	delete(old, "environment.overlayDeviceCodename")
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	review := buildROMReview(factsOf("Pixel 6", 25, 1_700_000_200_000, old), library, "auto")
	if review.Verdict == reviewVerdictSuspicious {
		t.Fatalf("缺通道不等于可疑：%s", review.VerdictText)
	}
	joined := strings.Join(review.Caveats, " / ")
	if !strings.Contains(joined, "字段集 25") {
		t.Fatalf("caveat 要点明字段集差距：%s", joined)
	}
}

// 上一版差异：改了什么、没改什么，分类必须准。
func TestReviewPreviousSubmissionClassification(t *testing.T) {
	previous := factsOf("Pixel 6", 29, 1_700_000_000_000, withOverrides(pixelConstants(), map[string]string{
		"system.buildId": "old-build",
		"system.selinux": "enforcing",
	}))
	target := factsOf("Pixel 6", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"system.buildId": "new-build",
		"system.selinux": "enforcing",
	}))
	out := reviewPreviousOf(previous, target)
	if out.ReportID == "" {
		var _ = out
	}
	channels := changeChannels(out.Changed)
	if len(channels) != 1 || channels[0] != "system.buildId" {
		t.Fatalf("改动清单不对：%v", channels)
	}
	if out.Changed[0].From != "old-build" || out.Changed[0].To != "new-build" {
		t.Fatalf("from/to 不对：%+v", out.Changed[0])
	}
	if out.SameCount == 0 {
		t.Fatal("相同通道计数为 0，说明分类把「没改」也当成改了")
	}
}

// summary 是给智能体直接引用的文本，必须与 verdict/高危通道一致。
func TestReviewSummaryMatchesVerdict(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	review := buildROMReview(
		factsOf("Pixel 6", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{"memory.cmaTotal": "128 MiB"})),
		library, "auto")
	if !strings.Contains(review.Summary, review.Verdict) {
		t.Fatalf("summary 里没有 verdict：%s", review.Summary)
	}
	if !strings.Contains(review.Summary, "memory.cmaTotal") {
		t.Fatalf("summary 里没有高危通道：%s", review.Summary)
	}
}

// 处理器参数校验：坏 baseline、坏 id、未鉴权都要在碰数据库之前拒掉。
func TestROMReviewRejectsBadInput(t *testing.T) {
	router := (server{token: "test-token"}).routes()

	bad := []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/admin/reports/not-a-uuid/rom-review", "", 400},
		{"GET", "/api/admin/reports/3f2a1b4c-5d6e-4f70-8123-9abcdef01234/rom-review?baseline=weird", "", 400},
		{"POST", "/api/admin/rom-review?baseline=weird", "{}", 400},
		{"POST", "/api/admin/rom-review", "not json", 400},
		{"POST", "/api/admin/rom-review", `{"report":{"parameters":[]}}`, 400},
	}
	for _, testCase := range bad {
		req := httptest.NewRequest(testCase.method, testCase.path, strings.NewReader(testCase.body))
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set("X-SigMark-Admin", "1")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		if recorder.Code != testCase.want {
			t.Fatalf("%s %s：状态码 %d，想要 %d", testCase.method, testCase.path, recorder.Code, testCase.want)
		}
	}

	// 没有令牌时先被鉴权挡住，不能被参数校验顺便放行。
	req := httptest.NewRequest("GET", "/api/admin/reports/3f2a1b4c-5d6e-4f70-8123-9abcdef01234/rom-review", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("无令牌状态码 %d，想要 401", recorder.Code)
	}
}

// 输出的 JSON 形状是给智能体消费的契约：字段名一改，别人写好的解析就断。
func TestROMReviewJSONShape(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	review := buildROMReview(factsOf("Pixel 6", 29, 1_700_000_200_000, pixelConstants()), library, "auto")
	raw, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, field := range []string{
		`"schema":"rom-review/1"`, `"verdict"`, `"verdictText"`, `"baseline"`,
		`"checks"`, `"nextSteps"`, `"caveats"`, `"summary"`, `"authenticity"`,
	} {
		if !strings.Contains(string(raw), field) {
			t.Fatalf("输出缺少 %s：%s", field, raw)
		}
	}
	if len(review.Checks) != len(romReviewChannels) {
		t.Fatalf("通道数 %d，期望 %d（清单与输出必须一一对应）", len(review.Checks), len(romReviewChannels))
	}
}

// 共用 ARM core part 不许被指成「抄来的」——这是 core-families 假警报的同类错误，
// 只是换到了 rom-review 这条路径上。0x802/0x803 是 A75/A55 的 part id，
// sdm845 与 sdm710 的核集完全相同，命中对方的值是正常硬件重叠。
func TestReviewSharedCorePartsAreNotBorrowedValues(t *testing.T) {
	sdm845 := map[string]string{
		"cpu.cpuParts":         "0x41:0x802×4 / 0x41:0x803×4",
		"cpu.cpuCapacity":      "400/1000/1800",
		"memory.cmaTotal":      "128 MiB",
		"runtime.glesRenderer": "Adreno 630",
		"system.socModel":      "sdm845",
	}
	sdm710 := map[string]string{
		"cpu.cpuParts":         "0x41:0x802×4 / 0x41:0x803×4",
		"cpu.cpuCapacity":      "300/900/1700",
		"memory.cmaTotal":      "96 MiB",
		"runtime.glesRenderer": "Adreno 616",
		"system.socModel":      "sdm710",
	}
	library := []reviewFacts{
		factsOf("MI 8", 29, 1_700_000_000_000, sdm845),
		factsOf("MI 9 SE", 29, 1_700_000_100_000, sdm710),
	}
	// 目标声明 sdm710，核集与 MI 8 完全相同——这在硬件上是正常的（同为 A75+A55）。
	review := buildROMReview(factsOf("MI 9 SE", 29, 1_700_000_200_000, sdm710), library, "auto")
	parts, _ := checkByChannel(review, "cpu.cpuParts")
	if parts.Status == reviewOtherDevice {
		t.Fatalf("共用 core part 被指成抄来的：%s", parts.Advice)
	}
	if review.Verdict == reviewVerdictSuspicious {
		t.Fatalf("共用 core part 不该触发可疑：%s", review.VerdictText)
	}
}

// 反过来：声明 gs101 却带着 sm8475 的核集，讲不通，必须指认出来。
func TestReviewBorrowedValueWhenDeclarationCannotProduceIt(t *testing.T) {
	gs101 := map[string]string{
		"cpu.cpuParts":         "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
		"runtime.glesRenderer": "Mali-G78",
		"system.socModel":      "gs101",
	}
	sm8475 := map[string]string{
		"cpu.cpuParts":         "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1",
		"cpu.cpuCapacity":      "256/1024/2048",
		"memory.cmaTotal":      "312 MiB",
		"runtime.glesRenderer": "Adreno 730",
		"system.socModel":      "sm8475",
	}
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, gs101),
		factsOf("2206122SC", 29, 1_700_000_100_000, sm8475),
	}
	// 目标：机型写 Pixel 6、声明 gs101，但核集/GPU 是 2206122SC 的。
	target := withOverrides(gs101, map[string]string{
		"cpu.cpuParts":         sm8475["cpu.cpuParts"],
		"runtime.glesRenderer": sm8475["runtime.glesRenderer"],
	})
	review := buildROMReview(factsOf("Pixel 6", 29, 1_700_000_200_000, target), library, "auto")
	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("讲不通的声明却判成 %s", review.Verdict)
	}
	parts, _ := checkByChannel(review, "cpu.cpuParts")
	// gs101 的登记核集里没有 0xd46/0xd47/0xd48，所以先命中「声明讲不通」；
	// 若那颗芯片未登记，才会走「命中别机真值」。两种都必须 high，且都必须点名原因。
	if parts.Status != reviewContradictsDeclared && parts.Status != reviewOtherDevice {
		t.Fatalf("核集状态不对：%s（%s）", parts.Status, parts.Advice)
	}
	if parts.Severity != reviewSeverityHigh {
		t.Fatalf("核集矛盾必须是 high：%s", parts.Severity)
	}
	if !strings.Contains(parts.Advice, "gs101") && !strings.Contains(parts.Advice, "2206122SC") {
		t.Fatalf("要点名矛盾依据：%s", parts.Advice)
	}
}

// 全库段 + 库里没有同型号真机时，「与基线不同」不许报 high。
// 否则新机型第一次复核就全红，全红等于没信号。
func TestReviewWholeLibrarySegmentDoesNotAlarmOnMissingModel(t *testing.T) {
	other := map[string]string{
		"cpu.cpuParts":         "0x41:0x802×4 / 0x41:0x803×4",
		"cpu.cpuCapacity":      "400/1000/1800",
		"memory.cmaTotal":      "128 MiB",
		"runtime.glesRenderer": "Adreno 630",
		"system.socModel":      "sdm845",
	}
	library := []reviewFacts{factsOf("MI 8", 29, 1_700_000_000_000, other)}
	// 目标是一台库里没有的新机器，声明一个未登记的 SoC。
	fresh := map[string]string{
		"cpu.cpuParts":         "0x41:0xd4d×1 / 0x41:0xd4e×3 / 0x41:0xd4f×4",
		"cpu.cpuCapacity":      "300/900/2000",
		"memory.cmaTotal":      "2048 MiB",
		"runtime.glesRenderer": "Immortalis-G715",
		"system.socModel":      "exynos9999",
	}
	review := buildROMReview(factsOf("Unregistered Phone", 29, 1_700_000_200_000, fresh), library, "auto")
	if review.Baseline.Segment != "whole-library" {
		t.Fatalf("基线段应为 whole-library，实际 %s", review.Baseline.Segment)
	}
	for _, check := range review.Checks {
		if check.Severity == reviewSeverityHigh && check.Status != reviewOtherDevice {
			t.Fatalf("%s 在全库段被报成 high：%s", check.Channel, check.Advice)
		}
	}
	if review.Verdict == reviewVerdictSuspicious {
		t.Fatalf("新机型不该被判可疑：%s", review.VerdictText)
	}
	// 但要说清「为什么不能判」，而不是假装没问题。
	if review.Verdict != reviewVerdictInsufficient && !strings.Contains(review.VerdictText, "一致") {
		t.Fatalf("结论要么说基线不足，要么说一致：%s", review.VerdictText)
	}
}

// 「与某台真机一致」不等于「与你声明的机器一致」。
// 线上真实反例：声明 sm8550，核集是 Tensor G1 的 0xd05+0xd0b+0xd44，
// 而这个值在基线里确实存在（属于 gs101 真机）。先比基线就会把矛盾洗成「一致」。
func TestReviewDeclaredContradictionBeatsBaselineMatch(t *testing.T) {
	gs101 := map[string]string{
		"cpu.cpuParts":         "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
		"runtime.glesRenderer": "Mali-G78",
		"system.socModel":      "gs101",
	}
	// 基线里有一台 gs101 真机，核集与目标完全相同。
	library := []reviewFacts{factsOf("Pixel 6", 29, 1_700_000_000_000, gs101)}
	// 目标声明 sm8550，却带着 gs101 的核集——库里「有一模一样的值」，
	// 但那台机器不是它声明的机器。
	target := withOverrides(gs101, map[string]string{"system.socModel": "sm8550"})
	review := buildROMReview(factsOf("SM-S911B", 29, 1_700_000_200_000, target), library, "auto")

	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("自证矛盾被判成 %s：%s", review.Verdict, review.VerdictText)
	}
	parts, _ := checkByChannel(review, "cpu.cpuParts")
	if parts.Status != reviewContradictsDeclared {
		t.Fatalf("核集应是 contradicts-declared-hardware，实际 %s（%s）", parts.Status, parts.Advice)
	}
	if parts.Severity != reviewSeverityHigh {
		t.Fatalf("自证矛盾必须 high：%s", parts.Severity)
	}
	if !strings.Contains(parts.Advice, "sm8550") {
		t.Fatalf("要点名声明的芯片：%s", parts.Advice)
	}
}

// H10：声明名「未登记」不能成为「与基线一致」的挡箭牌。
//
// 线上报告 0dc9ce70 的实证：硬件一字未动，只把声明从 mt6985 改成 SM8650（未登记），
// 打分入口的结论不变（DECISIVE_FOREIGN_PROFILE），rom-review 却从 suspicious 掉回
// plausible——核集/算力/CMA 三条全是 gs101 的值，而 gs101 真机就在基线里，旧顺序
// 先比基线，于是四条 machine-constant 全被读成 same-as-baseline。
//
// 判据与打分链同源（hardwareFactsCheckForeignCoreSet）：实测画像正面命中另一颗已登记
// 芯片时，「与基线里的某台真机一致」不构成反证——那正是抄来的值。
func TestReviewUnregisteredDeclarationCannotMaskForeignProfile(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	// 声明 SM8650（登记表里没有这颗），实测是 gs101 的核集/算力/CMA。
	target := factsOf("SM-S928B", 29, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"system.socModel": "SM8650",
	}))
	if target.DeclaredSoc != "" {
		t.Fatalf("测试前提不成立：SM8650 在登记表里被解析成了 %q", target.DeclaredSoc)
	}

	review := buildROMReview(target, library, "auto")
	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("声明名未登记就让结论掉回 %s：%s", review.Verdict, review.VerdictText)
	}
	parts, ok := checkByChannel(review, "cpu.cpuParts")
	if !ok {
		t.Fatal("缺少 cpu.cpuParts")
	}
	if parts.Status != reviewOtherDevice || parts.Severity != reviewSeverityHigh {
		t.Fatalf("核集与 gs101 完全一致，应是 matches-another-hardware/high：%s/%s（%s）",
			parts.Status, parts.Severity, parts.Advice)
	}
	if !strings.Contains(parts.Advice, "gs101") {
		t.Fatalf("要点名命中的登记芯片（gs101）：%s", parts.Advice)
	}

	// 对照组：同一份硬件，声明换成**已登记**的 mt6985——也必须 suspicious，
	// 此时走的是「声明讲不通」而不是「命中别机」。两种声明名都不该改变结论。
	registered := factsOf("SM-S928B", 29, 1_700_000_300_000, withOverrides(pixelConstants(), map[string]string{
		"system.socModel": "mt6985",
	}))
	if got := buildROMReview(registered, library, "auto").Verdict; got != reviewVerdictSuspicious {
		t.Fatalf("同一份硬件、已登记的假声明却判成 %s——结论取决于声明名是否登记", got)
	}
}

// H10 的反面：未登记 ≠ 可疑。一台真实的表外新机型（整套值都不在登记表里）必须保持
// plausible——正面定名只认「实测值恰好等于另一颗登记芯片的画像」，认不出来就是认不出来。
// 没有这条，H10 的修法会退化成「凡是没登记的型号一律可疑」，那是 core-families 假警报
// 的镜像错误（把覆盖率缺口当成证据）。
func TestReviewUnregisteredDeclarationWithUnknownProfileStaysPlausible(t *testing.T) {
	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	fresh := map[string]string{
		"cpu.cpuParts":         "0x41:0xd4d×1 / 0x41:0xd4e×3 / 0x41:0xd4f×4",
		"cpu.cpuCapacity":      "300/900/2000",
		"memory.cmaTotal":      "2048 MiB",
		"runtime.glesRenderer": "Immortalis-G715",
		"system.socModel":      "exynos9999",
	}
	review := buildROMReview(factsOf("Unregistered Phone", 29, 1_700_000_200_000, fresh), library, "auto")
	if review.Verdict != reviewVerdictPlausible {
		t.Fatalf("真实的表外新机型被判成 %s：%s", review.Verdict, review.VerdictText)
	}
	for _, check := range review.Checks {
		if check.Severity == reviewSeverityHigh {
			t.Fatalf("表外新机型没有命中任何登记画像，却把 %s 报成 high：%s", check.Channel, check.Advice)
		}
	}
}

// H11：内核伪文件的文件身份对不上时，rom-review 不许拿投影值去比基线。
//
// 线上报告 18968144 的实证：environment.kernelProvenance 五条探针全部 fd_stat_disagree，
// 打分入口把 cpu.cpuParts / cpu.cpuCapacity / memory.cmaTotal 记成 UNAVAILABLE 缺口、
// authenticity 判 contradictory，rom-review 旧实现却直接读原始行，三条全报 same-as-baseline、
// 结论 plausible。判定链已经在打分那边说过「这些值不是内核给的」，rom-review 不能反着说。
func TestReviewKernelProjectionSuppressesDependentChannels(t *testing.T) {
	// 与线上样本同形：五条探针，fd 与 stat 一致、同属外来文件系统（身份类）。
	// open 侧缓存类（NE2213 形状，fd 外来而 stat 侧真伪文件）不压档也不降级，
	// 见 kernel_provenance_test 的缓存类用例。
	projected := strings.Join([]string{
		kernelProvenanceSample("/proc/cpuinfo", 1, 914, 768, 8, 1, 994, realProcDev),
		kernelProvenanceSample("/sys/devices/system/cpu/cpu0/cpu_capacity", 1, 915, 4, 8, 1, 995, realSysDev),
		kernelProvenanceSample("/sys/devices/system/cpu/cpu4/cpu_capacity", 1, 916, 4, 8, 1, 996, realSysDev),
		kernelProvenanceSample("/sys/devices/system/cpu/cpu7/cpu_capacity", 1, 917, 5, 8, 1, 997, realSysDev),
		kernelProvenanceSample("/proc/meminfo", 1, 918, 50, 8, 1, 998, realProcDev),
	}, ";")
	report := reviewReport("Pixel 6", 33, 1_700_000_200_000, withOverrides(pixelConstants(), map[string]string{
		"environment.kernelProvenance": projected,
	}))
	facts := reviewFactsOf(report)
	for _, key := range []string{"cpu.cpuParts", "cpu.cpuCapacity", "memory.cmaTotal"} {
		if value := facts.Values[key]; value != nil {
			t.Fatalf("%s 来自被投影的内核，仍然进了 facts：%q", key, *value)
		}
	}

	library := []reviewFacts{
		factsOf("Pixel 6", 29, 1_700_000_000_000, pixelConstants()),
		factsOf("Pixel 6", 29, 1_700_000_100_000, pixelConstants()),
	}
	review := buildROMReview(facts, library, "auto")
	if review.Verdict == reviewVerdictPlausible {
		t.Fatalf("内核投影已被打分入口认定，rom-review 却判 plausible：%s", review.VerdictText)
	}
	if review.Verdict != reviewVerdictSuspicious {
		t.Fatalf("内核投影应判 suspicious，实际 %s", review.Verdict)
	}
	kp, ok := checkByChannel(review, "environment.kernelProvenance")
	if !ok {
		t.Fatal("缺少 environment.kernelProvenance：投影这件事在 checks 里一个字都没有")
	}
	if kp.Status != reviewKernelProjected || kp.Severity != reviewSeverityHigh {
		t.Fatalf("内核身份对不上应是 kernel-projection/high：%s/%s（%s）",
			kp.Status, kp.Severity, kp.Advice)
	}
	if !strings.Contains(kp.Advice, "fd_stat_disagree") {
		t.Fatalf("建议要点出具体原因（fd_stat_disagree）：%s", kp.Advice)
	}
	if !strings.Contains(review.VerdictText, "DECISIVE_KERNEL_PROJECTION") {
		t.Fatalf("verdictText 要点名打分入口的压档：%s", review.VerdictText)
	}
}
