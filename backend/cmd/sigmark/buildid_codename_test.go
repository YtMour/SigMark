package main

import "testing"

// 构建号里带着别的已登记代号 → 矛盾（10 分、不压档）。
//
// 这条不需要基线：Android 构建号是镜像里写死的，改属性不会跟着改。
// 但它也不能反过来用——实测库里 5 份报告的构建号都不带代号，
// 「构建号必须出现代号」会把所有诚实机判成可疑。
func TestBuildIdCodenameConflictFiresOnForeignCodename(t *testing.T) {
	values := map[string]string{
		"system.device":  "lemonadep",
		"system.buildId": "oriole-user 14 AP2A.240905.003.F1 release-keys",
		"system.model":   "NE2213",
	}
	deduction := buildIdCodenameConflict(scoreFixture(values, nil))
	if deduction == nil {
		t.Fatal("构建号里带着 oriole 却声明 lemonadep，没有判矛盾")
	}
	if deduction.Points != scoreBuildIdCodenameConflictPoints {
		t.Fatalf("分值 = %d，想要 %d", deduction.Points, scoreBuildIdCodenameConflictPoints)
	}
}

// 反向：构建号里带的是**本机代号** → 一致，不出声。
func TestBuildIdCodenameConflictSilentWhenItMatches(t *testing.T) {
	values := map[string]string{
		"system.device":  "oriole",
		"system.buildId": "oriole-user 14 AP2A.240905.003.F1 release-keys",
	}
	if deduction := buildIdCodenameConflict(scoreFixture(values, nil)); deduction != nil {
		t.Fatalf("代号一致却报了矛盾：%+v", deduction)
	}
}

// 反向：构建号里没有任何登记代号（真实形状）→ 沉默。
// 库里四种构建号都不带代号，这条沉默是常态，不是缺陷。
func TestBuildIdCodenameConflictSilentForCodenameFreeBuildIds(t *testing.T) {
	for _, buildID := range []string{
		"AP2A.240905.003.F1", "UKQ1.230924.001", "UP1A.231005.007",
	} {
		values := map[string]string{"system.device": "oriole", "system.buildId": buildID}
		if deduction := buildIdCodenameConflict(scoreFixture(values, nil)); deduction != nil {
			t.Fatalf("%q 不含代号却报了矛盾：%+v", buildID, deduction)
		}
	}
}

// 词匹配必须按独立词：raven 不能命中 ravenna。
func TestCodenameTokenMatchingIsWordBounded(t *testing.T) {
	if containsCodenameToken("ravenna-build", "raven") {
		t.Fatal("raven 命中了 ravenna：词边界没生效")
	}
	if !containsCodenameToken("a-raven-b", "raven") {
		t.Fatal("独立的 raven 没被认出来")
	}
	// 太短的代号不参与词匹配（两字符的 RRO tag 会到处命中）。
	if containsCodenameToken("ym-anything", "ym") {
		t.Fatal("两字符代号参与了匹配")
	}
}
