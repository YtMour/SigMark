// 声明轴的三条「标签出口」：硬件声明冲突、身份冲突、overlay 代号。
//
// ## 为什么它们仍然不在注册表里
//
// declaration_registry.go 的 30 条探针已经接管了绝大多数单条判据，剩下的正是这三块：
// 它们的 Run 签名表达不了要产出的东西——每条还要写 scoreCap（DECISIVE_FOREIGN_PROFILE /
// DECISIVE_KERNEL_PROJECTION / DECISIVE_IDENTITY_APP_UID…）并参与 decided/total 的
// 分母记账。硬塞进注册表只能让判据「偷偷改轴的状态」，那恰好是注册表文件开头要消灭的耦合。
// 所以本任务只搬**位置**，不动它们与注册表的分工。
//
// ## 那为什么还要从 declarationAxis 里搬出来
//
// 2026-12-09 时 declarationAxis 已经 374 行，读者要在同一个函数里同时记住三件事：
// 标签状态机、scoreCap 的分支选择、覆盖率分母。三者混在一起时，「哪个分支不收分」
// 「哪个 cap 必须并进 else if 才不算同一根因两次」这类约束只能靠通读全文确认。
// 搬出来之后，每条约束都贴在产生它的那几行旁边。
//
// ## 出口函数的契约：只报产出，不写轴
//
// 每个出口返回 declarationPortion（扣分 / 上限 / 缺口 / 问了几个问题 / 答了几个），
// 由 declarationAxis 统一 append 与 finalizeScoreAxis。轴上碰 decided/total 的地方
// 因此只剩那一处累加：覆盖率分母「从哪来」不会变成一个要在四个函数里拼图的问题。
package main

import (
	"fmt"
	"strings"
)

const (
	declarationHardwarePoints = 30
	declarationIdentityPoints = 25
	// declarationIdentitySkuPoints prices the SKU-only identity branch. It is smaller
	// than the app-uid branch on purpose: a SKU split is documented real behaviour on
	// some devices, so it is a finding worth recording but not proof of a disguise.
	declarationIdentitySkuPoints = 15
	declarationOverlayPoints     = 15
)

// declarationPortion 是一条标签出口的全部产出。
//
// decided/total 跟着产出一起返回，而不是让出口函数自己去改轴：分母是「这台机器上能问
// 几个问题」，而这个问题只有编排层看得全（三块各问几个、有没有被镜像内路径冲突补上）。
type declarationPortion struct {
	decided    int
	total      int
	deductions []scoreDeduction
	caps       []scoreCap
	gaps       []scoreUndetermined
}

// declarationUnits 把三条出口的分母合成轴上那一对数。
//
// 单独一个函数而不是在编排层写三个 `+=`：分母是契约的一部分
// （TestScoreDeclarationAxisHasExactlyThreeUnits 钉的是 3），把「谁来加」收敛到一处，
// 将来谁想加第四个单元就必须动这个函数，动的时候躲不开那条测试。
func declarationUnits(portions ...declarationPortion) (decided, total int) {
	for _, portion := range portions {
		decided += portion.decided
		total += portion.total
	}
	return decided, total
}

// appendDeduction / appendCap 处理「这条出口什么也没说」这个常态。
//
// 判据用 nil 表示没产出，而不是返回一条零点扣分：零点扣分会让 R11（有扣分就不得 A 档）
// 误伤一台干净设备，也让台账里多一行没有金额的记录。
func appendDeduction(into []scoreDeduction, deduction *scoreDeduction) []scoreDeduction {
	if deduction == nil {
		return into
	}
	return append(into, *deduction)
}

func appendCap(into []scoreCap, cap *scoreCap) []scoreCap {
	if cap == nil {
		return into
	}
	return append(into, *cap)
}

// unreadableChannelGaps 命名一条标签里「问过、但读不到」的通道（§5.1）。
//
// 硬件与身份两条出口都要用它，而且**两个聚合分支都要走**：「这一标签没有冲突」不等于
// 「每条通道都比过」。某条通道读不到、另一条给了确认时，聚合状态就是 not_observed，
// 而缺口的出口原来只在 hit 分支——于是「GPU 族从没比过」在报告里一个字都没有。
// 实测：5 份 glesRenderer、6 份 cpuCapacity 正是这个形状（2026-12-08 审计）。
// 共用同一个出口，原因码用现成的字段四态，不动分数。
func unreadableChannelGaps(label profileLabel) []scoreUndetermined {
	gaps, reason := scoreUnreadableKeys(label)
	if len(gaps) == 0 {
		return nil
	}
	return []scoreUndetermined{{Axis: axisDeclaration, Keys: gaps, Reason: reason}}
}

// ── 硬件声明冲突 ─────────────────────────────────────────────────────────────

// declarationHardwareOutlet 是 hardware_declaration_conflict 这条标签的出口。
//
// 30 分只在 foreign-profile 分支上给，而分支来自 hardware 判定自己发布的 basis：
// 这一层从不重新推导硬件结论（那是 hardware_facts.go 的产出），只负责给它定价。
func declarationHardwareOutlet(hardware profileLabel) declarationPortion {
	portion := declarationPortion{total: 1}
	switch hardware.State {
	case "hit":
		portion.decided++
		// 未归类 basis 的缺口先追加：它回答的是「判据自己漏登记了什么」，
		// 与这条标签最后被判成什么无关，所以排在定价之前。
		portion.gaps = append(portion.gaps, unclassifiedBasisGap(hardware)...)
		deduction, cap := declarationHardwarePricing(hardware)
		portion.deductions = appendDeduction(portion.deductions, deduction)
		portion.caps = appendCap(portion.caps, cap)
		portion.gaps = append(portion.gaps, unreadableChannelGaps(hardware)...)
	case "not_observed":
		portion.decided++
		portion.gaps = append(portion.gaps, unreadableChannelGaps(hardware)...)
	default:
		portion.gaps = append(portion.gaps, scoreUndeterminedFor(axisDeclaration, hardware))
	}
	// 与聚合状态无关的覆盖率缺口，三个分支都追加（理由见函数本体）。
	portion.gaps = append(portion.gaps, declarationHardwareCoverageGaps(hardware)...)
	return portion
}

// unclassifiedBasisGap 报出「有人往 Basis 里写了一个这里不认识的名字」。
//
// 这不是分歧，也不是干净，而是**判据自己的漏洞**。单列一条缺口，让它现形。
//
// 为什么必须有这一步：白名单的默认值是「不指控」，所以漏登记一个真冲突的后果是漏判。
// 而漏判正是「沉默被读成干净」。这条缺口把那个沉默打破。
//
// 为什么不直接当冲突处理：那会退回排除法，也就是「默认指控」——一个拼错的字符串
// 就能把一台诚实设备判成自相矛盾。两条路都走不通，所以走第三条：不指控，但报出来。
func unclassifiedBasisGap(hardware profileLabel) []scoreUndetermined {
	_, unclassifiedBasis := conflictBasisOf(hardware.Basis)
	if len(unclassifiedBasis) == 0 {
		return nil
	}
	// Keys 的约定是**字段名**（`cpu.cpuParts` 这种带 group 前缀的键），前端把它原样
	// 渲染成 <code>，运维据此去查那条通道。
	//
	// 未归类的名字是 basis 名（`mystery_channel`），不是字段名。直接塞进去会让面板把
	// `mystery_channel` 显示成一个字段，而库里没有这个字段——查不到，还以为自己看错了。
	// 所以加 `basis:` 前缀，明确「这不是字段，是一个判定依据的名字」。
	prefixed := make([]string, 0, len(unclassifiedBasis))
	for _, name := range unclassifiedBasis {
		prefixed = append(prefixed, "basis:"+name)
	}
	return []scoreUndetermined{{Axis: axisDeclaration, Keys: prefixed, Reason: scoreReasonUnclassifiedBasis}}
}

// declarationHardwarePricing 决定这条 hit 值多少分、要不要压档。
//
// The overlay codename is one of the hardware label's own channels, but it is priced
// separately at 15 points (see declarationOverlayOutlet) because it answers a different
// question (was the codename rewritten for this app?) than "does the SoC add up?".
// So it is removed from the 30-point side here: a label that fired *only* on the codename
// must not collect 30 + 15 for one disagreement over two identical keys. That is the same
// root cause counted twice, which R2 forbids.
func declarationHardwarePricing(hardware profileLabel) (*scoreDeduction, *scoreCap) {
	conflictBasis, _ := conflictBasisOf(hardware.Basis)
	// 先看 foreign-profile：它来自已登记画像的比对结果，比「多条通道互相矛盾」更硬，
	// 也与后者互斥（原内联是 if / else if，保持同一条短路）。
	if foreign, keys := foreignProfileAttribution(hardware); foreign {
		detail := "实测 " + scoreEvidenceSummary(hardware, keys) + " 与另一颗已登记 SoC 的画像值一致"
		return &scoreDeduction{Code: "FOREIGN_PROFILE", Label: hardware.Code, Axis: axisDeclaration,
				Points: declarationHardwarePoints, Keys: keys, Detail: detail},
			&scoreCap{Code: "DECISIVE_FOREIGN_PROFILE", Band: bandD, Reason: detail}
	}
	if len(conflictBasis) == 0 {
		// Only the overlay channel fired: the 15-point overlay deduction is the whole
		// price of it, and no 30-point hardware deduction is added on top.
		return nil, nil
	}
	keys := scoreAvailableKeys(hardware)
	detail := "多条独立通道互相矛盾（" + strings.Join(conflictBasis, "、") + "）：" +
		scoreEvidenceSummary(hardware, keys)
	return &scoreDeduction{Code: "HARDWARE_CHANNEL_CONFLICT", Label: hardware.Code, Axis: axisDeclaration,
		Points: declarationHardwarePoints, Keys: keys, Detail: detail}, hardwareConflictCap(hardware, conflictBasis, keys)
}

// hardwareConflictCap 决定「多条通道互相矛盾」要不要压档，压到哪一档。
//
// 链式判断的每一档都在回答同一个问题的不同强度版本，所以顺序不能换：
// 内核伪文件 > 文件身份 > 厂商策略 > 身份通道。第一档命中就返回，一台机器只该有
// 一个压档理由（同一根因算两次，R2）。
func hardwareConflictCap(hardware profileLabel, conflictBasis, keys []string) *scoreCap {
	// Decisive only when an identity-level channel is among them (see
	// identityMismatchKeys). This must stay inside the "conflict" branch: a device whose
	// basis carries BOTH a foreign-profile match and an identity conflict — the honest
	// Pixel 6 fixture is exactly that — would otherwise collect two caps for one fact,
	// violating R2 and breaking the golden file.
	//
	// Measured 2026-11-27: without this line a device could edit cpuCapacity and cmaTotal
	// to values no registry entry owns, and the same hardware that scored 74/D as an
	// honest disguise scored 80/B as an unidentifiable one. The disguise was not better,
	// the verdict was lighter.
	if kernelProjectionIn(conflictBasis) {
		// 内核通道被投影：这不是「值不一致」，是「内核没回答，回答的是别的东西」。
		// 它比普通的通道冲突更硬，所以单独给一个决定性上限。
		//
		// 为什么压到 D：普通冲突的两种解释是「设备不对」或「厂商口径不同」，后者是
		// 可接受的误差；而文件身份对不上只有一种解释——采集时有人换了内核的答案。
		return &scoreCap{Code: "DECISIVE_KERNEL_PROJECTION", Band: bandD,
			Reason: "采集时内核伪文件的身份与它声称的不一致，读数不是内核给出的：" +
				scoreEvidenceSummary(hardware, keys)}
	}
	if fileIdentityIn(conflictBasis) {
		// 文件长度与 stat 描述的对象不符：读到的不是这个路径该有的内容。
		//
		// 为什么能压档：「stat 说 12975 字节、实际读出 12927」只有一种解释——
		// 有人在读取路径上换掉了内容，而且没改元数据。
		return &scoreCap{Code: "DECISIVE_FILE_IDENTITY", Band: bandD,
			Reason: "文件长度与实际读出字节数不符，读到的不是该路径描述的对象：" +
				scoreEvidenceSummary(hardware, keys)}
	}
	if foreign, policy := foreignPolicyIn(conflictBasis); foreign {
		// SELinux 策略里的厂商指纹命中了**别的**家族。
		//
		// 为什么这条能压到 D 而普通的通道冲突不能：策略文件里的类型名是编译进
		// vendor 分区的产物，改了 init 就起不来。也就是说这条证据的失败方向只有
		// 一种——镜像本身来自另一个厂商。
		return &scoreCap{Code: "DECISIVE_FOREIGN_POLICY", Band: bandD,
			Reason: "SELinux 策略里的厂商指纹命中 " + policy + "，与声明的 SoC 家族不符：" +
				scoreEvidenceSummary(hardware, keys)}
	}
	if identity := identityMismatchKeys(conflictBasis); len(identity) > 0 {
		return &scoreCap{Code: "DECISIVE_PROFILE_UNMATCHED", Band: bandD,
			Reason: "声明 SoC 已登记，但实测身份通道指向任何已登记画像之外（" +
				strings.Join(identity, "、") + "）：" + scoreEvidenceSummary(hardware, keys)}
	}
	return nil
}

// declarationHardwareCoverageGaps 是硬件标签那一侧的覆盖率缺口。
//
// 它们刻意**不**放在上面的 switch 里，因为与聚合状态是两个问题：
//
//   - PROFILE_UNSET 回答「每条登记过的通道都比过了吗」，而状态只回答「有冲突吗」——
//     一条通道确认就够回答后者。一台设备可以靠 ram_dispersion 一条拿到 not_observed，
//     而它的容量通道从没跟任何东西比过；把这件事藏在聚合状态背后，读者就会以为
//     那条通道核过了。
//   - 反过来，也不能把它折进状态机：那会让「期望未设」看起来像「采集没答」，
//     把采集完全正常的设备拉低覆盖率——`sdm845` 本来就没有 capacities。
func declarationHardwareCoverageGaps(hardware profileLabel) []scoreUndetermined {
	gaps := []scoreUndetermined{}
	if keys := profileUnsetKeys(hardware); len(keys) > 0 {
		gaps = append(gaps, scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: scoreReasonProfileUnset})
	}
	// 「读了策略但没能指认」的两种状态：单列原因码，否则它们一个字都不出现在报告里。
	gaps = append(gaps, policyUndecidedGaps(axisDeclaration, hardware)...)
	gaps = append(gaps, unparseableBasisGaps(hardware)...)
	// 单位读懂了、数值却不可能是它声称的那个量（例如 memory.totalRam = 0.10 GiB）。
	// 它与 unparseable 分开：修法不同——那个要补解析器，这个要查采集端的单位。
	if keys := basisKeys(hardware, implausibleValuePrefix); len(keys) > 0 {
		gaps = append(gaps, scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: scoreReasonImplausibleRam})
	}
	return gaps
}

// unparseableBasisGaps 按字段分流「读到了、读不懂」的缺口。
//
// UNPARSEABLE_RAM 的文案是「读到内存值，但按它声明的单位读不出数」。但这条出口覆盖的
// 不只是内存——cpu.cpuCapacity / memory.cmaTotal / glesRenderer 的垃圾值也走这里。
// 把它们一起报成 UNPARSEABLE_RAM，会让运维去查解析器里根本不存在的那条。
// 2026-12-08 审计（原因码错名）。
//
// 内存那条缺口是「内存通道到底比过没有」的唯一可见痕迹。实测 2026-11-27 c2bee523：
// 把四个内存值全改成 `not-a-size`，数值 97、档 B、声明轴 100、覆盖率 1.00——与未改动
// 的那份报告一模一样，缺口列表也是。所以这里没有「覆盖率会掉」这种退路可依赖；
// 删掉这条出口，缺陷原样回来（TestUnparseableRamIsInvisibleWithoutTheGap 断言的
// 正是这件事）。
func unparseableBasisGaps(hardware profileLabel) []scoreUndetermined {
	keys := basisKeys(hardware, unparseableBasisPrefix)
	if len(keys) == 0 {
		return nil
	}
	memKeys, otherKeys := []string{}, []string{}
	for _, key := range keys {
		if strings.HasPrefix(key, "memory.") {
			memKeys = append(memKeys, key)
			continue
		}
		otherKeys = append(otherKeys, key)
	}
	gaps := []scoreUndetermined{}
	if len(memKeys) > 0 {
		gaps = append(gaps, scoreUndetermined{Axis: axisDeclaration, Keys: memKeys, Reason: scoreReasonUnparseable})
	}
	if len(otherKeys) > 0 {
		gaps = append(gaps, scoreUndetermined{Axis: axisDeclaration, Keys: otherKeys,
			Reason: scoreReasonUnparseableValue})
	}
	return gaps
}

// ── 身份冲突 ─────────────────────────────────────────────────────────────────

// declarationIdentityOutlet 是 identity_conflict 的出口：两个分支权重差得很远。
//
// identity_conflict: two branches with very different weight. A model/device
// disagreement means the app's own view of the hardware contradicts the boot
// hardware — that is decisive. A SKU-only disagreement is a real finding but a
// legitimately explainable one: on the Pixel 6 the shell and the app uid report
// different SKUs by design, so treating it as decisive would flag an honest device.
// The branch is decided by which pair actually disagreed, not by the label alone.
func declarationIdentityOutlet(identity profileLabel) declarationPortion {
	portion := declarationPortion{total: 1}
	switch identity.State {
	case "hit":
		portion.decided++
		deduction, cap := declarationIdentityPricing(identity)
		portion.deductions = appendDeduction(portion.deductions, deduction)
		portion.gaps = append(portion.gaps, unreadableChannelGaps(identity)...)
		portion.caps = appendCap(portion.caps, cap)
	case "not_observed":
		portion.decided++
	default:
		portion.gaps = append(portion.gaps, scoreUndeterminedFor(axisDeclaration, identity))
	}
	return portion
}

// declarationIdentityPricing 定这条 hit 的金额与压档，并决定它属于哪个分支。
func declarationIdentityPricing(identity profileLabel) (*scoreDeduction, *scoreCap) {
	keys, detail := identityConflictEvidence(identity)
	// A one-sided identity pair is a different finding than a disagreeing one, and it
	// must carry its own explanation: `identityConflictEvidence` walks the pairs by
	// value, and a blank side never matches, so it would return an empty detail here.
	if asymmetry := identityAsymmetryDetail(identity); asymmetry != "" {
		detail = asymmetry
		if keys == nil {
			keys = []string{"identity_asymmetry"}
		}
	}
	points, code, decisive := declarationIdentityPoints, "IDENTITY_APP_UID", true
	if skuOnlyIdentityConflict(identity) {
		points, code, decisive = declarationIdentitySkuPoints, "IDENTITY_SKU", false
	}
	deduction := &scoreDeduction{Code: code, Label: identity.Code, Axis: axisDeclaration,
		Points: points, Keys: keys, Detail: detail}
	if !decisive {
		return deduction, nil
	}
	return deduction, &scoreCap{Code: "DECISIVE_IDENTITY_APP_UID", Band: bandD, Reason: detail}
}

// ── overlay 代号 ─────────────────────────────────────────────────────────────

// declarationOverlayOutlet 是 overlay_codename 那一块：15 分，证据行从硬件标签投影。
//
// The deduction's Label is hardware_declaration_conflict, not "overlay_codename": an
// overlay codename mismatch is one channel of that label (§13 F2), and the contract
// says a channel does not become a label. Emitting "overlay_codename" here invented a
// twelfth label name that no profile emits and no document lists — the ledger then
// showed a label the reader could not look up anywhere else.
//
// 分母里它仍然是一个单元，而镜像内的路径冲突（overlayPathConflictIn）**不开新单元**：
// 分母是「这台机器上能问几个问题」，不是「我们有几个检测手段」。第二条通道回答的仍是
// 同一个问题——「镜像里的 overlay 证据自洽吗」。分母从 3 变 4 会让一台三个问题都回答了
// 的设备覆盖率掉到 0.75，契约（TestScoreDeclarationAxisHasExactlyThreeUnits）与所有
// 历史报告的覆盖率都会跟着动。
func declarationOverlayOutlet(parameters []Parameter, hardware profileLabel) declarationPortion {
	overlayState, overlayKeys, overlayDetail, overlayReason := overlayCodenameState(hardware)
	overlayReading := overlayEvidenceReadingOf(parameters)
	pathConflict := overlayReading.Conflict
	portion := declarationPortion{total: 1}
	switch overlayState {
	case "hit":
		portion.decided++
		portion.deductions = append(portion.deductions, scoreDeduction{Code: "OVERLAY_CODENAME_MISMATCH",
			Label: hardware.Code, Axis: axisDeclaration, Points: declarationOverlayPoints,
			Keys: overlayKeys, Detail: overlayDetail})
	case "not_observed":
		portion.decided++
	default:
		// 代号对读不到，但路径冲突是一条**正断言**：采集端已经把两条可读路径比过了。
		// 有结论就不该再报「这一格没判」——同一件事既扣了分又算作未定，读者只会得出
		// 「扣分是猜的」。不可比的那一侧改写进扣分明细，免得读者以为代号对也核过。
		if pathConflict.Hit {
			portion.decided++
		} else {
			portion.gaps = append(portion.gaps,
				scoreUndetermined{Axis: axisDeclaration, Keys: overlayKeys, Reason: overlayReason})
		}
	}
	if pathConflict.Hit {
		detail := pathConflict.Detail
		if overlayState == "insufficient" {
			detail += "（" + strings.Join(overlayKeys, "、") + " 不可比，本条只依据镜像内路径）"
		}
		portion.deductions = append(portion.deductions, scoreDeduction{Code: "OVERLAY_PATH_CONFLICT",
			Label: overlayLabelName, Axis: axisDeclaration, Points: overlayPathConflictPoints,
			Keys: pathConflict.Keys, Detail: detail})
	}
	return portion
}

// ── 身份证据 ─────────────────────────────────────────────────────────────────
//
// 这三个帮手原本紧跟在声明轴后面，现在跟着它们的唯一调用者走：它们只被身份出口用，
// 离调用点 300 行以外放着，改一次签名要来回翻。

// identityConflictEvidence names the exact pair that disagreed. The comparison only
// uses the same declaration helpers the label used (usableIdentity,
// identityComparableForm, applicableIdentityPairs); it never inspects hardware.
// skuOnlyIdentityConflict reports whether the only identity pair that disagreed is the
// SKU pair. `identityConflictEvidence` walks appIdentityPairs in order, so a conflict
// that never touched system.model / system.device is SKU-only.
func skuOnlyIdentityConflict(label profileLabel) bool {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	read := func(key string) string {
		if row, ok := rows[key]; ok && row.Status == "AVAILABLE" {
			return row.Value
		}
		return ""
	}
	sawConflict := false
	for _, pair := range applicableIdentityPairs(read) {
		left, right := usableIdentity(read(pair[0])), usableIdentity(read(pair[1]))
		if left == "" || right == "" {
			continue
		}
		if identityComparableForm(left) == identityComparableForm(right) {
			continue
		}
		sawConflict = true
		if pair[0] != "system.sku" {
			return false
		}
	}
	return sawConflict
}

// identityAsymmetryDetail returns the explanation of a one-sided identity pair, or ""
// when the label carries no such finding. `identityConflictEvidence` cannot report this
// case: it compares two usable values, and an asymmetry has only one.
//
// The wording matters. It must not say "tampered" — the score cannot know that. It must
// say what was observed: both sides of the same declaration were read successfully, and
// only one of them produced a value. A reader can then decide whether that is a ROM quirk
// or a deleted property.
func identityAsymmetryDetail(label profileLabel) string {
	for _, row := range label.Evidence {
		if row.Key == "identity_asymmetry" {
			return row.Value
		}
	}
	return ""
}

func identityConflictEvidence(label profileLabel) ([]string, string) {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	read := func(key string) string {
		if row, ok := rows[key]; ok && row.Status == "AVAILABLE" {
			return row.Value
		}
		return ""
	}
	keys := []string{}
	details := []string{}
	for _, pair := range applicableIdentityPairs(read) {
		left, right := usableIdentity(read(pair[0])), usableIdentity(read(pair[1]))
		if left == "" || right == "" {
			continue
		}
		if identityComparableForm(left) != identityComparableForm(right) {
			keys = append(keys, pair[0], pair[1])
			details = append(details, fmt.Sprintf("%s=%s 与 %s=%s", pair[0], left, pair[1], right))
		}
	}
	if len(keys) == 0 {
		keys = scoreAvailableKeys(label)
	}
	detail := strings.Join(details, "；")
	if detail == "" {
		detail = "app 侧声明与属性读数不一致"
	}
	return keys, detail
}
