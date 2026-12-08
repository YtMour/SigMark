package main

import "testing"

// Android 版本名与 API 级别必须成对（标准映射）。
//
// 实测（库里 5 份报告）：14 / 34，全部匹配。
func TestReleaseApiFlagsMismatch(t *testing.T) {
	for _, pair := range [][2]string{
		{"14", "33"}, {"13", "34"}, {"15", "33"},
	} {
		values := map[string]string{"system.release": pair[0], "system.api": pair[1]}
		gap := releaseApiFinding(scoreFixture(values, nil))
		if gap == nil || gap.Reason != scoreReasonReleaseApiMismatch {
			t.Fatalf("%v 版本名与 API 不成对，没有报缺口：%+v", pair, gap)
		}
	}
}

// 反向：正确配对、以及表外版本名（认不出）都沉默。
func TestReleaseApiSilentOnCorrectAndUnknownPairs(t *testing.T) {
	for _, pair := range [][2]string{
		{"14", "34"}, {"13", "33"}, {"12", "31"}, {"12L", "32"}, {"16", "36"},
		// 表外版本名：厂商自造或未来版本，认不出就不判
		{"14.0.1", "34"}, {"17", "37"},
	} {
		values := map[string]string{"system.release": pair[0], "system.api": pair[1]}
		if gap := releaseApiFinding(scoreFixture(values, nil)); gap != nil {
			t.Fatalf("%v 不该报缺口：%+v", pair, gap)
		}
	}
}
