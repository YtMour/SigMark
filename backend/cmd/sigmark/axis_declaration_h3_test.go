package main

// H3：同一颗芯片被扣两次。
//
// FOREIGN_PROFILE（30 分）说「实测画像等于另一颗已登记 SoC」，SOC_FREQ_TABLE_MISMATCH
// （12 分）说「内核频率表是另一颗 SoC 的阶梯」。71 份归档语料里有 16 份两条同时出现，
// 而两条指向的是**同一颗** gs101：那不是两个谎言，是一个事实被记了两行账（R2）。
//
// 这一组测试钉三件事，缺一条这个修法就退化成「一刀切」：
//
//  1. FOREIGN_PROFILE 必须说出它指认的是**哪颗**芯片（旧文案「另一颗已登记 SoC」既没法
//     给运维定位，也没法拿来做「是不是同一颗」的比较）；
//  2. 频率表的 owner 与它相同时，12 分并进 30 分那一条，文档里只剩一行账；
//  3. owner 是第三颗芯片、owner 认不出、`cpu.cpufreqTable` 缺失时，两条都留——「认不出」
//     不许被读成「同一颗」。

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// h3ForeignProfileScore 是「实测画像 = gs101、声明却是别人」的最小形状。
//
// 声明用 sm8550：它在 socProfiles 里是一颗**登记过的芯片**，但在 socFreqTables 里没有
// 实测阶梯——这正是 16 份语料里那份伪装的形状（声明一颗没有阶梯的芯片，内核却带着
// gs101 的阶梯），也是唯一能同时点亮两条判据、又不让它们互相抵消的形状。
//
// 阶梯用 disguisedPixelLadder（三簇完整）：socFreqLadderOwner 要求覆盖登记表的**每一簇**
// 才肯指认，两簇的 gs101Table 会被判成「没人认领」，那条判据就退化成缺口而不是 12 分。
func h3DeclaredWithoutLadder(values map[string]string) map[string]string {
	out := map[string]string{
		"system.socModel":  "sm8550",
		"cpu.cpuCapacity":  "160/498/1024",       // gs101 的算力画像
		"memory.cmaTotal":  "652 MiB",            // gs101 的 CMA 预留
		"cpu.cpufreqTable": disguisedPixelLadder, // gs101 的内核阶梯（三簇完整）
	}
	for key, value := range values {
		out[key] = value
	}
	return out
}

// ── 1. 指认哪颗芯片 ─────────────────────────────────────────────────────────

// 旧文案是「与另一颗已登记 SoC 的画像值一致」：真话，但没有信息量。运维拿到这条扣分
// 只能知道「撞上了别人」，不能知道撞上了谁；而「是不是同一颗」这个问题（R2 的全部
// 前提）在这种句子上根本无法提出。
func TestH3ForeignProfileNamesTheChipItIdentified(t *testing.T) {
	score := scoreDevice(h3DeclaredWithoutLadder(nil), nil)
	found := scoreDeductionsByCode(scoreAxisByCode(t, score, axisDeclaration), "FOREIGN_PROFILE")
	if len(found) != 1 {
		t.Fatalf("FOREIGN_PROFILE = %+v, want exactly one", found)
	}
	detail := found[0].Detail
	if !strings.Contains(detail, "gs101") {
		t.Fatalf("detail %q 没有说出它指认的是哪颗芯片：运维拿到 30 分却不知道撞上了谁，"+
			"R2 的「同一颗吗」也就无从问起", detail)
	}
	if strings.Contains(detail, "另一颗已登记 SoC") {
		t.Fatalf("detail %q 还是旧文案：能指认就必须指认", detail)
	}
	if !strings.Contains(detail, "Tensor G1") {
		t.Errorf("detail %q 少了市场名：gs101 是登记键，Tensor G1 才是人能认出来的名字", detail)
	}
}

// foreignProfileChip 是上一条的判据本体。它必须会**沉默**：认不出、或两条通道各指
// 一颗时返回 ""，而不是挑一颗——挑错的方向是把一条独立的谎言藏起来。
func TestH3ForeignProfileChipRefusesToGuess(t *testing.T) {
	label := func(basis []string, rows map[string]string) profileLabel {
		out := profileLabel{Code: "hardware_declaration_conflict", State: "hit", Basis: basis}
		for key, value := range rows {
			out.Evidence = append(out.Evidence, profileEvidence{Key: key, Status: "AVAILABLE", Value: value})
		}
		return out
	}
	// (1) 两条通道都指向 gs101 → 说出 gs101。
	named := label([]string{"foreign_profile:cpu.cpuCapacity", "foreign_profile:memory.cmaTotal"},
		map[string]string{"cpu.cpuCapacity": "160/498/1024", "memory.cmaTotal": "652 MiB"})
	if got := foreignProfileChip(named); got != "gs101" {
		t.Errorf("chip = %q, want gs101", got)
	}
	// (2) 值不在任何登记画像里 → 认不出，不许猜。
	unknown := label([]string{"foreign_profile:cpu.cpuCapacity"},
		map[string]string{"cpu.cpuCapacity": "999/999/999"})
	if got := foreignProfileChip(unknown); got != "" {
		t.Errorf("chip = %q, want \"\": 这个值不属于任何登记 SoC", got)
	}
	// (3) 通道名不认识（basis 前缀允许任意 group.key）→ 它没有比较过任何芯片。
	mystery := label([]string{"foreign_profile:cpu.mystery"}, map[string]string{"cpu.mystery": "x"})
	if got := foreignProfileChip(mystery); got != "" {
		t.Errorf("chip = %q, want \"\": 不认识的通道没有指认任何人", got)
	}
	// (4) 声明侧就是 gs101 时不许把它自己认成「别人」：与 foreignProfile 一样跳过声明者。
	own := label([]string{"foreign_profile:cpu.cpuCapacity"},
		map[string]string{"system.socModel": "gs101", "cpu.cpuCapacity": "160/498/1024"})
	if got := foreignProfileChip(own); got != "" {
		t.Errorf("chip = %q, want \"\": 声明者自己不能算「另一颗」", got)
	}
	// (5) 核集在两颗登记芯片之间共享（sdm845 / sdm710 都报 {0x802,0x803}）→ 认不出。
	shared := label([]string{"foreign_profile:cpu.cpuParts"},
		map[string]string{"cpu.cpuParts": "0x41:0x802×2 / 0x41:0x803×6"})
	if got := foreignProfileChip(shared); got != "" {
		t.Errorf("chip = %q, want \"\": 共享核集不能指认任何一颗", got)
	}
	// (6) 核集唯一时它必须能指认（否则反向 MIDR 那一路的 30 分永远说不出芯片）。
	partsOnly := label([]string{"foreign_profile:cpu.cpuParts"},
		map[string]string{"cpu.cpuParts": "0x41:0xd4e×1 / 0x41:0xd4d×2 / 0x41:0xd46×5"})
	if got := foreignProfileChip(partsOnly); got != "mt6985" {
		t.Errorf("chip = %q, want mt6985", got)
	}
	// (7) 两条通道各指一颗芯片 → 认不出。挑一颗就是把另一条事实藏起来。
	twoChips := label([]string{"foreign_profile:cpu.cpuCapacity", "foreign_profile:cpu.cpuParts"},
		map[string]string{
			"cpu.cpuCapacity": "160/498/1024",
			"cpu.cpuParts":    "0x41:0xd4e×1 / 0x41:0xd4d×2 / 0x41:0xd46×5",
		})
	if got := foreignProfileChip(twoChips); got != "" {
		t.Errorf("chip = %q, want \"\": 两条通道指向两颗芯片时不能替报告挑一颗", got)
	}
}

// ── 2. 同一颗：12 分并进 30 分 ──────────────────────────────────────────────

// 这是 H3 的正例：画像命中 gs101，内核阶梯也是 gs101。一个事实，一行账。
func TestH3SameChipIsChargedOnceAndTheLadderIsFoldedIn(t *testing.T) {
	score := scoreDevice(h3DeclaredWithoutLadder(nil), nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)

	foreign := scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")
	if len(foreign) != 1 {
		t.Fatalf("FOREIGN_PROFILE = %+v, want exactly one", foreign)
	}
	if got := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH"); len(got) != 0 {
		t.Fatalf("同一颗芯片被扣了两次：%+v", got)
	}
	// 合并的方向是「并进前者」，不是「把 12 分改成 0 分再留一行」：频率表这一行必须从
	// 台账里消失，它的证据行与结论要出现在 30 分那一条上。
	if foreign[0].Points != declarationHardwarePoints {
		t.Errorf("points = %d, want %d: 30 分是这条发现的价，不因合并而变",
			foreign[0].Points, declarationHardwarePoints)
	}
	if !containsString(foreign[0].Keys, "cpu.cpufreqTable") {
		t.Errorf("keys = %v, want cpu.cpufreqTable: 合并后这条扣分必须仍然指得出频率表那一行",
			foreign[0].Keys)
	}
	for _, want := range []string{"cpu.cpufreqTable", "gs101", "只计一次"} {
		if !strings.Contains(foreign[0].Detail, want) {
			t.Errorf("detail %q 少了 %q：合并要留下痕迹，否则读者以为频率表根本没查", foreign[0].Detail, want)
		}
	}
	// 声明轴 30 + 0 = 30 → 70 分。旧的 30 + 12 = 42 → 58 分。
	if got := axisScoreOf(t, declaration); got != 70 {
		t.Errorf("declaration axis = %d, want 70 (100 − 30)", got)
	}
	// 压档只能是那一条，理由必须与扣分明细同源（读一条、改一处）。
	if len(score.Caps) != 1 || score.Caps[0].Code != "DECISIVE_FOREIGN_PROFILE" {
		t.Fatalf("caps = %+v, want exactly [DECISIVE_FOREIGN_PROFILE]", score.Caps)
	}
	if score.Caps[0].Reason != foreign[0].Detail {
		t.Errorf("cap reason 与 deduction detail 分叉：\n  reason  %q\n  detail  %q",
			score.Caps[0].Reason, foreign[0].Detail)
	}
}

// 同一颗的第二种形状：声明的 SoC **有**登记阶梯（sdm845），而内核带的是 gs101 的。
// 两条判据走的是 socFreqComparison 的另一支（低端比对），合并条件必须与上一支一致——
// 「同一颗」不该取决于声明的那颗有没有被测过阶梯。
func TestH3SameChipIsAbsorbedOnEitherComparisonBranch(t *testing.T) {
	score := scoreDevice(h3DeclaredWithoutLadder(map[string]string{
		"system.socModel": "sdm845",
	}), nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if got := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH"); len(got) != 0 {
		t.Fatalf("同一颗芯片被扣了两次（登记阶梯那一支）：%+v", got)
	}
	foreign := scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")
	if len(foreign) != 1 {
		t.Fatalf("foreign = %+v, want one", foreign)
	}
	if !strings.Contains(foreign[0].Detail, "只计一次") || !containsString(foreign[0].Keys, "cpu.cpufreqTable") {
		t.Fatalf("合并没留下痕迹：detail=%q keys=%v", foreign[0].Detail, foreign[0].Keys)
	}
}

// ── 3. 第三颗芯片：两条都留 ────────────────────────────────────────────────

// 画像说 gs101、内核阶梯说 sdm845、声明的又是第三颗。这是两个不同的谎言，
// 合成一条就等于把其中一个从报告里抹掉。
func TestH3ThirdChipKeepsBothDeductions(t *testing.T) {
	score := scoreDevice(h3DeclaredWithoutLadder(map[string]string{
		"cpu.cpufreqTable": sdm845Table,
	}), nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)

	foreign := scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")
	ladder := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH")
	if len(foreign) != 1 || len(ladder) != 1 {
		t.Fatalf("foreign = %+v, ladder = %+v；两条都必须留：gs101 的画像 + sdm845 的阶梯是两件事",
			foreign, ladder)
	}
	if ladder[0].Points != socFreqMismatchPoints {
		t.Errorf("ladder points = %d, want %d: 第三颗芯片时它是一条独立的账",
			ladder[0].Points, socFreqMismatchPoints)
	}
	if containsString(foreign[0].Keys, "cpu.cpufreqTable") {
		t.Errorf("foreign keys = %v：不许把另一颗芯片的阶梯挂到这条画像扣分上", foreign[0].Keys)
	}
	if strings.Contains(foreign[0].Detail, "只计一次") {
		t.Errorf("foreign detail %q：这里没有合并", foreign[0].Detail)
	}
	if got := axisScoreOf(t, declaration); got != 100-declarationHardwarePoints-socFreqMismatchPoints {
		t.Errorf("declaration axis = %d, want %d", got, 100-declarationHardwarePoints-socFreqMismatchPoints)
	}
}

// ── 4. 认不出 / 没采集：保持现状 ───────────────────────────────────────────

// owner 认不出时不许当成「同一颗」：一条不属于任何登记 SoC 的阶梯，与「就是那颗」
// 是相反的两件事。12 分照收。
func TestH3UnrecognisedLadderOwnerIsNotTreatedAsTheSameChip(t *testing.T) {
	const noRegisteredOwner = "111111/222222/333333/444444..3333333;" +
		"444444/555555/666666/777777..6666666"
	score := scoreDevice(h3DeclaredWithoutLadder(map[string]string{
		"system.socModel":  "sdm845", // 登记过的芯片：这条判据才会真的判一次
		"cpu.cpufreqTable": noRegisteredOwner,
	}), nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)

	if got := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH"); len(got) != 1 {
		t.Fatalf("ladder = %+v：owner 认不出时它必须保持原来的 12 分", got)
	}
	if ladder := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH"); len(ladder) == 1 &&
		ladder[0].Points != socFreqMismatchPoints {
		t.Errorf("points = %d, want %d", ladder[0].Points, socFreqMismatchPoints)
	}
	if got := scoreDeductionsByCode(declaration, "FOREIGN_PROFILE"); len(got) != 1 {
		t.Fatalf("foreign = %+v, want one", got)
	}
}

// 字段集比这条通道旧时，`cpu.cpufreqTable` 一行都没有：那是「没问过」，不是「同一颗」，
// 也不是缺口。画像照扣 30 分，频率表一个字都不说。
func TestH3MissingLadderRowStaysSilent(t *testing.T) {
	values := h3DeclaredWithoutLadder(nil)
	delete(values, "cpu.cpufreqTable")
	score := scoreDevice(values, nil)
	declaration := scoreAxisByCode(t, score, axisDeclaration)

	if got := scoreDeductionsByCode(declaration, "SOC_FREQ_TABLE_MISMATCH"); len(got) != 0 {
		t.Fatalf("没有这条通道却扣了分：%+v", got)
	}
	for _, gap := range score.Undetermined {
		if containsString(gap.Keys, "cpu.cpufreqTable") {
			t.Fatalf("行不在档却报了缺口：%+v", gap)
		}
	}
	foreign := scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")
	if len(foreign) != 1 {
		t.Fatalf("foreign = %+v, want one", foreign)
	}
	if strings.Contains(foreign[0].Detail, "只计一次") {
		t.Errorf("detail %q：没有频率表这一行，就没有可合并的东西", foreign[0].Detail)
	}
	if containsString(foreign[0].Keys, "cpu.cpufreqTable") {
		t.Errorf("keys = %v：不许凭空引用一行不存在的证据", foreign[0].Keys)
	}
}

// ── 5. 语料护栏：16 份不许再出现「两条同时计分」 ────────────────────────────

// 快照是 75 份真实归档报告。这条守卫不读实现，只读**产出**：任何一份报告里，
// FOREIGN_PROFILE 指认的芯片与频率表 owner 相同时，声明轴都不许同时带
// SOC_FREQ_TABLE_MISMATCH。改回旧行为时它会在那 16 份上变红。
//
// 同时要求「语料里确实存在这种相撞」：如果哪天登记表或语料让相撞数为 0，这条守卫
// 就没在看任何东西，必须当场知道（否则它会永远绿着）。
func TestH3CorpusNeverChargesOneChipTwice(t *testing.T) {
	raw, err := os.ReadFile("../../var/report-bodies.json")
	if err != nil {
		t.Skip("没有 report-bodies.json 快照，跳过真实语料这一条")
	}
	var rows []replayRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("解析快照：%v", err)
	}
	if len(rows) == 0 {
		t.Fatal("快照里没有任何报告：空输入不能当作「零变化」")
	}
	collisions := 0
	remaining := []string{}
	for _, row := range rows {
		var doc Report
		if err := json.Unmarshal(row.Body, &doc); err != nil {
			t.Fatalf("%s: %v", row.ID, err)
		}
		label := hardwareFactsLabel(signalFieldsOf(doc.Parameters).row)
		// 相撞 = 画像指认的芯片与频率表 owner 是同一颗，**且频率表这一条真的产出了矛盾判定**
		// （不是缺口、不是一致）。这三个条件都是从产出侧算出来的，不调用被测量的那个
		// 合并函数——否则「把合并关掉」会让相撞数一起变成 0，守卫反而绿着。
		status, value := socFreqRow(doc.Parameters)
		socID, _, known := declaredSoc(parameterValues(doc.Parameters))
		compared, agree := false, false
		if status == "AVAILABLE" && value != "" && known {
			compared, agree, _ = socFreqComparison(socID, value)
		}
		chip := foreignProfileChip(label)
		sameChip := status == "AVAILABLE" && value != "" && known && compared && !agree &&
			chip != "" && socFreqLadderOwner(value) == chip
		if sameChip {
			collisions++
		}
		score := scoreReportDocument(doc)
		hasForeign := len(scoreDeductionsByCode(scoreAxisByCode(t, score, axisDeclaration), "FOREIGN_PROFILE")) > 0
		hasLadder := len(scoreDeductionsByCode(scoreAxisByCode(t, score, axisDeclaration), "SOC_FREQ_TABLE_MISMATCH")) > 0
		if sameChip && hasForeign && hasLadder {
			remaining = append(remaining, row.ID)
		}
	}
	// 台账记的语料事实：75 份里有 16 份是这种相撞形状。这个数字不是装饰——它是这条守卫
	// 「有没有在看东西」的证明。换语料时先核对它，再改这里。
	const corpusCollisions = 16
	if collisions != corpusCollisions {
		t.Fatalf("语料里「画像与阶梯指向同一颗芯片」的报告 = %d 份，台账记的是 %d 份："+
			"要么语料换了，要么 foreignProfileChip / socFreqLadderOwner 认不出芯片了", collisions, corpusCollisions)
	}
	if len(remaining) > 0 {
		t.Fatalf("%d 份报告仍然把同一颗芯片扣了两次：%v\n"+
			"（语料里这种形状共 %d 份）", len(remaining), remaining, collisions)
	}
	t.Logf("语料 %d 份：同一颗芯片相撞 %d 份，全部只计一次", len(rows), collisions)
}
