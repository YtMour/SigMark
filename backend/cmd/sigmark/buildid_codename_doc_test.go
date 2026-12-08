package main

import "testing"

// 文档级断言：这条判据必须真的进扣分账本（上面那几条只测函数本身，
// 把接入删掉它们照样绿——反证时发现的）。
func TestBuildIdCodenameConflictReachesTheScoreDocument(t *testing.T) {
	values := map[string]string{
		"system.device":  "lemonadep",
		"system.buildId": "oriole-user 14 AP2A.240905.003.F1 release-keys",
		"system.model":   "NE2213",
	}
	score := scoreEvidenceAt(values, nil, 2026)
	found := 0
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == scoreCodeBuildIdCodenameConflict {
				found++
				if deduction.Points != scoreBuildIdCodenameConflictPoints {
					t.Fatalf("分值 = %d，想要 %d", deduction.Points, scoreBuildIdCodenameConflictPoints)
				}
			}
		}
	}
	if found != 1 {
		t.Fatalf("扣分账本里出现 %d 次 BUILD_ID_CODENAME_CONFLICT，想要 1 次：%+v", found, score.Axes)
	}
}
