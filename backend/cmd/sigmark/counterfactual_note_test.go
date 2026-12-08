package main

import "testing"

// 两侧同时出现是常态：改一个字段常常撤掉一条扣分、又触发另一条。
//
// 实测形状（报告 e5f42e59 把 device 改成正确代号 ovaltine）：撤掉 MODEL_CODENAME_CONFLICT，
// 却新增 IDENTITY_APP_UID 与 OVERLAY_CODENAME_MISMATCH —— 伪装在 propertyDevice 与 overlay
// 路径上是自洽的，只改一处反而露得更多。只报一侧会把这个结论说反，所以单独钉住。
func TestCounterfactualNoteReportsBothSides(t *testing.T) {
	result := counterfactualResult{
		Applied:      []string{"system.device"},
		AddedCodes:   []string{"IDENTITY_APP_UID", "OVERLAY_CODENAME_MISMATCH"},
		RemovedCodes: []string{"MODEL_CODENAME_CONFLICT"},
		BaseBand:     "D", TrialBand: "D",
	}
	note := counterfactualNote(result)
	if !containsAll(note, "撤掉", "新增") {
		t.Fatalf("两侧都有变化时说明只说了一边：%q", note)
	}

	// 只有撤掉时，不许说「新增」。
	onlyRemoved := counterfactualNote(counterfactualResult{
		Applied: []string{"system.device"}, RemovedCodes: []string{"MODEL_CODENAME_CONFLICT"},
	})
	if containsAll(onlyRemoved, "新增") {
		t.Fatalf("只撤掉扣分却说了「新增」：%q", onlyRemoved)
	}

	// 什么都没变时，说明必须点出「这条字段没有判据在用它」。
	unchanged := counterfactualNote(counterfactualResult{Applied: []string{"system.device"}})
	if !containsAll(unchanged, "不影响") {
		t.Fatalf("无变化时说明不对：%q", unchanged)
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		found := false
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
