package main

import "testing"

// 产品级代号：只有「product 是另一台已登记机型的代号」才扣分。
//
// 第一版把 board 也拉进来，MI 8 的 board=sdm845（SoC 名）与 device=dipper 被判成不同族，
// 于是诚实机多了一条缺口——golden 立刻红，说明这类「拿 SoC 名当代号」的错必须被守卫挡住。
func TestProductCodenameConflictFiresOnRegisteredForeignCodename(t *testing.T) {
	values := map[string]string{
		"system.device":  "lemonadep",
		"system.product": "oriole",
		"system.model":   "NE2213",
	}
	deduction := boardProductCodenameConflict(scoreFixture(values, nil))
	if deduction == nil {
		t.Fatal("product 写成另一台已登记机型的代号，没有判矛盾")
	}
	if deduction.Points != scoreBoardProductCodenamePoints {
		t.Fatalf("分值 = %d，想要 %d", deduction.Points, scoreBoardProductCodenamePoints)
	}
}

// 反向：product == device（Pixel / MI 8 的真实形状）→ 沉默。
func TestProductCodenameConflictSilentWhenEqual(t *testing.T) {
	for _, pair := range [][2]string{{"oriole", "oriole"}, {"dipper", "dipper"}} {
		values := map[string]string{"system.device": pair[0], "system.product": pair[1]}
		if deduction := boardProductCodenameConflict(scoreFixture(values, nil)); deduction != nil {
			t.Fatalf("%v 相等却报了矛盾：%+v", pair, deduction)
		}
	}
}

// 反向：未登记的 product 名（`lineage_dipper` 这类）→ 沉默。
// 没有登记就无法判断，报缺口只会制造噪音。
func TestProductCodenameConflictSilentForUnregisteredNames(t *testing.T) {
	values := map[string]string{"system.device": "dipper", "system.product": "lineage_dipper"}
	if deduction := boardProductCodenameConflict(scoreFixture(values, nil)); deduction != nil {
		t.Fatalf("未登记的 product 名被判成矛盾：%+v", deduction)
	}
}

// board 完全不参与：MI 8 的 board=sdm845 不该影响任何判定。
func TestBoardIsNotComparedAsACodename(t *testing.T) {
	values := map[string]string{
		"system.device":  "dipper",
		"system.product": "dipper",
		"system.board":   "sdm845",
	}
	score := scoreEvidenceAt(values, nil, 2026)
	for _, gap := range score.Undetermined {
		for _, key := range gap.Keys {
			if key == "system.board" {
				t.Fatalf("board 被当代号比了（诚实机会因此多一条噪音）：%+v", gap)
			}
		}
	}
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			if deduction.Code == scoreCodeBoardProductCodenameConflict {
				t.Fatalf("board 差异触发了扣分：%+v", deduction)
			}
		}
	}
}
