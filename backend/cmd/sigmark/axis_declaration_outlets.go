// 声明轴的三条「标签出口」：硬件声明冲突、身份冲突、overlay 代号。
//
// ## H3 之后的一处例外：foreign-profile 的 30 分从 overlay 出口发出
//
// 「同一颗芯片只算一次」要求把 SOC_FREQ_TABLE_MISMATCH 的 12 分并进 FOREIGN_PROFILE 的
// 30 分，而判断「同一颗」需要同时看到**标签**（画像指认谁）与 **cpu.cpufreqTable**
// （内核阶梯属于谁）。编排层只把 parameters 交给 overlay 出口，所以那 30 分（以及它的
// 压档）跟着 parameters 走到 declarationForeignProfileOutlet。文档写在那个函数上。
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
	"sort"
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
//
// 这条出口负责的是「标签说了什么」的另一半：未归类的 basis、读不到的通道、覆盖率缺口，
// 以及多条通道冲突时的那 30 分。foreign-profile 那一支的扣分与压档由
// declarationForeignProfileOutlet 发出——它要与内核频率表合并，需要 parameters，而本函数
// 只拿得到标签本身。哪一支在哪发，两处注释都写明了，别只改一处。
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
//
// foreign-profile 那 30 分也不在这里发：它要和内核频率表合并（R2），而合并需要
// parameters——本函数拿不到。见 declarationForeignProfileOutlet。
func declarationHardwarePricing(hardware profileLabel) (*scoreDeduction, *scoreCap) {
	conflictBasis, _ := conflictBasisOf(hardware.Basis)
	// 先看 foreign-profile：它来自已登记画像的比对结果，比「多条通道互相矛盾」更硬，
	// 也与后者互斥（原内联是 if / else if，保持同一条短路）。定价移到
	// declarationForeignProfileOutlet，这里只保留互斥的语义：命中它就不再走冲突支。
	if foreign, _ := foreignProfileAttribution(hardware); foreign {
		return nil, nil
	}
	if len(conflictBasis) == 0 {
		// Only the overlay channel fired: the 15-point overlay deduction is the whole
		// price of it, and no 30-point hardware deduction is added on top.
		return nil, nil
	}
	keys := hardwareConflictKeys(hardware, conflictBasis)
	detail := "多条独立通道互相矛盾（" + strings.Join(conflictBasis, "、") + "）：" +
		scoreEvidenceSummary(hardware, keys)
	// GPU 通道只能证明「不是声明那颗芯片的 GPU 族」，证明不了「任何登记芯片都不是」：
	// 除 gs101 外每一家登记的都是 adreno 这种一家通吃的词。75 份语料里有 5 份的冲突
	// 只有 GPU 一条通道能指认芯片，而当时报告上一个字都没说——补句的判据与名单都在
	// gpuFamilyConflictNote 里（它自己扫登记表算覆盖哪几颗），这里不写死任何芯片名。
	if oneOf("gpu_family", conflictBasis...) {
		// 第二个参数传空是**判据保证**，不是疏忽：这一支上面刚短路了 foreign-profile，
		// 「有别的通道指认了芯片」那种情况根本不走这里（它走 FOREIGN_PROFILE，名字由
		// foreignProfileDetail 给）。真给它一个名字反而会多出一条没人走的分支。
		detail += gpuFamilyConflictNote(labelEvidenceValue(hardware, "runtime.glesRenderer"), "")
	}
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
		// 「指向任何已登记画像之外」是这句话的旧写法，而它在 GPU 通道上说过头了：GPU 冲突
		// 只证明「不是声明那颗芯片的 GPU 族」，证明不了「任何登记芯片都不是」。两句话的差别
		// 见 gpuFamilyConflictNote——那里会补一句说清族名到底覆盖哪几颗，不在这里重复。
		return &scoreCap{Code: "DECISIVE_PROFILE_UNMATCHED", Band: bandD,
			Reason: "声明 SoC 已登记，但实测身份通道不属于它（" +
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

// ── foreign-profile 指认 ─────────────────────────────────────────────────────

// foreignProfileChip names the registered SoC the foreign-profile branch pointed at.
//
// `foreignProfileAttribution` answers *whether* the measured values matched another
// registered SoC and which fields carried the match; it never says **which** SoC. The
// detail sentence therefore used to read「与另一颗已登记 SoC 的画像值一致」— true,
// unhelpful, and unusable as a key: R2 asks whether the kernel's OPP ladder belongs to
// *the same* chip, and "another SoC" cannot be compared with what `socFreqLadderOwner`
// answers.
//
// It returns "" whenever the label named no chip, or named more than one. Two foreign
// channels pointing at two different chips is not one fact, and picking either of them
// would be a coin flip dressed as evidence. "" means "no name", never "clean".
//
// The declared id is resolved from the label's own rows (best effort: the hardware label
// carries `system.socModel` only), and the candidate scan skips it exactly like
// `foreignProfile` does, so a registered device is never identified as itself through
// this path.
func foreignProfileChip(label profileLabel) string {
	foreign, keys := foreignProfileAttribution(label)
	if !foreign {
		return ""
	}
	declaredID := labelDeclaredSocID(label)
	owners := []string{}
	seen := map[string]bool{}
	for _, key := range keys {
		owner := foreignProfileChannelOwner(key, labelEvidenceValue(label, key), declaredID)
		if owner == "" || seen[owner] {
			continue
		}
		seen[owner] = true
		owners = append(owners, owner)
	}
	if len(owners) != 1 {
		return ""
	}
	return owners[0]
}

// foreignProfileChannelOwner answers "whose value is this", for one channel.
//
// A channel this code does not know how to read is not evidence about a chip: it names
// nobody. That is deliberate — the basis prefix allows any `group.key`, and guessing an
// owner from an unknown key would attach a chip name to a channel that never compared it.
func foreignProfileChannelOwner(key, measured, declaredID string) string {
	if measured == "" {
		return ""
	}
	switch key {
	case "cpu.cpuCapacity":
		return uniqueProfileOwner(declaredID, measured, func(p socProfile) string { return p.capacities })
	case "memory.cmaTotal":
		return uniqueProfileOwner(declaredID, measured, func(p socProfile) string {
			if p.cmaMiB == 0 {
				return ""
			}
			return cmaText(p.cmaMiB)
		})
	case "cpu.cpuParts":
		return uniqueCoreSetOwner(declaredID, coreParts(measured))
	}
	return ""
}

// uniqueProfileOwner names the single registered SoC whose profile field equals measured.
// Two candidates → "", because then the value does not say which chip this is.
//
// The scan is sorted for the same reason `foreignProfileOwner` is: the same report must
// always produce the same sentence, and a map walk would not.
func uniqueProfileOwner(declaredID, measured string, field func(socProfile) string) string {
	owner := ""
	for _, id := range sortedSocProfileIDs() {
		if id == declaredID {
			continue
		}
		if want := field(socProfiles[id]); want != "" && want == measured {
			if owner != "" {
				return ""
			}
			owner = id
		}
	}
	return owner
}

// uniqueCoreSetOwner is the reverse-MIDR half of the same question: the measured part set
// must equal exactly one registered SoC's full set. A shared set (sdm845 / sdm710 both
// report {0x802, 0x803}) names nobody, which is the same rule `foreignCores` applies when
// it decides whether this channel may fire at all.
func uniqueCoreSetOwner(declaredID string, parts map[string]bool) string {
	if len(parts) < 2 {
		return ""
	}
	owner := ""
	for _, id := range sortedSocProfileIDs() {
		if id == declaredID {
			continue
		}
		candidate := socProfiles[id]
		if len(candidate.cores) == 0 || len(candidate.cores) != len(parts) {
			continue
		}
		matches := true
		for part := range parts {
			if !candidate.cores[part] {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if owner != "" {
			return ""
		}
		owner = id
	}
	return owner
}

func sortedSocProfileIDs() []string {
	ids := make([]string, 0, len(socProfiles))
	for id := range socProfiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// labelEvidenceValue is "the value of this row, if it answered". A row that was collected
// but rejected (RESTRICTED / UNAVAILABLE) has no value to own, so it names nobody — the
// same distinction the channels themselves draw.
func labelEvidenceValue(label profileLabel, key string) string {
	for _, row := range label.Evidence {
		if row.Key == key && row.Status == "AVAILABLE" && strings.TrimSpace(row.Value) != "" {
			return strings.TrimSpace(row.Value)
		}
	}
	return ""
}

// labelDeclaredSocID resolves the declared SoC from the rows the hardware label kept.
//
// It is a best effort and says so: the label carries `system.socModel` but not
// `system.boardPlatform` / `cpu.hardware` / `system.board`, so a report that names its SoC
// only through the board platform resolves to "". The owner scan treats "" as "skip
// nothing", which can only make it *less* willing to name a chip (two candidates → ""),
// never more.
func labelDeclaredSocID(label profileLabel) string {
	rows := map[string]profileEvidence{}
	for _, row := range label.Evidence {
		rows[row.Key] = row
	}
	id, _, _ := declaredSoc(func(key string) string {
		if row, ok := rows[key]; ok && row.Status == "AVAILABLE" {
			return row.Value
		}
		return ""
	})
	return id
}

// socDisplayName is "gs101（Tensor G1）": the registry id is the key every other sentence
// uses, and the marketing name is what a person recognises.
func socDisplayName(id string) string {
	if profile, ok := socProfiles[id]; ok && profile.label != "" {
		return id + "（" + profile.label + "）"
	}
	return id
}

// declarationForeignProfileOutlet prices the foreign-profile branch: 30 points plus the
// decisive cap, with the chip it identified named in the detail.
//
// ## 为什么它由 declarationOverlayOutlet 这一侧发出
//
// R2 says one root cause is charged once. The kernel OPP ladder and the measured profile
// are two witnesses to the *same* question (which chip is this?), so when they name the
// same chip the 12-point SOC_FREQ_TABLE_MISMATCH has to be folded into this 30-point line
// instead of being booked separately. Folding needs both facts at once: the **label**
// (which chip the profile matched) and **`cpu.cpufreqTable`** (which chip owns the ladder).
// The orchestrator hands `parameters` to exactly one outlet — the overlay one — so the
// 30-point line travels to where the parameters are. The alternative (teaching the
// hardware outlet to read the ladder itself) would put a second, parameter-less reading of
// `cpu.cpufreqTable` next to the one the probe already does: two implementations of one
// question, which is how the two answers start to disagree.
//
// The cap is emitted here too, next to the deduction it belongs to: a cap and its
// deduction living in two functions is one edit away from capping a device for a finding
// that is no longer printed.
//
// What stays in declarationHardwareOutlet: the unclassified-basis gap, the unreadable
// channels and the coverage gaps. The predicate itself is still `foreignProfileAttribution`
// and nowhere else.
func declarationForeignProfileOutlet(hardware profileLabel, parameters []Parameter) declarationPortion {
	foreign, keys := foreignProfileAttribution(hardware)
	if !foreign {
		return declarationPortion{}
	}
	detail := foreignProfileDetail(hardware, keys)
	if merged, mergedKeys := declarationFreqAbsorbed(parameters, hardware); merged != "" {
		detail += "；" + merged
		keys = append(keys, mergedKeys...)
	}
	keys = dedupeStrings(keys)
	// 压档要硅身份背书（2026-12-15 语料校准）。
	//
	// 画像通道只有两条半：cpuCapacity 与 cmaTotal 是**原型值**——160/498/1024 与
	// 652 MiB 这组数在 2022 年后的旗舰上到处撞车，语料里真机 SM-S911B（骁龙 S23）
	// 的这两项恰好逐字等于 gs101 的登记画像，于是被 FOREIGN_PROFILE 钉到 D/82。
	// 核集才是硅身份：撞车概率是 part id 级的，不是量级级的。
	// 所以压档只在硅身份也指认时给：核集撞上另一颗登记芯片（foreign_profile:cpu.cpuParts），
	// 或核集没有确认声明那颗（冲突 / 没读到 / 子集）。核集确认了声明那颗，
	// 画像指认就降级成 30 分 deduction——「画像值撞车」与「硅真的是那颗」矛盾时，
	// 信硅，扣钱不压档。
	caps := []scoreCap{{Code: "DECISIVE_FOREIGN_PROFILE", Band: bandD, Reason: detail}}
	if !foreignProfileCapSupported(hardware, parameters) {
		caps = nil
	}
	return declarationPortion{
		deductions: []scoreDeduction{{
			Code: "FOREIGN_PROFILE", Label: hardware.Code, Axis: axisDeclaration,
			Points: declarationHardwarePoints, Keys: keys, Detail: detail,
		}},
		caps: caps,
	}
}

// foreignProfileCapSupported 回答「FOREIGN_PROFILE 的压档有没有硅身份背书」。
// 核集确认了声明那颗 SoC → 画像指认与硅矛盾 → 不压档；其余（核集撞别的芯片、
// 核集与声明冲突、核集没读到或只是子集）保守压档。
func foreignProfileCapSupported(hardware profileLabel, parameters []Parameter) bool {
	for _, basis := range hardware.Basis {
		if basis == "foreign_profile:cpu.cpuParts" {
			return true
		}
	}
	read := func(key string) string {
		for i := range parameters {
			if parameters[i].Group+"."+parameters[i].Key != key {
				continue
			}
			if parameters[i].Status != "AVAILABLE" || parameters[i].Value == nil {
				return ""
			}
			return strings.TrimSpace(*parameters[i].Value)
		}
		return ""
	}
	parts := coreParts(read("cpu.cpuParts"))
	if len(parts) == 0 {
		return true
	}
	id, profile, _ := declaredSoc(read)
	if id == "" || len(profile.cores) == 0 {
		return true
	}
	// 核集恰好是另一颗登记芯片的全套 = 硅在说那颗（SM-S911B 的核集逐字是 gs101
	// 的那套，声明却是 sm8550）——压档保留。
	if _, ok := foreignCores(id, parts); ok {
		return true
	}
	for part := range parts {
		if !profile.cores[part] {
			// 核集里有声明那颗没有的 part：硅在说别的芯片，压档保留。
			return true
		}
	}
	return len(parts) != len(profile.cores)
}

// foreignProfileDetail is the one sentence a reader gets for the 30 points.
//
// It names the chip whenever the label can name one. "another registered SoC" was the
// whole problem: the operator could not tell *which* SoC the readings belonged to, and the
// duplicate-pricing question (R2) could not even be asked, because two sentences that both
// said "another chip" cannot be compared.
func foreignProfileDetail(hardware profileLabel, keys []string) string {
	summary := scoreEvidenceSummary(hardware, keys)
	if chip := foreignProfileChip(hardware); chip != "" {
		detail := "实测 " + summary + " 与已登记 SoC " + socDisplayName(chip) + "的画像值一致"
		// 同一份报告里 GPU 族名也在冲突时，得说清这个芯片名是谁给的：GPU 不参与定名
		// （族名太粗，或与画像通道指的不是同一颗），但它的存在会让人以为名字里含了 GPU 的功劳。
		if conflicts, _ := conflictBasisOf(hardware.Basis); oneOf("gpu_family", conflicts...) {
			detail += gpuFamilyConflictNote(labelEvidenceValue(hardware, "runtime.glesRenderer"), chip)
		}
		return detail
	}
	return "实测 " + summary + " 与另一颗已登记 SoC 的画像值一致"
}

// ── overlay 代号 ─────────────────────────────────────────────────────────────

// declarationOverlayOutlet 是 overlay_codename 那一块：15 分，证据行从硬件标签投影。
//
// 它同时转发 foreign-profile 那一支的 30 分与压档（declarationForeignProfileOutlet）。
// 为什么是这一条出口：三个出口里只有它同时拿到 parameters 与 hardware，而 H3 的合并
// （频率表 owner == 画像指认的芯片 → 12 分并入 30 分）需要两者同时在场。名字仍然叫
// overlay，是因为调用点在 axis_declaration.go，改名会牵动编排层；这里把职责写清楚，
// 让下一个人知道它不只管 overlay。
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
	// foreign-profile 的 30 分与压档在这一条出口里发出：它是唯一同时拿到 parameters 与
	// hardware 的出口，而把频率表并进 30 分需要两者同时在场（理由见
	// declarationForeignProfileOutlet）。分母不加：它回答的仍是硬件标签那一个问题。
	foreign := declarationForeignProfileOutlet(hardware, parameters)
	portion.deductions = append(portion.deductions, foreign.deductions...)
	portion.caps = append(portion.caps, foreign.caps...)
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
			Keys: pathConflict.Keys, Detail: detail, Class: pathConflict.Class})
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
