package main

import (
	"strings"
	"testing"
)

// 型号 ↔ 代号 交叉校验：**只报缺口、不扣分**。
//
// 这组测试守四条边界，每一条都对应一次真实的误判风险：
//
//  1. 表里有、代号对不上 → 出声（这是自定义 ROM 样本踩中的那对）；
//  2. 表里有、代号对得上 → 不出声（否则诚实设备每天都被提示）；
//  3. 表里**没有**这个型号 → 不出声（表不全，不能拿「不认识」当证据）；
//  4. 任一侧读不到 → 不出声（缺一侧是别的通道的缺口，不是这一条）；
//
// 以及一条更重要的：**它绝不能改变 band 或 value**。它是一条缺口，不是扣分。

func modelCodenameGapKeys(score deviceScore) []string {
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonModelCodenameMismatch {
			return gap.Keys
		}
	}
	return nil
}

// 2026-12-08 升级：NE2213（一加 10 Pro）+ lemonadep（一加 9 Pro 的代号）这一对，
// 两侧都在登记表里、却属于两台不同机型 —— 从「缺口」升成「矛盾扣 10 分、不压档」。
// 用户的要求是「完整修好，不是半修」：只报缺口等于承认这条洗白路径仍然免费。
func TestModelCodenameConflictCostsPointsWithoutDecisiveCap(t *testing.T) {
	values := honestPixel6Evidence()
	// 真实形状：型号是一加 10 Pro（NE2213），代号抄成了 9 Pro 的 lemonadep。
	values["system.model"] = "NE2213"
	values["system.propertyModel"] = "NE2213"
	values["system.device"] = "lemonadep"
	values["system.propertyDevice"] = "lemonadep"
	delete(values, "environment.overlayEvidence")

	score := scoreEvidenceAt(values, nil, 2026)
	keys := modelCodenameGapKeys(score)
	// 键序不是契约（orderScoreUndetermined 会排序），按集合比。
	joined := strings.Join(keys, ",")
	if len(keys) != 2 || !strings.Contains(joined, "system.model") || !strings.Contains(joined, "system.device") {
		t.Fatalf("缺口 keys = %v，想要 system.model + system.device", keys)
	}
	points := 0
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == scoreCodeModelCodenameConflict {
				points += deduction.Points
			}
		}
	}
	if points != scoreModelCodenameConflictPoints {
		t.Fatalf("矛盾扣分 = %d，想要 %d", points, scoreModelCodenameConflictPoints)
	}
	// 它不压档：这条证明「有一处声明是改的」，不指认整台机器是假的。
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_PROFILE_UNMATCHED" || cap.Code == "DECISIVE_KERNEL_PROJECTION" {
			t.Fatalf("型号↔代号 不该产生决定性上限：%+v", score.Caps)
		}
	}
}

func TestModelCodenameMismatchSilentWhenCodenamesAgree(t *testing.T) {
	// 原版 Pixel 6：model=Pixel 6、device=oriole，表里这条是 verified。
	if keys := modelCodenameGapKeys(scoreEvidenceAt(honestPixel6Evidence(), nil, 2026)); len(keys) != 0 {
		t.Fatalf("一致的型号/代号被报了缺口：%v", keys)
	}
	// 公开信息那条也要能用：LE2123 = lemonadep。
	values := honestPixel6Evidence()
	values["system.model"] = "LE2123"
	values["system.propertyModel"] = "LE2123"
	values["system.device"] = "lemonadep"
	values["system.propertyDevice"] = "lemonadep"
	if keys := modelCodenameGapKeys(scoreEvidenceAt(values, nil, 2026)); len(keys) != 0 {
		t.Fatalf("LE2123 + lemonadep 是匹配的，却报了缺口：%v", keys)
	}
}

func TestModelCodenameMismatchSilentForUnknownModels(t *testing.T) {
	// 表里没有这个型号 → 一个字都不许说。这条是整个设计的命门：
	// 把「我们没登记」当成「设备有问题」，就是 P1 那个错误的翻版。
	values := honestPixel6Evidence()
	values["system.model"] = "SM-A546B"
	values["system.propertyModel"] = "SM-A546B"
	values["system.device"] = "a54x"
	values["system.propertyDevice"] = "a54x"
	if keys := modelCodenameGapKeys(scoreEvidenceAt(values, nil, 2026)); len(keys) != 0 {
		t.Fatalf("未登记的型号被报了缺口：%v", keys)
	}
}

func TestModelCodenameMismatchSilentWhenOneSideIsMissing(t *testing.T) {
	cases := map[string]func(map[string]string){
		"代号为空":     func(v map[string]string) { v["system.device"] = "" },
		"型号为空":     func(v map[string]string) { v["system.model"] = "" },
		"代号是占位占位词": func(v map[string]string) { v["system.device"] = "unknown" },
	}
	for name, mutate := range cases {
		values := honestPixel6Evidence()
		values["system.model"] = "NE2213"
		values["system.propertyModel"] = "NE2213"
		values["system.device"] = "lemonadep"
		values["system.propertyDevice"] = "lemonadep"
		mutate(values)
		if keys := modelCodenameGapKeys(scoreEvidenceAt(values, nil, 2026)); len(keys) != 0 {
			t.Errorf("%s：不该报缺口，实际 %v", name, keys)
		}
	}
}

// 表本身要小、且每条都能说清来源：这条测试是给未来的自己看的——
// 加一条新条目就必须在这里承认它是什么档的证据。
func TestModelCodenameTableStaysSmallAndSourced(t *testing.T) {
	if len(modelCodenameExpectations) > 12 {
		t.Fatalf("表里有 %d 条，已经大到无法逐条复核；要么分批，要么换数据源",
			len(modelCodenameExpectations))
	}
	for model, family := range modelCodenameExpectations {
		if len(family.codenames) == 0 {
			t.Errorf("%q 没有代号集合", model)
		}
		if family.evidence != "verified" && family.evidence != "public" {
			t.Errorf("%q 的证据档 = %q，只能是 verified / public", model, family.evidence)
		}
	}
	// 至少一条要来自我们自己的设备，否则这张表全是二手信息。
	verified := 0
	for _, family := range modelCodenameExpectations {
		if family.evidence == "verified" {
			verified++
		}
	}
	if verified == 0 {
		t.Fatal("表里没有一条 verified：没有任何一条来自我们自己的真机")
	}
}
