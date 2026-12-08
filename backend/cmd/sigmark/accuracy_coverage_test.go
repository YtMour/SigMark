package main

import "testing"

// 覆盖率的三档口径：0 份、<20 份、≥20 份，各自必须说清「能不能当准确率」。
func TestAccuracyCoverageSaysWhatTheNumberCannotBear(t *testing.T) {
	if note := accuracyCoverage(0, 77).Note; note == "" {
		t.Fatal("零标注时没有说明")
	} else if note == accuracyCoverage(25, 77).Note {
		t.Fatalf("零标注与足量样本用了同一句话：%q", note)
	}
	small := accuracyCoverage(2, 77)
	if small.Labelled != 2 || small.Active != 77 {
		t.Fatalf("覆盖率数字不对：%+v", small)
	}
	if small.Note == "" || small.Note == accuracyCoverage(30, 77).Note {
		t.Fatalf("样本不足时没有说清不能对外报：%q", small.Note)
	}
	empty := accuracyCoverage(0, 0)
	if empty.Note == "" || empty.Note == small.Note {
		t.Fatalf("库里没有报告时用了「样本不足」那句话：%q", empty.Note)
	}
}
