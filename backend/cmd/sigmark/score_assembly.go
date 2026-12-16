package main

import (
	"math"
	"sort"
)

// 判定的「组装」阶段：从三条轴算出来，到最终 deviceScore 交出去，中间发生的事。
//
// ## 为什么从 score.go 拆出来
//
// `buildDeviceScoreGated` 曾经是 230 行的单个函数（2026-12-09 量出来的）。
// 它内部其实是**六个互不相同的阶段**：跑轴 → 附证据与定序 → 加权与覆盖率 →
// 判定是否可决 → 两条早退闸门 → 出分后的档位守卫（R11 / R10 扩展 / R5）。
//
// 混在一起的具体代价：R8 / R10 / R11 / R5 这几条规则互相依赖（R10 扩展要知道
// 「有没有决定性 cap」，R11 只在 band 仍为 A 时才有意义），读一段无法判断另一段是否
// 已经改过 `out`。拆开之后每个阶段的**输入输出写进了签名**，顺序也就在签名里。
//
// 顺序是契约不是风格：这六个阶段必须按下面 `buildDeviceScoreGated` 里的调用顺序执行，
// 换一个位置 R11 就会在 cap 生效之前跑，A 档被错误保留。

// scoreAssembleAxes 跑三条轴，并把扣分与缺口挂到 out 上。
func scoreAssembleAxes(out *deviceScore, parameters []Parameter, labels []profileLabel, capturedAt int64, gate scoreGate) {
	declaration, declarationCaps, declarationUndetermined := declarationAxis(labels, parameters, gate)
	behavior, behaviorCaps, behaviorUndetermined := behaviorAxis(labels, parameters, gate)
	usage, usageUndetermined := usageAxis(parameters, capturedAt, virtualEvidenceConfirmed(labels, parameters, gate))
	out.Axes = []scoreAxis{declaration, behavior, usage}
	out.Caps = append(append(out.Caps, declarationCaps...), behaviorCaps...)
	out.Undetermined = append(append(out.Undetermined, declarationUndetermined...), behaviorUndetermined...)
	out.Undetermined = append(out.Undetermined, usageUndetermined...)
	out.Decisive = len(out.Caps) > 0
}

// scoreAttachEvidenceAndOrder 附上证据档位与真伪轴，并把三份列表定序。
//
// 定序在这里而不是最后：`orderScoreAxes` / `orderScoreUndetermined` 的结果会被后面的
// 覆盖率与档位判断读取（轴顺序影响 `axisBlind` 取哪一个），所以它必须早于那些阶段。
func scoreAttachEvidenceAndOrder(out *deviceScore, parameters []Parameter, gate scoreGate) {
	// One extraction, two consumers: the tier, the note and the conflict rule all read the
	// same evidence, so the report cannot say "verified" in one place and "nothing was
	// submitted" in another.
	attestation := attestationEvidence(parameters)
	out.EvidenceTier, out.EvidenceTierLabel = evidenceTier(parameters)
	out.EvidenceTierNote = attestation.Detail
	// G2 的打分侧口径：链 Absent/Unbound 而内核侧事实正落在降级形状上时，档位注记里
	// 跟着同一句话——否则读者看见 tier=SELF_REPORTED 加一份核集全 agree 的报告，
	// 会读成「内核侧也背书了」。同源口径在 kernelTrustDemotion（S 板侧）。
	out.EvidenceTierNote += kernelTrustMirrorNote(attestation, parameters)
	out.AttestationState = attestation.State
	// 真伪轴与证据层级并列、也与 band 并列：同一份参数的第二遍阅读，只产出结论，不产出分数。
	// 它在这里（而不是在 R8/R10 的早退分支之后）计算，因为那些分支会直接 return：
	// 一份被闸门拦下、没有结论的报告，仍然应该能说清「这里没有矛盾，只是没证据」。
	out.Authenticity = authenticityAxis(parameters, gate)
	// Order is part of the contract, not cosmetics: two captures of the same device must
	// produce byte-identical documents, otherwise a golden diff cannot tell "the device
	// changed" from "the map iteration order changed".
	orderScoreAxes(out.Axes)
	orderScoreUndetermined(out.Undetermined)
	// Caps keep the order they were produced in — the decisive reasons read as a
	// sequence — but are sorted by code so two captures of the same device cannot
	// differ only because a map was walked differently.
	sort.SliceStable(out.Caps, func(a, b int) bool { return out.Caps[a].Code < out.Caps[b].Code })
}

// scoreWeightedAndCoverage 算加权分与覆盖率（R7 的入口）。
//
// R7：只有覆盖率够的轴进入加权平均，否则一条几乎没读到的轴会用它的 100 分冲淡真实发现。
// 唯一例外是**带扣分的轴**——记下来的矛盾是事实，不因为它兄弟通道答得少就作废。
// 覆盖率本身仍按三轴加权，因为它回答的是「这幅画有多少是可判定的」。
func scoreWeightedAndCoverage(out *deviceScore) (float64, float64) {
	weighted, weights := 0.0, 0.0
	coverageSum, coverageWeights := 0.0, 0.0
	for _, axis := range out.Axes {
		coverageSum += float64(axis.Weight) * axis.Coverage
		coverageWeights += float64(axis.Weight)
		if axis.Score == nil {
			continue
		}
		if axis.Coverage >= scoreCoverageFloor || len(axis.Deductions) > 0 {
			weighted += float64(axis.Weight) * float64(*axis.Score)
			weights += float64(axis.Weight)
		}
	}
	out.Coverage = roundScore(divide(coverageSum, coverageWeights))
	return weighted, weights
}

// scoreBlindness 找出「读了零、也没发现任何东西」的轴（R10 的入口）。
//
// "Blind" means read nothing *and found nothing*: an axis that recorded a deduction is
// not blind, it is thin, and R7 already keeps its finding in play.
//
// 返回 (第一个盲轴代号, 声明轴是否盲)。声明轴单独返回，因为它有两种强度：
// 盲的声明轴**不给分数**（它占 40% 权重，是回答「这台设备有没有对自己说实话」的那条轴，
// 把另外两条干净的轴平均上去，就是把一幅没人看过的画变成「100 / A」）；
// 盲的行为/使用轴只禁止最高档，因为在那里扣分可能正是本次报告的**唯一发现**。
func scoreBlindness(out *deviceScore) (string, bool) {
	axisBlind := ""
	for _, axis := range out.Axes {
		if axis.Coverage < scoreCoverageFloor && len(axis.Deductions) == 0 {
			axisBlind = axis.Code
			break
		}
	}
	declarationBlind := false
	for _, axis := range out.Axes {
		if axis.Code == axisDeclaration && axis.Coverage < scoreCoverageFloor && len(axis.Deductions) == 0 {
			declarationBlind = true
		}
	}
	return axisBlind, declarationBlind
}

// scoreUndecidedCodes 产出「为什么没有结论」的原因码。
//
// 每一个码都用**下面分支真正用的条件**，所以「界面说没有结论」与「后端说为什么」不可能
// 互相矛盾。顺序固定为常量表的顺序（字段集 → 覆盖 → 权重 → 声明盲），
// 两份同样的报告一定给出同样的序列，前端不需要自己排序。
func scoreUndecidedCodes(out *deviceScore, gate scoreGate, weights float64, declarationBlind bool) []string {
	undecided := []string{}
	if gate.verdictWithheld() {
		undecided = append(undecided, scoreUndecidedFieldSetTooOld)
	}
	if gate.environmentUnknown() {
		undecided = append(undecided, scoreUndecidedFieldSetNoEnvironment)
	}
	if out.Coverage < scoreCoverageFloor {
		undecided = append(undecided, scoreUndecidedCoverageBelowFloor)
	}
	if weights == 0 {
		undecided = append(undecided, scoreUndecidedWeightsAllZero)
	}
	if declarationBlind && !out.Decisive {
		undecided = append(undecided, scoreUndecidedDeclarationBlind)
	}
	return undecided
}

// scoreWithholdsVerdict 回答「这条报告能不能给结论」，并给出对应的 band。
//
// 两种强度分开写，因为丢掉的不是同一样东西：
//   - 字段集闸门（fs < 24）压过一切，连 R5 都压过——那时连「有没有那条能下结论的通道」
//     都不确定，cap 只是证据，不是结论；
//   - 覆盖率/权重/声明盲三条：在这三条成立时，R5 仍然生效（决定性命中是**不需要覆盖率**
//     也能成立的事实：一个自称模拟器的构建号就是模拟器）。
func scoreWithholdsVerdict(gate scoreGate, out *deviceScore, weights float64, declarationBlind bool) bool {
	if gate.verdictWithheld() {
		out.Band = bandUnknown
		out.BandLabel = scoreBandLabels[bandUnknown]
		out.CoverageLabel = scoreCoverageLabel(out.Coverage)
		for i := range out.Axes {
			out.Axes[i].Score = nil
		}
		return true
	}
	if out.Coverage < scoreCoverageFloor || weights == 0 || (declarationBlind && !out.Decisive) {
		out.Band = bandUnknown
		out.BandLabel = scoreBandLabels[bandUnknown]
		out.CoverageLabel = scoreCoverageLabel(out.Coverage)
		for i := range out.Axes {
			out.Axes[i].Score = nil
		}
		// R5 applies here too. A decisive hit is proof that does not need coverage to
		// be true: a build that names itself an emulator is an emulator whether or not
		// the declaration axis was readable. Withholding the number is correct, but the
		// band is not a number — it is the conclusion, and the conclusion is D. Leaving
		// it as "?" published a document that said decisive=true, caps=[...], band="?"
		// at the same time, and the console rendered "已直接压到 D" next to
		// "数据不足，未给分".
		if out.Decisive {
			out.Band = bandD
			out.BandLabel = scoreBandLabels[bandD]
		}
		return true
	}
	return false
}

// scoreApplyBandGuards 出分之后的四条档位守卫，顺序不可换。
//
//	R7 留白   —— 被排除出加权的轴，它的分数也不能出现在文档里（否则文档不可复算）
//	R11       —— 任何扣分都不许戴 A
//	R10 扩展  —— 有盲轴就不许说「一致」
//	R5        —— 决定性命中压到 D
func scoreApplyBandGuards(out *deviceScore, axisBlind string) {
	// R7 leaves a thin axis out of the weighted average, so it must leave its *score* out of
	// the document too. Publishing `declaration: 100, coverage: 0.33` next to a value that
	// was computed without it makes the document un-recomputable: on the android-34 AVD the
	// three printed axis scores give (40×100 + 35×65 + 25×100)/100 = 87.75, while the
	// published value is 80, and a reviewer has no way to tell which number is wrong. Null
	// here means the same thing it means under R8 — "this number is not part of the value" —
	// so the rule a reader applies is uniform: sum the axes that have a score, weighted,
	// divided by their weights.
	for i := range out.Axes {
		if out.Axes[i].Coverage < scoreCoverageFloor && len(out.Axes[i].Deductions) == 0 {
			out.Axes[i].Score = nil
		}
	}

	// R11: "一致" is a statement that nothing disagreed. A report that carries any
	// deduction, however small, has something that disagreed, so it cannot wear that
	// word no matter how high the weighted number came out. The band drops to B and
	// the number stays untouched, because the number is a sort key and the band is
	// the conclusion.
	//
	// V3-W3 作用域：只有 disagreement 类扣分压 A。observation 类（冲突对里有一侧
	// 只是目录名，如定制 ROM 的 product_dir=ym）是结构性必报的观察，不是怀疑——
	// 诚实真机 8642a78a 曾被这一条把 94/A 压成 94/B。空 Class 当 disagreement：
	// 旧文档与未分类编码的行为逐字节不变。
	if out.Band == bandA {
		for _, axis := range out.Axes {
			blocked := false
			for _, deduction := range axis.Deductions {
				if deduction.Class != classObservation {
					blocked = true
					break
				}
			}
			if blocked {
				out.Band = bandB
				out.BandLabel = scoreBandLabels[bandB]
				break
			}
		}
	}

	// R10 (extended): a blind axis — read nothing, found nothing — forbids "一致". R7 already
	// keeps such an axis out of the average, which renormalises the remaining weights upward;
	// on its own that let an attacker *gain* by deleting evidence (a real MI 8 scored 97/B
	// with the usage inputs present and 100/A with them removed). Forbidding only the top
	// band is the narrow fix: the number still publishes, so a genuine D caused by a
	// readable axis is not hidden behind "?", but "nothing disagreed" can never be claimed
	// about a picture that was partly never looked at.
	if out.Band == bandA && axisBlind != "" {
		out.Band = bandB
		out.BandLabel = scoreBandLabels[bandB]
	}

	// R5: a decisive hit caps the band at D. It is not averaged away and it is not
	// diluted by the other axes; the number stays as a sort key only.
	if out.Decisive {
		out.Band = bandD
		out.BandLabel = scoreBandLabels[bandD]
	}
}

// scoreValueOf 把加权分折成整数分并写进 out。
//
// 单独成函数只是为了让 `buildDeviceScoreGated` 的编排读起来是「闸门 → 出分 → 守卫」三段，
// 而不是中间夹一段算术。
func scoreValueOf(out *deviceScore, weighted, weights float64) {
	value := int(math.Round(divide(weighted, weights)))
	out.Value = &value
	out.Band = scoreBandOf(value)
	out.BandLabel = scoreBandLabels[out.Band]
	out.CoverageLabel = scoreCoverageLabel(out.Coverage)
}
