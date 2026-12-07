package main

import (
	"strings"
	"testing"
)

// 盲测集准确率：混淆矩阵。
//
// 这组测试守的不是「比例算得对不对」（那是一行除法），而是三件更容易出错的事：
//
//  1. n=0 时 accuracy 必须是 nil，不能是 0 —— 0 会被读成「准确率零」；
//  2. 没有结论的报告不许并进任何一格 —— 并进「抓到」让准确率虚高，并进「漏掉」让它虚低；
//  3. C 档也算「抓到」—— 对一份已知伪装的样本，被判 C 说明它已经被标记出来了。

func truth(id, ground string) reportTruth {
	return reportTruth{ReportID: id, GroundTruth: ground}
}

func verdict(id, band string) truthVerdict {
	return truthVerdict{ReportID: id, Band: band}
}

// n=0：不是「零准确率」，是「没测」。
func TestAccuracyEmptyIsNilNotZero(t *testing.T) {
	report := accuracyOf(nil, nil)
	if report.N != 0 {
		t.Fatalf("N=%d，应为 0", report.N)
	}
	if report.Accuracy != nil {
		t.Fatalf("n=0 时 accuracy 必须是 null，实际 %v —— 0 会被读成「准确率零」", *report.Accuracy)
	}
	if !strings.Contains(report.Note, "没测") {
		t.Fatalf("n=0 的说明必须写「没测」：%q", report.Note)
	}
}

// 没有结论的报告不许并进任何一格。
//
// 这是这张表最容易犯的错：把 band="?" 的报告算成「漏掉」，
// 于是准确率被一份**判定链根本没出结论**的样本拉低。
func TestAccuracyUndecidedIsNotCountedEitherWay(t *testing.T) {
	truths := []reportTruth{
		truth("a", "disguised"),
		truth("b", "disguised"),
		truth("c", "honest"),
	}
	verdicts := map[string]truthVerdict{
		"a": verdict("a", "D"), // 抓到
		"b": verdict("b", "?"), // 没结论
		// c 完全没有 verdict（报告被删）
	}
	report := accuracyOf(truths, verdicts)

	if report.Disguised.Caught.N != 1 {
		t.Fatalf("caught=%d，应为 1", report.Disguised.Caught.N)
	}
	if report.Disguised.Missed.N != 0 {
		t.Fatalf("没结论的被算成漏掉了：missed=%d", report.Disguised.Missed.N)
	}
	if report.Honest.FalseAlarm.N != 0 || report.Honest.Passed.N != 0 {
		t.Fatalf("缺失报告被算进了诚实一侧：passed=%d falseAlarm=%d",
			report.Honest.Passed.N, report.Honest.FalseAlarm.N)
	}
	if report.Undecided != 2 {
		t.Fatalf("undecided=%d，应为 2（b 没结论 + c 报告缺失）", report.Undecided)
	}
	// 分母只算有结论的那 1 份。
	if report.Accuracy == nil || *report.Accuracy != 1.0 {
		t.Fatalf("accuracy 应为 1.0（1 份有结论且判对），实际 %v", report.Accuracy)
	}
}

// 诚实设备被判 C/D 是误报；被判 A/B 是通过。
func TestAccuracyHonestSide(t *testing.T) {
	truths := []reportTruth{truth("ok", "honest"), truth("bad", "honest")}
	report := accuracyOf(truths, map[string]truthVerdict{
		"ok":  verdict("ok", "A"),
		"bad": verdict("bad", "D"),
	})
	if report.Honest.Passed.N != 1 || report.Honest.FalseAlarm.N != 1 {
		t.Fatalf("passed=%d falseAlarm=%d，应各为 1",
			report.Honest.Passed.N, report.Honest.FalseAlarm.N)
	}
	if report.Accuracy == nil || *report.Accuracy != 0.5 {
		t.Fatalf("accuracy 应为 0.5，实际 %v", report.Accuracy)
	}
}

// C 档也算抓到。
//
// 对一份**已知伪装**的样本，判 C 说明它已经被标记出来（有明确扣分、未到决定性）。
// 把它算成漏掉，等于要求所有伪装都必须打到 D —— 那会让「抓到」变成
// 「打到最高档」，而这两件事不是一回事。
func TestAccuracyDisguisedBandCCountsAsCaught(t *testing.T) {
	report := accuracyOf([]reportTruth{truth("x", "disguised")},
		map[string]truthVerdict{"x": verdict("x", "C")})
	if report.Disguised.Caught.N != 1 {
		t.Fatalf("band C 应算抓到，实际 caught=%d missed=%d",
			report.Disguised.Caught.N, report.Disguised.Missed.N)
	}
}

// 样本少时必须声明「不是准确率估计」。
func TestAccuracySmallSampleDeclaresLimit(t *testing.T) {
	report := accuracyOf([]reportTruth{truth("a", "disguised")},
		map[string]truthVerdict{"a": verdict("a", "D")})
	if !strings.Contains(report.Note, "不是准确率估计") {
		t.Fatalf("1 份样本必须声明不是准确率估计：%q", report.Note)
	}
}

// 样本够时仍然限定「已标注样本内」。
func TestAccuracyLargeSampleStillQualifies(t *testing.T) {
	truths := make([]reportTruth, 0, 12)
	verdicts := map[string]truthVerdict{}
	for index := 0; index < 12; index++ {
		id := "r" + string(rune('a'+index))
		truths = append(truths, truth(id, "disguised"))
		verdicts[id] = verdict(id, "D")
	}
	report := accuracyOf(truths, verdicts)
	if !strings.Contains(report.Note, "已标注样本内") {
		t.Fatalf("样本够时也必须限定「已标注样本内」：%q", report.Note)
	}
	if report.Accuracy == nil || *report.Accuracy != 1.0 {
		t.Fatalf("accuracy 应为 1.0，实际 %v", report.Accuracy)
	}
}

// 全部标注但全都没结论：准确率算不出来，且说明要讲清为什么。
func TestAccuracyAllUndecidedExplainsWhy(t *testing.T) {
	report := accuracyOf([]reportTruth{truth("a", "disguised")},
		map[string]truthVerdict{"a": verdict("a", "")})
	if report.Accuracy != nil {
		t.Fatalf("全都没结论时 accuracy 必须是 null，实际 %v", *report.Accuracy)
	}
	if !strings.Contains(report.Note, "算不出来") {
		t.Fatalf("说明要讲清为什么算不出来：%q", report.Note)
	}
}

// 真值只允许 disguised / honest 两种；别的值算 undecided 而不是猜。
func TestAccuracyUnknownGroundTruthIsUndecided(t *testing.T) {
	report := accuracyOf([]reportTruth{truth("a", "maybe")},
		map[string]truthVerdict{"a": verdict("a", "D")})
	if report.Undecided != 1 {
		t.Fatalf("未知真值应计 undecided，实际 undecided=%d", report.Undecided)
	}
	if report.Disguised.Caught.N+report.Honest.Passed.N != 0 {
		t.Fatal("未知真值不许被算成任何一格")
	}
}
