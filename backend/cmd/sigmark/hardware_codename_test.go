package main

import "testing"

// cpu.hardware 只认「另一台已登记机型的代号」。
//
// 实测（库里 5 份报告）：Pixel 的 hardware=oriole（代号），小米/一加是 qcom / mt6833 / mtk（平台名），
// 三星是 exynos（厂商名）。所以「hardware 必须等于 device」会误报 3/5 的报告——
// 这条只比「已登记代号」，平台名一律沉默。
func TestHardwareCodenameConflictFiresOnRegisteredForeignCodename(t *testing.T) {
	values := map[string]string{
		"system.device": "lemonadep",
		"cpu.hardware":  "oriole",
		"system.model":  "NE2213",
	}
	deduction := hardwareCodenameConflict(scoreFixture(values, nil))
	if deduction == nil {
		t.Fatal("hardware 写成另一台已登记机型的代号，没有判矛盾")
	}
	if deduction.Points != scoreHardwareCodenamePoints {
		t.Fatalf("分值 = %d，想要 %d", deduction.Points, scoreHardwareCodenamePoints)
	}
}

// 反向：平台名 / 厂商名（库里真实取值）必须沉默，否则每台非 Pixel 机器都会多一条扣分。
func TestHardwareCodenameConflictSilentForPlatformNames(t *testing.T) {
	for _, hardware := range []string{"qcom", "mt6833", "mtk", "exynos", "sdm845"} {
		values := map[string]string{"system.device": "dipper", "cpu.hardware": hardware}
		if deduction := hardwareCodenameConflict(scoreFixture(values, nil)); deduction != nil {
			t.Fatalf("%q 是平台名/厂商名，却被判成矛盾：%+v", hardware, deduction)
		}
	}
}

// 反向：hardware == device（Pixel 真实形状）→ 沉默。
func TestHardwareCodenameConflictSilentWhenEqual(t *testing.T) {
	values := map[string]string{"system.device": "oriole", "cpu.hardware": "oriole"}
	if deduction := hardwareCodenameConflict(scoreFixture(values, nil)); deduction != nil {
		t.Fatalf("相等却报了矛盾：%+v", deduction)
	}
}

// 文档级：这条判据必须真的进扣分账本（第 2 轮踩过——只测函数，删掉接入照样绿）。
func TestHardwareCodenameConflictReachesTheScoreDocument(t *testing.T) {
	values := map[string]string{
		"system.device": "lemonadep",
		"cpu.hardware":  "oriole",
		"system.model":  "NE2213",
	}
	score := scoreEvidenceAt(values, nil, 2026)
	found := 0
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == scoreCodeHardwareCodenameConflict {
				found++
			}
		}
	}
	if found != 1 {
		t.Fatalf("扣分账本里出现 %d 次 HARDWARE_CODENAME_CONFLICT，想要 1 次", found)
	}
}
