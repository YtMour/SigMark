package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// 覆盖率的三档口径：0 份、<20 份、≥20 份，各自必须说清「能不能当准确率」。
func TestAccuracyCoverageSaysWhatTheNumberCannotBear(t *testing.T) {
	if note := accuracyCoverage(0, 77).Note; note == "" {
		t.Fatal("零标注时没有说明")
	} else if note == accuracyCoverage(25, 77).Note {
		t.Fatalf("零标注与足量样本用了同一句话：%q", note)
	}
	small := accuracyCoverage(2, 77)
	if small.Labelled != 2 || small.Active == nil || *small.Active != 77 {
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

// 活跃计数**读失败**：active 必须是 null，note 必须说「未知」。
//
// 旧写法把错误吞成 active=0，于是同一屏上同时出现「覆盖率 0/100%」和
// 「库里没有活跃报告，先采集再谈标注」——而真相是这一次没查到。
// 这两件事对读者的指令相反：一个是「去采集」，一个是「去修库」。
func TestAccuracyCoverageFailureIsUnknownNotZero(t *testing.T) {
	failed := accuracyCoverageOf(3, 0, errors.New("connection reset"))
	if failed.Labelled != 3 {
		t.Fatalf("标注数被读失败带偏了：%d（标注数与活跃计数是两次独立的读）", failed.Labelled)
	}
	if failed.Active != nil {
		t.Fatalf("读失败却给了 active=%d：那会被读成「库里没有活跃报告」", *failed.Active)
	}
	if failed.Note == "" {
		t.Fatal("读失败却没有 note：沉默会被读成「一切正常」")
	}
	if !strings.Contains(failed.Note, "未知") {
		t.Fatalf("note 没有说「未知」：%q", failed.Note)
	}
	// 反向：不许复用「库里没有活跃报告」那句断言。
	if failed.Note == accuracyCoverage(0, 0).Note {
		t.Fatalf("读失败与「真的 0 份」共用了同一句话：%q", failed.Note)
	}

	// wire 上必须是 null，不是 0。
	raw, err := json.Marshal(failed)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, want := range []string{`"active":null`, `"labelled":3`, `"note":"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("响应缺少 %s：%s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"active":0`) {
		t.Fatalf("读失败时仍然发了 0：%s", raw)
	}
}

// 正常路径不许被这次改动带偏：读到了就必须是一个真数字。
func TestAccuracyCoverageNormalPathKeepsTheNumber(t *testing.T) {
	ok := accuracyCoverageOf(2, 77, nil)
	if ok.Active == nil || *ok.Active != 77 {
		t.Fatalf("正常路径的 active = %v，想要 77", ok.Active)
	}
	if ok.Note != accuracyCoverage(2, 77).Note {
		t.Fatalf("正常路径的 note 改了口：%q", ok.Note)
	}
}

// 端点到端点的组装：活跃计数读失败时，payload 里 coverage.active 必须是 null，
// 而且 accuracy 本身仍然是 null（n=0）——两个「没有数字」不能靠同一个 0 表示。
func TestAccuracyPayloadCarriesUnknownCoverage(t *testing.T) {
	truths := []reportTruth{{ReportID: "r1", GroundTruth: "honest"}}
	verdicts := map[string]truthVerdict{"r1": {ReportID: "r1", Band: "A", Value: intPtr(100)}}
	report := accuracyWithCoverage(truths, verdicts, 0, errors.New("count failed"))
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(raw), `"coverage":{"labelled":1,"active":null`) {
		t.Fatalf("coverage 形状不对：%s", raw)
	}
	if !strings.Contains(string(raw), "未知") {
		t.Fatalf("note 没有说「未知」：%s", raw)
	}
}
