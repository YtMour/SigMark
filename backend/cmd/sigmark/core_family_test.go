package main

import (
	"strings"
	"testing"
)

// 核集家族的测试。两个不许犯的错：
//  1. 把「同型号舰队」写成造假（每一批真机都共享核集，那会让接口上线当天被关掉）；
//  2. 把「共用 ARM core part 的不同芯片」写成造假——0x802/0x803 是 A75/A55，
//     sdm845 与 sdm710 都有它们。这条是线上实测抓到的假警报，必须有测试钉住。

func familyObservation(assetID, reportID, cores, soc string) coreFamilyObservation {
	return coreFamilyObservation{
		AssetID:     assetID,
		ReportID:    reportID,
		Fingerprint: driftFingerprint(cores),
		CoreSet:     strings.Join(sortedDriftTokens(cores), "+"),
		DeclaredSoc: soc,
	}
}

// fakeProfiles 给出一个最小登记表：gs101 用 0xd05/0xd0b/0xd44；
// sdm845 与 sdm710 共用 0x802/0x803；sm8550 是另一套 part。
func fakeProfiles() func(string) (map[string]bool, bool) {
	table := map[string][]string{
		"gs101":  {"0xd44", "0xd0b", "0xd05"},
		"sdm845": {"0x802", "0x803"},
		"sdm710": {"0x802", "0x803"},
		"sm8550": {"0xd4d", "0xd4e", "0xd4f"},
	}
	return func(socID string) (map[string]bool, bool) {
		parts, known := table[strings.ToLower(socID)]
		if !known {
			return nil, false
		}
		out := make(map[string]bool, len(parts))
		for _, part := range parts {
			out[part] = true
		}
		return out, true
	}
}

func buildFake(observations []coreFamilyObservation) coreFamilyReport {
	return buildCoreFamiliesWith(observations, fakeProfiles())
}

func TestCoreFamiliesSameFleetIsNotAnAlert(t *testing.T) {
	// 三台同型号真机：同核集、同声明、三个资产编号。
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
		familyObservation("a2", "r2", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
		familyObservation("a3", "r3", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
	})
	if len(report.Families) != 1 {
		t.Fatalf("应只有一个家族，实得 %d", len(report.Families))
	}
	family := report.Families[0]
	if family.Verdict != familySharedFleet {
		t.Fatalf("verdict=%q，想要 %q（同型号舰队不是异常）", family.Verdict, familySharedFleet)
	}
	if len(family.Assets) != 3 {
		t.Fatalf("资产数应为 3，实得 %d", len(family.Assets))
	}
	if len(family.ForeignSocs) != 0 {
		t.Fatalf("不该有讲不通的声明：%v", family.ForeignSocs)
	}
	if strings.Contains(family.VerdictText, "伪造") {
		t.Fatalf("同型号舰队不许出现「伪造」：%s", family.VerdictText)
	}
	if !strings.Contains(family.VerdictText, "正常形态") {
		t.Fatalf("必须明说这是正常形态：%s", family.VerdictText)
	}
}

// 线上真实假警报：MI 8（sdm845）与 MI 9 SE（sdm710）核集都是 0x802+0x803。
// 正确的结论是「共用 ARM part」，而不是「同一个人伪装的」。
func TestCoreFamiliesSharedPartsIsNotAnAlert(t *testing.T) {
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
		familyObservation("a2", "r2", "0x51:0x802×4 / 0x51:0x803×4", "sdm710"),
	})
	family := report.Families[0]
	if family.Verdict != familySharedParts {
		t.Fatalf("verdict=%q，想要 %q", family.Verdict, familySharedParts)
	}
	if family.Verdict == familyCampaign {
		t.Fatal("两颗本来就用同一批 ARM part 的芯片不能被判成跨资产战役")
	}
	if len(family.ForeignSocs) != 0 {
		t.Fatalf("两颗都讲得通，不该有 foreign 声明：%v", family.ForeignSocs)
	}
	if strings.Contains(family.VerdictText, "伪造") {
		t.Fatalf("不能出现「伪造」：%s", family.VerdictText)
	}
	if !strings.Contains(family.VerdictText, "正常重叠") {
		t.Fatalf("必须解释成共用 part 的正常重叠：%s", family.VerdictText)
	}
}

func TestCoreFamiliesCampaign(t *testing.T) {
	// 线上真实形状：同一套核集（gs101 的 part），三个资产，声明过 sm8550 等讲不通的芯片。
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", "gs101"),
		familyObservation("a1", "r2", "0xd05+0xd0b+0xd44", "sm8550"),
		familyObservation("a2", "r3", "0xd05+0xd0b+0xd44", "sm8550"),
	})
	if len(report.Families) != 1 {
		t.Fatalf("应只有一个家族，实得 %d", len(report.Families))
	}
	family := report.Families[0]
	if family.Verdict != familyCampaign {
		t.Fatalf("verdict=%q，想要 %q", family.Verdict, familyCampaign)
	}
	if len(family.Assets) != 2 {
		t.Fatalf("资产数应为 2，实得 %d", len(family.Assets))
	}
	if len(family.ForeignSocs) != 1 || family.ForeignSocs[0] != "sm8550" {
		t.Fatalf("sm8550 应被判定讲不通：%v", family.ForeignSocs)
	}
	if len(family.FitsSocs) != 1 || family.FitsSocs[0] != "gs101" {
		t.Fatalf("gs101 应被判定讲得通：%v", family.FitsSocs)
	}
	// 两种解释都要写出来，读者才知道该去核对什么。
	for _, fragment := range []string{"重复建了资产", "伪装", "核对"} {
		if !strings.Contains(family.VerdictText, fragment) {
			t.Fatalf("结论缺 %q：%s", fragment, family.VerdictText)
		}
	}
	if family.Reports != 3 {
		t.Fatalf("报告数应为 3，实得 %d", family.Reports)
	}
}

func TestCoreFamiliesSingleAssetSocDrift(t *testing.T) {
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", "gs101"),
		familyObservation("a1", "r2", "0xd05+0xd0b+0xd44", "sm8550"),
	})
	family := report.Families[0]
	if family.Verdict != familySocDrift {
		t.Fatalf("verdict=%q，想要 %q", family.Verdict, familySocDrift)
	}
	if family.Verdict == familyCampaign {
		t.Fatal("单个资产上不能判成跨资产战役")
	}
}

// 未登记的 SoC 不能算「讲不通」：未登记是缺数据，不是证据。
func TestCoreFamiliesUnknownSocIsSilent(t *testing.T) {
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", "exynos9999"),
		familyObservation("a2", "r2", "0xd05+0xd0b+0xd44", "exynos9999"),
	})
	family := report.Families[0]
	if len(family.ForeignSocs) != 0 {
		t.Fatalf("未登记的 SoC 不该被当成讲不通：%v", family.ForeignSocs)
	}
	if family.Verdict != familySharedFleet {
		t.Fatalf("verdict=%q，想要 %q", family.Verdict, familySharedFleet)
	}
}

func TestCoreFamiliesEmptyAndNoDeclaration(t *testing.T) {
	t.Run("读不到核集的报告不进家族", func(t *testing.T) {
		report := buildFake([]coreFamilyObservation{
			{AssetID: "a1", ReportID: "r1"},
			{AssetID: "a2", ReportID: "r2"},
		})
		if len(report.Families) != 0 {
			t.Fatalf("空核集不该形成家族，实得 %d 个", len(report.Families))
		}
		if report.Sampled != 2 {
			t.Fatalf("sampled 应仍报 2（读到了报告，只是没有核集），实得 %d", report.Sampled)
		}
	})

	t.Run("核集有但一个声明都没有", func(t *testing.T) {
		report := buildFake([]coreFamilyObservation{
			familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", ""),
			familyObservation("a1", "r2", "0xd05+0xd0b+0xd44", ""),
		})
		family := report.Families[0]
		if family.Verdict != familyConsistent {
			t.Fatalf("verdict=%q，想要 %q", family.Verdict, familyConsistent)
		}
		// 「声明一致」在没有声明时是假命题，必须注掉。
		if !strings.Contains(family.VerdictText, "无意义") {
			t.Fatalf("没有声明时必须说明「一致」无意义：%s", family.VerdictText)
		}
	})
}

func TestCoreFamiliesOrderingPutsForeignFirst(t *testing.T) {
	report := buildFake([]coreFamilyObservation{
		familyObservation("a9", "r9", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
		familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", "sm8550"),
		familyObservation("a2", "r2", "0xd05+0xd0b+0xd44", "sm8550"),
	})
	if len(report.Families) != 2 {
		t.Fatalf("应有两个家族，实得 %d", len(report.Families))
	}
	if report.Families[0].Verdict != familyCampaign {
		t.Fatalf("有 foreign 声明的家族必须排第一，实得 %q", report.Families[0].Verdict)
	}
	// 输出必须稳定：同一批输入两次调用给出同样顺序。
	again := buildFake([]coreFamilyObservation{
		familyObservation("a2", "r2", "0xd05+0xd0b+0xd44", "sm8550"),
		familyObservation("a1", "r1", "0xd05+0xd0b+0xd44", "sm8550"),
		familyObservation("a9", "r9", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
	})
	if again.Families[0].Fingerprint != report.Families[0].Fingerprint {
		t.Fatalf("顺序不稳定：%q vs %q", again.Families[0].Fingerprint, report.Families[0].Fingerprint)
	}
}

func TestCoreFamiliesAssetDetail(t *testing.T) {
	report := buildFake([]coreFamilyObservation{
		familyObservation("a1", "r1", "0xd05", "gs101"),
		familyObservation("a1", "r2", "0xd05", "gs101"),
		familyObservation("a2", "r3", "0xd05", "gs101"),
	})
	family := report.Families[0]
	if family.Assets[0].AssetID != "a1" || family.Assets[0].Reports != 2 {
		t.Fatalf("资产明细应按报告数降序：%+v", family.Assets)
	}
	if family.Assets[1].Model != "" {
		t.Fatalf("没给机型时不该凭空造一个：%q", family.Assets[1].Model)
	}
}

// 真实登记表上跑一遍：0x802+0x803 在真表里也被 sdm845 与 sdm710 共用，
// 所以这个假警报在真实数据上同样不会复发。
func TestCoreFamiliesRealProfilesSharePartsSafely(t *testing.T) {
	report := buildCoreFamilies([]coreFamilyObservation{
		familyObservation("a1", "r1", "0x51:0x802×4 / 0x51:0x803×4", "sdm845"),
		familyObservation("a2", "r2", "0x51:0x802×4 / 0x51:0x803×4", "sdm710"),
	})
	if len(report.Families) != 1 {
		t.Fatalf("应只有一个家族，实得 %d", len(report.Families))
	}
	if report.Families[0].Verdict == familyCampaign {
		t.Fatalf("真实登记表下也不许把共用 part 判成战役：%+v", report.Families[0].ForeignSocs)
	}
}
