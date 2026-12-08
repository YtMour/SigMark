package main

import (
	"fmt"
	"sort"
	"strings"
)

// 反事实排行榜（counterfactual rank）：一份报告里，「把哪一行改成读不到」最划算。
//
// ## 为什么要在 counterfactual.go 之上再加一层
//
// counterfactualOf 回答的是「我指定的这几处改动会怎样」——它默认你已经知道该改哪里。
// 可红队真正的问题不是「改 X 会怎样」，而是「**这份报告里哪一处最值钱**」：他手里
// 只有一份报告，想知道先动哪里；蓝队问的是同一件事的反面，「哪条判据在这台机上是
// 承重的」。这个问题的形状是「对全部字段各试一次，再排序」，不是「试我点的这几处」。
//
// 所以这一层只做一件机械的事：把报告里每一行都当候选，逐个「改成读不到」，收集
// counterfactualOf 的差，排序。它不新增任何判定，也不读数据库——判定链只有
// scoreReportDocument 一处，两侧都走它，差才有意义。改判据时这个文件不该跟着改。
//
// ## 为什么候选改动是「改成读不到」，而不是「改成一个更像真的值」
//
// 「读不到」是唯一与具体设备无关的改动：它不需要先知道这台机该是什么型号，也不会
// 因为我们猜错型号而凭空引入新的矛盾（counterfactual.go 里那条实测就是猜型号猜出
// 反效果的例子：改对了 device，反而新增两条扣分）。它测的是「这条字段在判定里有没有
// 承重」，而这正是唯一能用同一把尺去量所有字段的问法。
//
// ## 三条纪律
//
// 1. **只读、纯函数**：不碰数据库、不写文件、不改入参。它是「如果」，不是「事实」。
// 2. **不自己判**：分数、跨档、扣分码全部来自 counterfactualOf，这里只做集合与排序。
// 3. **说清哪些行没算进去**：没影响的行不进 Rows（否则榜首会被大量「改了等于没改」
//    的行稀释），但必须在 Note 里交代试了几行、几行无影响——否则读者会把「没列出来」
//    读成「没试过」。

const (
	counterfactualRankSchema  = "sigmark-counterfactual-rank/1"
	counterfactualRankMaxRows = 40
)

// counterfactualRankRow 是一行的试算结果。字段刻意扁平，与 counterfactualResult 的
// 同名部分一一对应：前端要能把它直接贴到已有的反事实视图里，不需要第二套术语。
//
// ValueDelta 的符号是「试算 - 基准」，所以**负数 = 把这一行删掉之后分更低**。
// 这条符号很容易被读反：分低意味着更可疑，但「删掉它才更低」说明它原本是在抬分，
// 也就是保护项。Note 里必须用中文把这句话说全，光给数字一定会被读反。
type counterfactualRankRow struct {
	Key          string   `json:"key"`
	ValueDelta   int      `json:"valueDelta"`
	BandChanged  bool     `json:"bandChanged"`
	AddedCodes   []string `json:"addedCodes"`
	RemovedCodes []string `json:"removedCodes"`
}

type counterfactualRank struct {
	Schema    string                  `json:"schema"`
	ReportID  string                  `json:"reportId"`
	BaseValue *int                    `json:"baseValue"`
	BaseBand  string                  `json:"baseBand"`
	Rows      []counterfactualRankRow `json:"rows"`
	Note      string                  `json:"note"`
}

// counterfactualRankOf 是这一层的唯一入口：一份报告进，一张排行榜出。
//
// 基准分只算一次（scoreReportDocument），每行的试算各走一次 counterfactualOf。
// 后者内部也会重算基准——这份重复是故意的：宁可多算一次，也不要在这里手抄一份
// 「基准」再让两处口径各自漂移。判定链的口径必须只有一个来源。
func counterfactualRankOf(doc Report) counterfactualRank {
	base := scoreReportDocument(doc)
	rank := counterfactualRank{
		Schema:    counterfactualRankSchema,
		ReportID:  doc.RequestID,
		BaseValue: base.Value,
		BaseBand:  base.Band,
		Rows:      []counterfactualRankRow{},
	}

	keys, duplicates := counterfactualRankKeys(doc)
	affected := 0
	// 跨档那一栏要写出「A → B」，而契约里的行只有 BandChanged 一个布尔。
	// 试算档位只用于 Note 的人话，不进 JSON：多一个字段就多一处前端要维护的契约。
	trialBands := make(map[string]string, len(keys))

	for _, key := range keys {
		// 空串 = 改成读不到。用 counterfactualOverride 而不是自己改参数，
		// 是为了让「空串要同时把状态改成 UNAVAILABLE」这条已经写在 counterfactual.go
		// 里的规则继续只有一个实现。
		result := counterfactualOf(doc, []counterfactualOverride{{Key: key, Value: ""}})
		if !counterfactualRankRowMatters(result) {
			continue
		}
		affected++
		trialBands[key] = result.TrialBand
		rank.Rows = append(rank.Rows, counterfactualRankRow{
			Key:         key,
			ValueDelta:  result.ValueDelta,
			BandChanged: result.BandChanged,
			// counterfactualOf 保证这两个切片非 nil（JSON 里是 [] 不是 null），
			// 直接沿用，别在这里再造一个空切片把这条保证抹掉。
			AddedCodes:   result.AddedCodes,
			RemovedCodes: result.RemovedCodes,
		})
	}

	counterfactualRankSort(rank.Rows)
	rank.Rows = counterfactualRankLimit(rank.Rows)
	rank.Note = counterfactualRankNote(rank, len(keys), affected, duplicates, trialBands)
	return rank
}

// counterfactualRankKeys 列出「要试的行」，并返回被合并掉的重复行数。
//
// 去重是防御性的：submit 校验会拒掉重复的 group.key，但归档里有旧数据和手工导入的
// 合成批次。applyCounterfactualOverrides 命中第一行就 break，同一个键出现两次时
// 「改成读不到」只会生效一半——与其给出一个半真半假的行，不如按一次算，
// 并在 Note 里说清少算了几行。
//
// 这里排序不是为了好看：试算顺序不影响结果，但排好之后同分同档的两行在比较器里
// 才稳定，测试才能只钉「排序规则」这一条，而不是连遍历顺序一起钉死。
func counterfactualRankKeys(doc Report) ([]string, int) {
	seen := make(map[string]bool, len(doc.Parameters))
	keys := make([]string, 0, len(doc.Parameters))
	duplicates := 0
	for _, parameter := range doc.Parameters {
		key := parameter.Group + "." + parameter.Key
		if seen[key] {
			duplicates++
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys, duplicates
}

// counterfactualRankRowMatters 决定一行要不要进 Rows。
//
// 三条里任意一条成立就算「有影响」：分数动了、档位动了、扣分码换了。
// 第三条不能省——真实报告里确实存在「分数和档位都不动，但扣分码从 A 换成 B」的行，
// 那不是无影响，是影响被抵消了；把它当无影响过滤掉，等于向读者隐瞒一处判定依赖。
func counterfactualRankRowMatters(result counterfactualResult) bool {
	return result.ValueDelta != 0 ||
		result.BandChanged ||
		len(result.AddedCodes)+len(result.RemovedCodes) > 0
}

// counterfactualRankSort 是排行榜的全部语义，改它等于改产品口径：
//
//	跨档的排前面 → 分掉得多的排前面 → 再按 Key 字典序。
//
// 为什么跨档优先于分数：档位是结论（A/B/C/D），分数只用来排序。一行改动能把设备
// 从「一致」推进「可疑」，它比任何「掉 3 分但还在同一档」的行都重要，哪怕分数上
// 后者掉得更多。
//
// 为什么分低优先：ValueDelta 负数 = 删掉之后分更低 = 这一行原本在抬分。抬得最多的
// 那一条就是这台机上最承重的保护项，也是红队最想绕开、蓝队最该看的那一处。
func counterfactualRankSort(rows []counterfactualRankRow) {
	sort.SliceStable(rows, func(a, b int) bool {
		left, right := rows[a], rows[b]
		if left.BandChanged != right.BandChanged {
			return left.BandChanged
		}
		if left.ValueDelta != right.ValueDelta {
			return left.ValueDelta < right.ValueDelta
		}
		return left.Key < right.Key
	})
}

// counterfactualRankLimit 截断到上限。
//
// 单独成一个函数是为了能被直接测到：真实报告里不可能有 40 行以上「删掉就动判定」的
// 字段，靠造数据去覆盖这条截断只会造出一份谁都不信的假报告。上限本身是契约
// （响应体大小可控），所以它值得一条自己的断言。
func counterfactualRankLimit(rows []counterfactualRankRow) []counterfactualRankRow {
	if len(rows) <= counterfactualRankMaxRows {
		return rows
	}
	return rows[:counterfactualRankMaxRows]
}

// counterfactualRankNote 把「这张排行榜能说明什么」写进响应。
//
// 数字谁都会看，但符号会被读反、被过滤掉的行会被当成没试过。所以 Note 必须四件事
// 齐备：试了几行、几行有影响、榜首改的是什么、结论是什么。少任何一件，读者都得
// 自己反推，而反推出来的结论正好是 counterfactual.go 头部那三条纪律想拦住的东西。
func counterfactualRankNote(rank counterfactualRank, tried, affected, duplicates int, trialBands map[string]string) string {
	if tried == 0 {
		return "这份报告里没有任何参数行，没有可试的东西：排行榜为空。"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "把报告里 %d 行逐行各试一次「改成读不到」（每次只改一行，不是一次全改）：%d 行有影响，%d 行没影响。",
		tried, affected, tried-affected)
	b.WriteString("没影响的行不进 Rows——它改了等于没改，列出来只会把榜首往下压。")
	if duplicates > 0 {
		fmt.Fprintf(&b, "另有 %d 行是重复的 group.key，同一个键只试了一次。", duplicates)
	}
	if affected > len(rank.Rows) {
		fmt.Fprintf(&b, "有影响的 %d 行里只列了前 %d 行。", affected, len(rank.Rows))
	}
	if rank.BaseValue == nil {
		// 基准没有分数时 ValueDelta 恒为 0（counterfactualOf 只在两侧都有 Value 时做差）。
		// 不说这一句，读者会以为「分数全都没动」，而真相是这份报告根本没有分数可比。
		b.WriteString("基准判定本身没有分数（Value 为空），所以 ValueDelta 一律是 0，排序实际由「是否跨档」和扣分码的变化决定。")
	}

	if len(rank.Rows) == 0 {
		b.WriteString("结论：没有任何单点改动能移动分数、跨档或换掉扣分码——这份报告的结论不压在单独某一个字段上，或者两侧都判不出来。")
		return b.String()
	}

	top := rank.Rows[0]
	b.WriteString("榜首是 " + top.Key + "：")
	b.WriteString(counterfactualRankTopSentence(top, rank.BaseValue, rank.BaseBand, trialBands[top.Key]))
	return b.String()
}

// counterfactualRankTopSentence 只解释榜首那一行。
//
// 理由很实际：排行榜有 40 行，读者真正会照着动手的是第一行。给 40 行各配一句结论，
// 会变成 40 句套话，反而没有一句能被记住。
func counterfactualRankTopSentence(row counterfactualRankRow, baseValue *int, baseBand, trialBand string) string {
	var b strings.Builder
	b.WriteString("把它改成读不到之后，")
	switch {
	case baseValue == nil:
		b.WriteString("分数没得比（基准没有 Value）")
	case row.ValueDelta < 0:
		fmt.Fprintf(&b, "分从 %d 掉到 %d（%d）", *baseValue, *baseValue+row.ValueDelta, row.ValueDelta)
	case row.ValueDelta > 0:
		fmt.Fprintf(&b, "分从 %d 涨到 %d（+%d）", *baseValue, *baseValue+row.ValueDelta, row.ValueDelta)
	default:
		b.WriteString("分数没动")
	}
	if row.BandChanged {
		// 试算档位理论上可能为空（判定缺席时是 "?"，但别赌），兜一下，
		// 免得 Note 里出现「A → 」这种断句。
		if trialBand == "" {
			trialBand = bandUnknown
		}
		fmt.Fprintf(&b, "，判定跨档（%s → %s）", baseBand, trialBand)
	}
	if len(row.AddedCodes)+len(row.RemovedCodes) > 0 {
		fmt.Fprintf(&b, "，扣分码新增 %d 条、撤掉 %d 条", len(row.AddedCodes), len(row.RemovedCodes))
		if sample := counterfactualRankCodeSample(row); sample != "" {
			b.WriteString("（" + sample + "）")
		}
	}
	b.WriteString("。")
	b.WriteString(counterfactualRankConclusion(row))
	return b.String()
}

// counterfactualRankCodeSample 给 Note 里那一行扣分码做摘要：+ 是新增，- 是撤掉。
//
// 每侧最多列两条：Note 是给人读的一句话，不是扣分码清单——完整清单在 Rows 里，
// 想看全的人本来就该去看结构化字段。
func counterfactualRankCodeSample(row counterfactualRankRow) string {
	const perSide = 2
	parts := make([]string, 0, 2*perSide+1)
	for i, code := range row.AddedCodes {
		if i == perSide {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, "+"+code)
	}
	for i, code := range row.RemovedCodes {
		if i == perSide {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, "-"+code)
	}
	return strings.Join(parts, " ")
}

// counterfactualRankConclusion 是榜首的结论句，也是整个排行榜存在的理由。
//
// 符号方向必须在这里讲清，因为它是全篇最容易被读反的一处：ValueDelta 为负 = 删掉
// 之后分更低 = 这一行原本在抬分，也就是**保护项**。「删掉它反而更低分」听起来像
// 矛盾，其实只是说明这条字段的职责是给对照提供依据，不是扣分。
func counterfactualRankConclusion(row counterfactualRankRow) string {
	switch {
	case row.ValueDelta < 0 && row.BandChanged:
		return "结论：删掉它反而掉档，说明它现在是在保护这台机——它不是给谁加分，而是少了它就有一条判据失去对照，扣得更狠。"
	case row.ValueDelta < 0:
		return "结论：删掉它分更低，说明它现在是在抬这台机（保护项，不是扣分项）；想靠少交这一项藏起来，方向是反的。"
	case row.ValueDelta > 0 && row.BandChanged:
		return "结论：删掉它反而跨档变好，说明它就是这台机被判重的直接原因——扣分链上最贵的一环。"
	case row.ValueDelta > 0:
		return "结论：删掉它分更高，说明现状下它正压着判定：这一行是扣分链上的一环，去掉它就能少挨一份。"
	case row.BandChanged:
		return "结论：分数没动但跨档——它动的不是加权分，是判定闸门（覆盖率、决定性、闸门类判据）。"
	default:
		return "结论：分数与档位都没动，变的只是扣分码的组合：它决定的是一条扣分该记在谁头上，不是要不要扣。"
	}
}
