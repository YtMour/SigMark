package main

import "testing"

// 逐条判据的误报账：矩阵只说「这台诚实机器掉到 B」，这张表说「是 MODEL_CODENAME_CONFLICT 扣的」。
//
// 没有它，一条判据冤枉了多少台诚实机器根本无法统计——只能等用户投诉。
func TestAccuracyTalliesFalseAlarmsPerCode(t *testing.T) {
	truths := []reportTruth{
		{ReportID: "r-honest-1", GroundTruth: "honest"},
		{ReportID: "r-honest-2", GroundTruth: "honest"},
		{ReportID: "r-fake-1", GroundTruth: "disguised"},
	}
	verdicts := map[string]truthVerdict{
		// 两台诚实机器都被同一条判据扣了分。
		"r-honest-1": {Band: "B", Value: intPtr(78), Codes: []string{"MODEL_CODENAME_CONFLICT"}},
		"r-honest-2": {Band: "C", Value: intPtr(64), Codes: []string{"MODEL_CODENAME_CONFLICT", "OVERLAY_PATH_CONFLICT"}},
		"r-fake-1":   {Band: "D", Value: intPtr(52), Codes: []string{"MODEL_CODENAME_CONFLICT"}},
	}
	report := accuracyOf(truths, verdicts)

	tally := map[string]codeTally{}
	for _, row := range report.ByCode {
		tally[row.Code] = row
	}
	code := tally["MODEL_CODENAME_CONFLICT"]
	if code.FalseAlarm != 2 || code.Caught != 1 {
		t.Fatalf("MODEL_CODENAME_CONFLICT：误报 %d / 抓到 %d，想要 2 / 1", code.FalseAlarm, code.Caught)
	}
	if len(code.FalseAlarmItems) != 2 {
		t.Fatalf("误报明细 %v，想要两台诚实机器", code.FalseAlarmItems)
	}
	// 误报多的排前面：运维先看最该复核的那条。
	if report.ByCode[0].Code != "MODEL_CODENAME_CONFLICT" {
		t.Fatalf("排序不对，第一条是 %q", report.ByCode[0].Code)
	}
	if other := tally["OVERLAY_PATH_CONFLICT"]; other.FalseAlarm != 1 || other.Caught != 0 {
		t.Fatalf("OVERLAY_PATH_CONFLICT：误报 %d / 抓到 %d，想要 1 / 0", other.FalseAlarm, other.Caught)
	}
}

// 没有任何标注时，这张表必须是空的（不是一堆 0）。
func TestAccuracyCodeTallyIsEmptyWithoutLabels(t *testing.T) {
	report := accuracyOf(nil, nil)
	if len(report.ByCode) != 0 {
		t.Fatalf("没有标注却生成了 %d 行：%+v", len(report.ByCode), report.ByCode)
	}
}

func intPtr(v int) *int { return &v }
