package main

import (
	"strings"
	"testing"
)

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

// H16：一批 override 里只要有一行的值被丢弃，说明就必须**先**说丢弃、**后**说变化。
//
// 顺序不是排版偏好：这句话是面板上的第一段文本，读者通常在第一个句号处就形成结论。
// 旧行为把「改这一处不影响任何扣分与缺口：这条字段没有判据在用它」放在最前，把真正的
// 理由（值在判定入口被丢弃）放在「另外，」之后——一份内核被换掉的报告，先被印成了
// 「这条字段没人用」。
//
// 两种伴随改动都要钉：真的改了判定（说明后面还得把变化说清），以及什么都没动
// （这正是 H16 的现场——旧顺序在那儿印出来的就是上面那句假话）。
func TestCounterfactualPartialDiscardSpeaksBeforeChange(t *testing.T) {
	trial, ok := blindspotTrialValue("cpu.cpuParts", "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2")
	if !ok {
		t.Fatal("cpu.cpuParts 给不出同族试算值，这条测试的前提没了")
	}
	for _, tc := range []struct {
		name      string
		companion counterfactualOverride
		residual  string
	}{
		{"伴随改动没有改变判定", counterfactualOverride{Key: "system.bootCount", Value: "99"},
			"没被丢弃的那几处改动没有改变扣分与缺口"},
		{"伴随改动改变了判定", counterfactualOverride{Key: "system.device", Value: "raven"},
			"没被丢弃的那几处改动新增了扣分"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := counterfactualOf(projectedProbeDoc(), []counterfactualOverride{
				{Key: "cpu.cpuParts", Value: trial}, tc.companion,
			})
			note := result.Note
			// 锚点用整句而不是「被丢弃」三个字：后文的「没被丢弃的那几处改动」里也含这三个字，
			// 拿它当锚点会让顺序断言永远成立——守卫空转，红不了。
			discard := strings.Index(note, "的值在判定之前就被丢弃了")
			change := strings.Index(note, "另外")
			if discard < 0 || change < 0 {
				t.Fatalf("两件事没都说到（discard=%d change=%d）：%q", discard, change, note)
			}
			// 变化那一段永远跟在「另外，」后面；丢弃说明必须先于它。
			if discard > change {
				t.Fatalf("降级说明排在变化之后：读者先在第一个句号处读到结论：%q", note)
			}
			if residual := strings.Index(note, tc.residual); residual < 0 || residual < change {
				t.Fatalf("变化那一段没把判定说清（缺 %q）：%q", tc.residual, note)
			}
			// 交集非空时，「没有判据在用它」一句都不许出现——包括它的否定式引用，
			// 否则下一次有人删掉否定词，屏幕上就悄悄变回了旧话。
			if strings.Contains(note, "没有判据在用它") || strings.Contains(note, "或两侧都判不出来") {
				t.Fatalf("有值被丢弃却仍在说「没有判据」：%q", note)
			}
		})
	}
}

// 全部 applied 都被降级：不许出现「没有判据在用它」这半句，也不许出现「不影响任何扣分
// 与缺口」——那一批里没有任何一行真的被判定看过，没反应证明不了「没人用它」。
func TestCounterfactualAllDiscardedNeverSaysNoCriterion(t *testing.T) {
	trial, ok := blindspotTrialValue("cpu.cpuParts", "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2")
	if !ok {
		t.Fatal("cpu.cpuParts 给不出同族试算值，这条测试的前提没了")
	}
	result := counterfactualOf(projectedProbeDoc(), []counterfactualOverride{{Key: "cpu.cpuParts", Value: trial}})
	if len(result.Applied) != 1 || len(result.Downgraded) != len(result.Applied) {
		t.Fatalf("前提没了：applied=%v downgraded=%v", result.Applied, result.Downgraded)
	}
	note := result.Note
	for _, banned := range []string{"没有判据在用它", "或两侧都判不出来", "不影响任何扣分与缺口"} {
		if strings.Contains(note, banned) {
			t.Fatalf("全降级却出现 %q：%q", banned, note)
		}
	}
	// 但还是必须说清是哪一行、为什么丢——换一种说法不等于把话吞掉。
	for _, want := range []string{"被丢弃", "/proc/cpuinfo"} {
		if !strings.Contains(note, want) {
			t.Fatalf("全降级没点名丢弃的字段与原因（缺 %q）：%q", want, note)
		}
	}
}

// 没有任何一行被降级时，那句结论必须留着：这一修只限制「有降级」的场合，
// 不能顺手把真盲区一起藏起来（那就从「说假话」变成了「不说话」）。
func TestCounterfactualWithoutDiscardKeepsNoCriterionConclusion(t *testing.T) {
	result := counterfactualOf(primeProbeDoc(), []counterfactualOverride{
		{Key: "system.bootCount", Value: "99"},
	})
	if len(result.Downgraded) != 0 || len(result.Applied) != 1 {
		t.Fatalf("前提没了：applied=%v downgraded=%v", result.Applied, result.Downgraded)
	}
	if len(result.AddedCodes)+len(result.RemovedCodes) != 0 || result.BandChanged {
		t.Fatalf("这条字段的试算不该动判定，换 fixture 前先确认这一点：%+v", result)
	}
	if !strings.Contains(result.Note, "没有判据在用它") {
		t.Fatalf("真没影响时反而不敢下结论：%q", result.Note)
	}
}
