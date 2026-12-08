package main

import "testing"

// 启动状态的两条自洽。
//
// 实测（库里 5 份报告）：orange+enforcing ×2、green+enforcing ×3，全部满足。
func TestBootStateFlagsUnknownValues(t *testing.T) {
	gap := bootStateFinding(scoreFixture(map[string]string{
		"environment.verifiedBoot": "purple",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonBootStateUnknown {
		t.Fatalf("purple 不在词表里，没有报缺口：%+v", gap)
	}
}

func TestBootStateFlagsVerifiedWithoutEnforcingVerity(t *testing.T) {
	gap := bootStateFinding(scoreFixture(map[string]string{
		"environment.verifiedBoot": "green",
		"environment.verityMode":   "logging",
	}, nil))
	if gap == nil || gap.Reason != scoreReasonVerityNotEnforcingWhileVerified {
		t.Fatalf("green 却 logging，没有报缺口：%+v", gap)
	}
}

// 反向：库里两种真实组合必须沉默；orange 配非 enforcing 也沉默（orange 不承诺 verity 强制）。
func TestBootStateSilentOnRealAndPlausibleValues(t *testing.T) {
	for _, values := range []map[string]string{
		{"environment.verifiedBoot": "green", "environment.verityMode": "enforcing"},
		{"environment.verifiedBoot": "orange", "environment.verityMode": "enforcing"},
		{"environment.verifiedBoot": "orange", "environment.verityMode": "logging"},
		{"environment.verifiedBoot": "red"},
		{"environment.verifiedBoot": "green"}, // verity 读不到 → 沉默（那是别的缺口）
	} {
		if gap := bootStateFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", values, gap)
		}
	}
}
