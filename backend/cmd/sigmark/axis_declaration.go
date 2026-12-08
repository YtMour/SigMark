// 声明轴：把「设备说的」和「量出来的」逐条对账，外加证据档位与时间线。
//
// 原先长在 score.go 里，和另外两根轴挤在同一份 3667 行文件中。2026-12-08 那一轮，
// ABI 检查被插进了 declarationTimeline 的 if 分支，只在「时间线有问题」时才跑
// （judgement_nesting_test.go 的由来）。三根轴各占一个文件后，「这条判据属于哪根轴」
// 只看文件名即可，插入点有了物理边界，混插别人分支的改动在评审里一眼可见。
package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	declarationHardwarePoints = 30
	declarationIdentityPoints = 25
	// declarationIdentitySkuPoints prices the SKU-only identity branch. It is smaller
	// than the app-uid branch on purpose: a SKU split is documented real behaviour on
	// some devices, so it is a finding worth recording but not proof of a disguise.
	declarationIdentitySkuPoints = 15
	declarationOverlayPoints     = 15
	usageFreshBootPoints         = 12
)

// declarationAxis prices what the device *says* about itself. It takes the raw parameters as
// well as the labels because the timeline cross-check (buildTime vs patch) reads two archived
// rows directly: neither is a profile label, and inventing a label for them would put a
// twelfth name in the ledger that no document lists.
//
// gates 是可选闸门（见 scoreGateOf）：只测一条轴的单元测试不传，闸门保持 no-op。
func declarationAxis(labels []profileLabel, parameters []Parameter, gates ...scoreGate) (scoreAxis, []scoreCap, []scoreUndetermined) {
	gate := scoreGateOf(gates)
	axis := newScoreAxis(axisDeclaration)
	caps := []scoreCap{}
	undetermined := []scoreUndetermined{}
	decided, total := 0, 0

	// hardware_declaration_conflict: 30 points; decisive only on the foreign-profile
	// branch. The branch comes from the basis the hardware verdict published, so this
	// layer never re-derives a hardware judgement of its own.
	//
	// The overlay codename is one of the hardware label's own channels, but it is priced
	// separately below at 15 points because it answers a different question (was the
	// codename rewritten for this app?) than "does the SoC add up?". So it is removed
	// from the 30-point side here: a label that fired *only* on the codename must not
	// collect 30 + 15 for one disagreement over two identical keys. That is the same root
	// cause counted twice, which R2 forbids.
	hardware, _ := scoreLabelByCode(labels, "hardware_declaration_conflict")
	total++
	switch hardware.State {
	case "hit":
		decided++
		conflictBasis, unclassifiedBasis := conflictBasisOf(hardware.Basis)
		// 「有人往 Basis 里写了一个这里不认识的名字」——这不是分歧，也不是干净，
		// 而是**判据自己的漏洞**。单列一条缺口，让它现形。
		//
		// 为什么必须有这一步：白名单的默认值是「不指控」，所以漏登记一个真冲突的
		// 后果是漏判。而漏判正是「沉默被读成干净」。这条缺口把那个沉默打破。
		//
		// 为什么不直接当冲突处理：那会退回排除法，也就是「默认指控」——
		// 一个拼错的字符串就能把一台诚实设备判成自相矛盾。
		// 两条路都走不通，所以走第三条：不指控，但报出来。
		if len(unclassifiedBasis) > 0 {
			// Keys 的约定是**字段名**（`cpu.cpuParts` 这种带 group 前缀的键），
			// 前端把它原样渲染成 <code>，运维据此去查那条通道。
			//
			// 未归类的名字是 basis 名（`mystery_channel`），不是字段名。
			// 直接塞进去会让面板把 `mystery_channel` 显示成一个字段，
			// 而库里没有这个字段——查不到，还以为自己看错了。
			//
			// 所以加 `basis:` 前缀，明确「这不是字段，是一个判定依据的名字」。
			prefixed := make([]string, 0, len(unclassifiedBasis))
			for _, name := range unclassifiedBasis {
				prefixed = append(prefixed, "basis:"+name)
			}
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: prefixed, Reason: scoreReasonUnclassifiedBasis})
		}
		if foreign, keys := foreignProfileAttribution(hardware); foreign {
			detail := "实测 " + scoreEvidenceSummary(hardware, keys) + " 与另一颗已登记 SoC 的画像值一致"
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "FOREIGN_PROFILE",
				Label: hardware.Code, Axis: axis.Code, Points: declarationHardwarePoints, Keys: keys, Detail: detail})
			caps = append(caps, scoreCap{Code: "DECISIVE_FOREIGN_PROFILE", Band: bandD, Reason: detail})
		} else if len(conflictBasis) > 0 {
			keys := scoreAvailableKeys(hardware)
			detail := "多条独立通道互相矛盾（" + strings.Join(conflictBasis, "、") + "）：" +
				scoreEvidenceSummary(hardware, keys)
			axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "HARDWARE_CHANNEL_CONFLICT",
				Label: hardware.Code, Axis: axis.Code, Points: declarationHardwarePoints, Keys: keys, Detail: detail})
			// Decisive only when an identity-level channel is among them (see
			// identityMismatchKeys). This must stay inside the `else if`: a device whose
			// basis carries BOTH a foreign-profile match and an identity conflict — the
			// honest Pixel 6 fixture is exactly that — would otherwise collect two caps for
			// one fact, violating R2 and breaking the golden file.
			//
			// Measured 2026-11-27: without this line a device could edit cpuCapacity and
			// cmaTotal to values no registry entry owns, and the same hardware that scored
			// 74/D as an honest disguise scored 80/B as an unidentifiable one. The disguise
			// was not better, the verdict was lighter.
			// 内核通道被投影：这不是「值不一致」，是「内核没回答，回答的是别的东西」。
			// 它比普通的通道冲突更硬，所以单独给一个决定性上限；而且它与身份通道
			// 同时命中时只出一条上限——同一台机器只该有一个压档理由。
			//
			// 为什么压到 D：普通冲突的两种解释是「设备不对」或「厂商口径不同」，
			// 后者是可接受的误差；而文件身份对不上只有一种解释——采集时有人换了内核的答案。
			if kernelProjectionIn(conflictBasis) {
				caps = append(caps, scoreCap{Code: "DECISIVE_KERNEL_PROJECTION", Band: bandD,
					Reason: "采集时内核伪文件的身份与它声称的不一致，读数不是内核给出的：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if fileIdentityIn(conflictBasis) {
				// 文件长度与 stat 描述的对象不符：读到的不是这个路径该有的内容。
				//
				// 为什么能压档：普通冲突的两种解释是「设备不对」或「厂商口径不同」；
				// 而「stat 说 12975 字节、实际读出 12927」只有一种解释——
				// 有人在读取路径上换掉了内容，而且没改元数据。
				caps = append(caps, scoreCap{Code: "DECISIVE_FILE_IDENTITY", Band: bandD,
					Reason: "文件长度与实际读出字节数不符，读到的不是该路径描述的对象：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if foreign, policy := foreignPolicyIn(conflictBasis); foreign {
				// SELinux 策略里的厂商指纹命中了**别的**家族。
				//
				// 为什么这条能压到 D 而普通的通道冲突不能：普通冲突的两种解释是
				// 「设备不对」或「厂商口径不同」；而策略文件里的类型名是编译进
				// vendor 分区的产物，改了 init 就起不来。也就是说这条证据的
				// 失败方向只有一种——镜像本身来自另一个厂商。
				caps = append(caps, scoreCap{Code: "DECISIVE_FOREIGN_POLICY", Band: bandD,
					Reason: "SELinux 策略里的厂商指纹命中 " + policy + "，与声明的 SoC 家族不符：" +
						scoreEvidenceSummary(hardware, keys)})
			} else if identity := identityMismatchKeys(conflictBasis); len(identity) > 0 {
				caps = append(caps, scoreCap{Code: "DECISIVE_PROFILE_UNMATCHED", Band: bandD,
					Reason: "声明 SoC 已登记，但实测身份通道指向任何已登记画像之外（" +
						strings.Join(identity, "、") + "）：" + scoreEvidenceSummary(hardware, keys)})
			}
		}
		// Only the overlay channel fired: the 15-point overlay deduction below is the
		// whole price of it, and no 30-point hardware deduction is added on top.
		// Either way, name the channels that stayed unreadable (§5.1).
		if gaps, reason := scoreUnreadableKeys(hardware); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
	case "not_observed":
		decided++
		// 「这一标签没有冲突」不等于「每条通道都比过」。某条通道读不到、另一条通道给了确认时，
		// 聚合状态就是 not_observed，而缺口的出口原来只在 hit 分支——于是「GPU 族从没比过」
		// 在报告里一个字都没有。实测：5 份 glesRenderer、6 份 cpuCapacity 正是这个形状
		// （2026-12-08 审计）。这里补上同一个出口，原因码用现成的字段四态，不动分数。
		if gaps, reason := scoreUnreadableKeys(hardware); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
	default:
		undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, hardware))
	}
	// PROFILE_UNSET is published regardless of the label's aggregate state, and that is
	// deliberate. The state answers "is there a conflict?" — one confirming channel is
	// enough to answer it. This gap answers a different question: "was every registered
	// channel actually checked?" A device can be not_observed on the strength of
	// ram_dispersion alone while its capacity channel was never compared to anything,
	// and hiding that behind the aggregate state is how a reader concludes a channel was
	// verified when it was merely never evaluated.
	//
	// It is not folded into the state machine because doing so would make an unset
	// expectation look like an unanswered capture, which would drop coverage on devices
	// whose capture is perfectly fine — `sdm845` has no capacities by design.
	if keys := profileUnsetKeys(hardware); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonProfileUnset})
	}
	// Symmetric with the block above and for the same reason: the aggregate state answers
	// "is there a conflict?", this answers "was the memory channel actually comparable?".
	// A device can be not_observed on the strength of ram_dispersion or cpu_core_set while
	// every memory reading was unreadable, and hiding that behind the aggregate state is how
	// a reader concludes a channel was checked when it was merely never evaluated.
	//
	// This gap is the only visible trace of the defect it fixes. Measured 2026-11-27 on
	// c2bee523: rewriting all four memory values to `not-a-size` left value 97, band B, the
	// declaration axis at 100 and coverage at 1.00 — identical to the untouched report, gap
	// list included. So there is no "coverage will drop" fallback to lean on here; if this
	// emission is removed the defect returns in full, and
	// TestUnparseableRamIsInvisibleWithoutTheGap asserts exactly that.
	// 「读了策略但没能指认」的两种状态：单列原因码，否则它们一个字都不出现在报告里。
	undetermined = append(undetermined, policyUndecidedGaps(axis.Code, hardware)...)
	if keys := basisKeys(hardware, unparseableBasisPrefix); len(keys) > 0 {
		// 按字段分流：UNPARSEABLE_RAM 的文案是「读到内存值，但按它声明的单位读不出数」。
		// 但这条出口覆盖的不只是内存——cpu.cpuCapacity / memory.cmaTotal / glesRenderer 的
		// 垃圾值也走这里。把它们一起报成 UNPARSEABLE_RAM，会让运维去查解析器里根本不存在的那条。
		// 2026-12-08 审计（原因码错名）。
		memKeys, otherKeys := []string{}, []string{}
		for _, key := range keys {
			if strings.HasPrefix(key, "memory.") {
				memKeys = append(memKeys, key)
				continue
			}
			otherKeys = append(otherKeys, key)
		}
		if len(memKeys) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: memKeys, Reason: scoreReasonUnparseable})
		}
		if len(otherKeys) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: otherKeys, Reason: scoreReasonUnparseableValue})
		}
	}

	// 单位读懂了、数值却不可能是它声称的那个量（例如 memory.totalRam = 0.10 GiB）。
	// 它与 unparseable 分开：修法不同——那个要补解析器，这个要查采集端的单位。
	if keys := basisKeys(hardware, implausibleValuePrefix); len(keys) > 0 {
		undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
			Keys: keys, Reason: scoreReasonImplausibleRam})
	}

	// identity_conflict: two branches with very different weight. A model/device
	// disagreement means the app's own view of the hardware contradicts the boot
	// hardware — that is decisive. A SKU-only disagreement is a real finding but a
	// legitimately explainable one: on the Pixel 6 the shell and the app uid report
	// different SKUs by design, so treating it as decisive would flag an honest device.
	// The branch is decided by which pair actually disagreed, not by the label alone.
	identity, _ := scoreLabelByCode(labels, "identity_conflict")
	total++
	switch identity.State {
	case "hit":
		decided++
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
		points, code := declarationIdentityPoints, "IDENTITY_APP_UID"
		decisive := true
		if skuOnlyIdentityConflict(identity) {
			points, code, decisive = declarationIdentitySkuPoints, "IDENTITY_SKU", false
		}
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: code,
			Label: identity.Code, Axis: axis.Code, Points: points, Keys: keys, Detail: detail})
		if gaps, reason := scoreUnreadableKeys(identity); len(gaps) > 0 {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code,
				Keys: gaps, Reason: reason})
		}
		if decisive {
			caps = append(caps, scoreCap{Code: "DECISIVE_IDENTITY_APP_UID", Band: bandD, Reason: detail})
		}
	case "not_observed":
		decided++
	default:
		undetermined = append(undetermined, scoreUndeterminedFor(axis.Code, identity))
	}

	// overlay_codename: 15 points, projected from the hardware label's evidence rows.
	//
	// The deduction's Label is hardware_declaration_conflict, not "overlay_codename": an
	// overlay codename mismatch is one channel of that label (§13 F2), and the contract
	// says a channel does not become a label. Emitting "overlay_codename" here invented a
	// twelfth label name that no profile emits and no document lists — the ledger then
	// showed a label the reader could not look up anywhere else.
	overlayState, overlayKeys, overlayDetail, overlayReason := overlayCodenameState(hardware)
	// 同一条计量单位的第二条通道：镜像内部的路径互相矛盾（overlayPathConflictIn）。
	//
	// 它刻意**不开第四个单元**：分母是「这台机器上能问几个问题」，不是「我们有几个检测
	// 手段」。分母从 3 变 4 会让一台三个问题都回答了的设备覆盖率掉到 0.75，契约
	// （TestScoreDeclarationAxisHasExactlyThreeUnits）与所有历史报告的覆盖率都会跟着动，
	// 而这第二条通道回答的仍然是同一个问题——「镜像里的 overlay 证据自洽吗」。
	overlayReading := overlayEvidenceReadingOf(parameters)
	pathConflict := overlayReading.Conflict
	total++
	switch overlayState {
	case "hit":
		decided++
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "OVERLAY_CODENAME_MISMATCH",
			Label: hardware.Code, Axis: axis.Code, Points: declarationOverlayPoints,
			Keys: overlayKeys, Detail: overlayDetail})
	case "not_observed":
		decided++
	default:
		// 代号对读不到，但路径冲突是一条**正断言**：采集端已经把两条可读路径比过了。
		// 有结论就不该再报「这一格没判」——同一件事既扣了分又算作未定，读者只会得出
		// 「扣分是猜的」。不可比的那一侧改写进扣分明细，免得读者以为代号对也核过。
		if pathConflict.Hit {
			decided++
		} else {
			undetermined = append(undetermined, scoreUndetermined{Axis: axis.Code, Keys: overlayKeys, Reason: overlayReason})
		}
	}
	if pathConflict.Hit {
		detail := pathConflict.Detail
		if overlayState == "insufficient" {
			detail += "（" + strings.Join(overlayKeys, "、") + " 不可比，本条只依据镜像内路径）"
		}
		axis.Deductions = append(axis.Deductions, scoreDeduction{Code: "OVERLAY_PATH_CONFLICT",
			Label: overlayLabelName, Axis: axis.Code, Points: overlayPathConflictPoints,
			Keys: pathConflict.Keys, Detail: detail})
	}
	// 「没核成」的三种形状各说一句：只有一条可读路径、行本身没读到、证据串被截断。
	// 不扣分——它们的意义是让沉默现形，而不是给设备加罪。2026-12-08 普查：77 份活跃报告里
	// 18 份只有一条可读路径、12 份该行 UNAVAILABLE，此前账本一个字都没说。
	if gap := overlayReading.gap(); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 型号 ↔ 代号：只报缺口、不扣分。判它要一张覆盖不全的表，所以判据是单向的
	// （表里没这个型号就一个字都不说）。见 model_codenames.go。
	if gap := modelCodenameMismatch(parameters); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 身份与构建类字段的覆盖缺口（2026-12-08 盲区扫描的产出）：
	// buildId / brand / type / board / product / cpu.hardware 读不到时，
	// rom-review 与配置一致码都无法比对，而报告上一个字都没有。只记缺口、不扣分。
	if gap := identityCoverageGap(parameters, undetermined); gap != nil {
		undetermined = append(undetermined, *gap)
	}
	// 同一个读数，两档口径：表里认不出代号 → 缺口（0 分）；代号是另一台已登记型号的 → 扣 10 分。
	if deduction := modelCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}

	// 构建号里带着别的已登记代号：不需要基线，靠的是构建号自身与声明代号的自洽。
	if deduction := buildIdCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// virtual_build_markers belongs to the behavior axis and is deducted there, so the
	// 产品级代号与设备代号：只有「product 是另一台已登记机型的代号」才扣分。
	// 不比 board —— 多数 OEM 的 ro.board.platform 写的是 SoC 名（MI 8 是 sdm845），
	// 拿它跟代号比同族，等于给每台非 Pixel 机器加一条噪音（第一版就这么错了）。
	if deduction := boardProductCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// declaration axis never touches it (R2: one root cause, one hit). The frontend
	// cpu.hardware：只认「另一台已登记机型的代号」，平台名一律沉默。
	if deduction := hardwareCodenameConflict(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	}
	// pins undetermined[].reason to the four field states, so this is deliberately not
	// emitted as a fifth reason code: the reader can already see the marker in the
	// behavior ledger, and inventing a status would corrupt the reason enum.
	// timeline: is the declared security patch newer than the declared build?
	// 批 2 已把 graphics / heap / refresh / wifi / codec / sensor 六条搬进
	// declarationProbes()（顺序照抄原内联），这里不再逐条内联。
	// 注册表驱动的判据：每条判据一个声明式条目，axis 只负责遍历。
	// 新增判据往 declarationProbes() 里加一条即可，不存在「插进别人 if 分支」这种错法
	// ——本批为此踩过六次，而结构守卫只能事后抓，注册表是事前根除。
	if probeDeductions, probeGaps := runDeclarationProbes(declarationArgs{
		Parameters: parameters, Hardware: hardware, Labels: labels, Gate: gate,
		Undetermined: undetermined,
	}); len(probeDeductions) > 0 || len(probeGaps) > 0 {
		axis.Deductions = append(axis.Deductions, probeDeductions...)
		undetermined = append(undetermined, probeGaps...)
	}
	// 批 3 已把 cores / boot / appProvenance / bitness / gles / 默认分辨率 /
	// 默认刷新率 / release-api 八条搬进 declarationProbes()（顺序照抄原内联），
	// 这里不再逐条内联。
	if deduction, gap := declarationTimeline(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap != nil {
		undetermined = append(undetermined, *gap)
	}

	// freq table: does the kernel's own OPP ladder agree with the declared SoC?
	if deduction, gap := declarationFreqTable(parameters); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap != nil {
		undetermined = append(undetermined, *gap)
	}

	// attestation: does the self-reported boot chain agree with the one the attestation
	// material records? Independent of the tier decision — a device can be unverified and
	// consistent, or (in principle) verified and contradictory — so this reads the evidence
	// struct rather than the tier.
	evidence := attestationEvidence(parameters)
	// R2: a machine already convicted of being virtual is not charged again for contradicting
	// itself about its boot chain — see the guard's argument in attestationConflict.
	if deduction := attestationConflict(parameters, evidence, virtualEvidenceConfirmed(labels, parameters, gate)); deduction != nil {
		axis.Deductions = append(axis.Deductions, *deduction)
	} else if gap := attestationGap(parameters, evidence); gap != nil {
		// 没扣分不等于「核过了」：认证材料有值、而 environment.verifiedBoot 这一侧读不到时，
		// 旧实现一声不响（attestationConflict 直接 return nil，注释还写着「由轴自己的覆盖率
		// 记账」——可 verifiedBoot 不在任何 label 的 Evidence 里，根本没有谁替它记账）。
		// 2026-12-08 审计发现的 B 类：不扣分，只进缺口。
		undetermined = append(undetermined, *gap)
	}
	// The attestation gap is recorded whenever nothing was submitted for verification, and it is
	// keyed on the field the report would carry once the client transports it — that is
	// environment.attestationChain, not environment.keyProtection.
	//
	// Measured 2026-11-27, report c2bee523: the gap read
	//   declaration: environment.keyProtection → NOT_ARCHIVED
	// while the same document carried
	//   [AVAILABLE] environment.keyProtection = TEE
	// A gap that names a row the report actually archived, and calls it not-archived, contradicts
	// the evidence in its own response. An operator reading it would go looking for a collection
	// bug that does not exist, while the real hole — no chain bytes were ever sent — stayed
	// unnamed. The key below is the one the client would fill; until it does, NOT_ARCHIVED is
	// literally true of it.
	//
	// The gap still exists for the reason it was added: a tier of SELF_REPORTED must not look
	// like a quiet, unremarkable result. "We never had anything to verify" is a gap in the
	// judgement, and this package's convention is that gaps are listed.
	//
	// REJECTED and UNBOUND are deliberately NOT gaps: something *was* checked and it failed,
	// which is a finding, not a hole. Those travel on the tier note and the conflict
	// deduction if the two statements disagree.
	if evidence.State == AttestationStateAbsent {
		undetermined = append(undetermined, scoreUndetermined{
			Axis:   axis.Code,
			Keys:   []string{attestationChainParameter},
			Reason: scoreReasonAttestationUnsubmitted,
		})
	}

	finalizeScoreAxis(&axis, decided, total)
	return axis, caps, undetermined
}

// declarationTimelinePoints is the smallest weight this ledger can express, and that is the
// whole argument for it.
//
// The finding is a date that cannot be true: `system.patch` (Build.VERSION.SECURITY_PATCH)
// names a security patch *later* than the build that carries it. A ROM cannot ship a fix
// that did not exist when it was compiled. Measured on three machines (2026-11-26):
//
//	MI 8, factory build      buildTime 2021-10-28  patch 2020-12-01  → patch 11 months earlier, clean
//	LDPlayer 9               buildTime 2026-06-15  patch 2024-02-05  → patch 16 months earlier, clean
//	Samsung-shaped disguise  buildTime 2024-08-13  patch 2026-07-05  → patch 23 months *later*, contradiction
//
// Why not decisive, and why not 30 points. One device out of three is not calibration, and
// there is an innocent mechanism that produces the same shape: a vendor can push a
// patch-level OTA without rebuilding `ro.build.date`, in which case the running system
// legitimately reports a patch newer than the recorded build time. That is a real
// (if sloppy) release process, not an attack, so this must never cap a band. Five points
// keeps it visible in the ledger and in the ordering without letting a bookkeeping quirk
// decide a device's grade on its own.
//
// Five axis points is 2 published points, not 5. Deduction points are on a 0–100 scale inside
// their axis, and the total is the weight-averaged combination of the three axes
// (declaration 40 / behavior 35 / usage 25), so this costs 5 × 40/100 = 2 of the total. Ten
// would cost 4. Two points is deliberately small: the finding is a strong signal but the
// innocent explanation is real, and a number that moves four points on a suspicion invites
// people to tune it away instead of investigating it.
//
// What five points *does* do, and it is worth being explicit: R11 forbids band A as soon as
// any axis carries a deduction, so a hit costs the A band regardless of the point value. The
// weight therefore tunes the number, not the gate. That is the intended behaviour here — a
// contradictory date pair means "nothing disagreed" cannot honestly be claimed — but it means
// "low weight" must not be read as "low consequence".
const declarationTimelinePoints = 5

// declarationTimelineTolerance 是「补丁日期晚于构建日期」的合理窗口。
//
// ## 为什么从 1 天改成 90 天（2026-12-07）
//
// 旧值是一天，理由写在下面的旧注释里：时区折算可能让同一天差成两天。
// 那理由本身成立，但它假设「晚于构建日期就是不可能的」——**这个假设是错的**。
//
// 原版 Pixel 6（oriole，AP2A.240905.003.F1，真 Google 签名、rationale 未改）实测：
//
//	ro.build.date.utc                    = 2024-08-15（编译时间）
//	ro.build.version.security_patch      = 2024-09-05（补丁级别）
//	ro.build.id                          = AP2A.240905.003.F1  ← ID 里的 240905 就是 09-05
//
// 也就是：**build id 取的是它发布的补丁级别，ro.build.date 取的是编译时间。**
// 原厂机在这两者之间差 21 天是正常的，而且 id 与补丁日期是互相印证的。
// 一天容差把每一台原厂 Pixel 都判成「时间线矛盾」——扣 5 分、直接踢出 A 档。
// 诚实基准第一次跑就把它抓出来了（见 docs/DEFECT-LEDGER.md）。
//
// ## 为什么是 90 天，以及这个数的证据强度
//
// 只有**一台**原厂样本（21 天），外加一份伪装样本（buildTime 2024-08-13 / patch 2026-07-05，
// 晚 23 个月）。所以：
//
//   - 90 天必须**明显大于**已知的最大合法值（21 天），留出厂商延迟发布的余量；
//   - 90 天必须**明显小于**已知的伪装值（约 700 天），否则真信号被放过。
//
// **这是 n=1 校准，不是统计。** 再拿到 2–3 台不同厂商的原厂样本后必须重看这个数；
// 在那之前它只保证「不误报已知的那一台」，不保证「覆盖所有厂商的正常发布节奏」。
// 这条限制写在这里而不是只写在文档里，因为它下一次被改动的理由就在这里。
const declarationTimelineTolerance = 90 * 24 * time.Hour

// declarationTimeline compares system.buildTime with system.patch.
//
// It returns a deduction when the patch date is more than `declarationTimelineTolerance` after the
// build date, or a gap when either row is present but could not answer. It never does both: a
// contradiction is a finding, and the unreadable rows that accompany it are already named by the
// hardware/identity/overlay channels above.
//
// The window used to be one day, on the reasoning that reducing an instant to a calendar date can
// land one day either side of a patch date for a build finished near midnight UTC. **That reasoning
// was still true and the threshold was still wrong** — see declarationTimelineTolerance for the
// stock Pixel 6 measurement that moved it to 90 days: `ro.build.id` carries the *patch* level while
// `ro.build.date` carries the *compile* time, so a three-week gap is the normal Google release
// cadence, not a contradiction.
func declarationTimeline(parameters []Parameter) (*scoreDeduction, *scoreUndetermined) {
	rows := map[string]profileEvidence{}
	for _, parameter := range parameters {
		key := parameter.Group + "." + parameter.Key
		if key != "system.buildTime" && key != "system.patch" {
			continue
		}
		row := profileEvidence{Key: key, Status: parameter.Status, Reason: parameter.Reason}
		if parameter.Status == "AVAILABLE" && parameter.Value != nil {
			row.Value = strings.TrimSpace(*parameter.Value)
		}
		rows[key] = row
	}
	usable := func(key string) (profileEvidence, bool, bool) {
		row, ok := rows[key]
		if !ok {
			// Absent and unreadable are different facts and must not be conflated.
			//
			// Absent means the capture never carried the row at all — the ordinary case for a
			// report from a field set that predates it, and for a synthetic fixture. Calling
			// that "a gap" would put two keys into every such document and make the rule look
			// like it had looked and failed, when it never had anything to look at. When
			// *both* rows are absent the check is simply not applicable and stays silent.
			return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}, false, true
		}
		if row.Status != "AVAILABLE" || row.Value == "" ||
			strings.EqualFold(row.Value, "unknown") {
			return row, false, false
		}
		return row, true, false
	}

	buildRow, buildOK, buildAbsent := usable("system.buildTime")
	patchRow, patchOK, patchAbsent := usable("system.patch")
	if buildAbsent && patchAbsent {
		// Neither row exists: there is no timeline to check, and inventing a gap would claim
		// we tried. A real capture always carries both (Build.TIME and
		// Build.VERSION.SECURITY_PATCH are ordinary API reads).
		return nil, nil
	}
	gaps := []string{}
	// The two failure kinds are collected separately and ranked once at the end, because
	// their precedence is not the wire-status order: an unparsable row is AVAILABLE on the
	// wire, and scoreReasonRank would rank that below everything and let it be overwritten.
	// A refusal to answer outranks a value we could not interpret, which in turn outranks
	// "nothing was there".
	sawUnparsable := false
	failed := []profileEvidence{}
	unreadable := func(row profileEvidence) {
		gaps = append(gaps, row.Key)
		failed = append(failed, row)
	}
	unparsable := func() { sawUnparsable = true }

	var buildDay time.Time
	if buildOK {
		// RFC3339 carries its own offset; `.UTC()` is what makes the comparison independent
		// of the server's local zone. Dropping the offset and reading the wall-clock date
		// would shift the build day for any ROM built near midnight.
		parsed, err := time.Parse(time.RFC3339, buildRow.Value)
		if err != nil {
			buildOK = false
			unparsable()
		} else {
			year, month, day := parsed.UTC().Date()
			buildDay = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		}
	}
	if !buildOK {
		unreadable(buildRow)
	}

	var patchDay time.Time
	if patchOK {
		parsed, err := time.Parse("2006-01-02", patchRow.Value)
		if err != nil {
			patchOK = false
			unparsable()
		} else {
			patchDay = parsed.UTC()
		}
	}
	if !patchOK {
		unreadable(patchRow)
	}

	if !buildOK || !patchOK {
		// Precedence is resolved once, over the rows that actually failed: a refusal outranks
		// an uninterpretable value, which outranks an absent one. Ranking while walking the
		// rows would let whichever failure happened to be visited last win, and an unparsable
		// row carries status AVAILABLE on the wire, so it would rank below everything and be
		// overwritten by a sibling's mere absence.
		reason := ""
		for _, row := range failed {
			reason = scoreReasonRank(row.Status, reason)
		}
		if sawUnparsable && reason != "RESTRICTED" {
			reason = "UNPARSEABLE_TIMELINE"
		}
		if reason == "" || reason == "AVAILABLE" {
			reason = "UNAVAILABLE"
		}
		return nil, &scoreUndetermined{Axis: axisDeclaration, Keys: gaps, Reason: reason}
	}
	if patchDay.Sub(buildDay) <= declarationTimelineTolerance {
		return nil, nil
	}
	days := int(patchDay.Sub(buildDay).Hours() / 24)
	return &scoreDeduction{
		Code: "DECLARATION_TIMELINE_INVERSION", Label: "declaration_timeline",
		Axis: axisDeclaration, Points: declarationTimelinePoints,
		Keys: []string{"system.buildTime", "system.patch"},
		Detail: fmt.Sprintf("安全补丁日期晚于构建日期：system.patch=%s 比 system.buildTime=%s 晚 %d 天，"+
			"超出 %d 天的合理窗口；需人工确认是否厂商只推补丁而未重建构建时间",
			patchRow.Value, buildRow.Value, days, int(declarationTimelineTolerance.Hours()/24)),
	}, nil
}

// socFreqMismatchPoints prices a disagreement between the declared SoC and the kernel's own
// OPP ladder.
//
// Why it is worth more than the 10 charged for a denied firmware read: that one is the
// *absence* of an answer, and this is a positive contradiction between two independent
// kernel-level facts. Why it is worth less than the 15 charged for an overlay codename
// mismatch: that one is a direct disagreement about the same question (what device is this?),
// while this compares a declaration against a table that a vendor kernel may legitimately
// re-rate — undervolted and thermally-capped OPP tables exist, and a cluster can be fused down
// in production without the SoC changing.
//
// Why not decisive, beyond the generic "auxiliary evidence" instruction: the registry in
// socFreqTables holds two SoCs out of the six in socProfiles, both measured by hand once. A
// decisive cap resting on a two-entry hand-measured table would be a confident verdict built
// on a very thin floor. Twelve points keeps it in the ordering and out of the band gate.
const socFreqMismatchPoints = 12

// socFreqUncomparable is the reason attached when the ladder was readable but the registry
// had nothing to hold it against. It is deliberately its own code rather than one of the four
// field states: the row was AVAILABLE, and saying otherwise would misreport what happened.
const socFreqUncomparable = "SOC_FREQ_UNCOMPARABLE"

// declarationFreqTable checks the one SoC fingerprint a property-level disguise cannot reach.
//
// `cpu.cpufreqTable` is the kernel's OPP ladder, written from the device tree at boot and
// world-readable on every shipping handset. `ro.board.platform` is a string a setprop can
// rewrite in one line; the ladder is not, so the two are independent witnesses to the same
// question and disagreement between them is worth reporting.
//
// The three-state discipline matches declarationTimeline, and for the same reason: a report
// from a field set that predates the row never asked the question, so it must stay silent.
//
//   - absent / UNAVAILABLE: silence. Nothing was asked.
//   - RESTRICTED: a gap. The device was asked and refused, which is never a clean result.
//   - AVAILABLE and comparable: a verdict — deduction on disagreement, silence on agreement.
//   - AVAILABLE and not comparable: a gap, because an AVAILABLE input that produced no verdict
//     must be visible somewhere. This is the case the "AVAILABLE goes into basis or
//     undetermined" rule is actually about, and it is the case a handset with an unregistered
//     SoC lands in.
func declarationFreqTable(parameters []Parameter) (*scoreDeduction, *scoreUndetermined) {
	status, value := "", ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != "cpu.cpufreqTable" {
			continue
		}
		status = p.Status
		if p.Status == "AVAILABLE" && p.Value != nil {
			value = strings.TrimSpace(*p.Value)
		}
	}
	switch status {
	case "RESTRICTED":
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "RESTRICTED"}
	case "AVAILABLE":
		// fall through to the comparison
	case "ERROR":
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "ERROR"}
	case "UNAVAILABLE":
		// 问了、没读到。与「这一行根本不存在」（字段集更旧）是两件事：
		// 前者必须说出来，后者一个字都不说——同一条纪律在 RESTRICTED 上早就遵守了
		// （上面那条分支），在 UNAVAILABLE 上却漏了，于是语料里 17 份报告本通道问了没答，
		// 报告上却像「没这条通道」。2026-12-08 审计发现的 B 类形状。
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: "UNAVAILABLE"}
	default:
		// "" (absent)：这一行根本不在档，说明字段集比这条通道更旧。不发缺口。
		return nil, nil
	}

	// The declared SoC comes from the same resolver the hardware label uses, so this layer
	// never forms a second opinion about which chip the report claims.
	read := func(key string) string {
		for _, p := range parameters {
			if p.Group+"."+p.Key == key && p.Status == "AVAILABLE" && p.Value != nil {
				return *p.Value
			}
		}
		return ""
	}
	socID, _, known := declaredSoc(read)
	if !known {
		// No declaration, or a chip the registry has never heard of. Either way there is
		// nothing to hold the ladder against, and that is worth saying out loud: an operator
		// reading "no finding" here would otherwise assume the ladder was checked.
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: socFreqUncomparable}
	}
	compared, agree, detail := socFreqComparison(socID, value)
	if !compared {
		return nil, &scoreUndetermined{Axis: axisDeclaration,
			Keys: []string{"cpu.cpufreqTable"}, Reason: socFreqUncomparable}
	}
	if agree {
		return nil, nil
	}
	return &scoreDeduction{
		Code: "SOC_FREQ_TABLE_MISMATCH", Label: "soc_freq_table",
		Axis: axisDeclaration, Points: socFreqMismatchPoints,
		Keys:   []string{"cpu.cpufreqTable", "cpu.cpuParts"},
		Detail: detail + "；需人工确认是否为厂商改配的频率表",
	}, nil
}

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

// identityAsymmetryDetail returns the explanation of a one-sided identity pair, or "" when
// the label carries no such finding. `identityConflictEvidence` cannot report this case: it
// compares two usable values, and an asymmetry has only one.
//
// The wording matters. It must not say "tampered" — the score cannot know that. It must say
// what was observed: both sides of the same declaration were read successfully, and only one
// of them produced a value. A reader can then decide whether that is a ROM quirk or a deleted
// property.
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

// attestationConflictPoints prices a disagreement between two independently produced
// statements about the same fact: what the device's boot chain claims, and what the
// attestation material says about it.
//
// Why fifteen, and not the thirty charged for a hardware-profile conflict: this is one
// property pair, not a whole profile moving. Why not fewer: unlike DECLARATION_TIMELINE at
// five, the two witnesses here are supposed to be *independent* — ro.boot.flash.locked is a
// property a root can rewrite, while the attestation rootOfTrust comes out of a
// TEE-signed certificate. Disagreement between them means one side was edited, and which
// side is not something this rule has to know.
//
// Not decisive, and the reason is the same one that keeps FIRMWARE_READ_DENIED and
// FRESH_BOOT_ON_AGED_ROM non-decisive: an unlocked bootloader is not a fake device. A user
// who unlocks their own phone and flashes a custom ROM produces exactly this pair, and the
// band already carries the consequence (R11), so a D-grade verdict would be a claim the
// evidence does not support.
const attestationConflictPoints = 15

// attestationConflict compares the device's self-reported boot state against the boot state
// recorded in the attestation material, and reports a disagreement.
//
// ## Which pair, and why this pair
//
// `environment.verifiedBoot` is derived from ro.boot.verifiedbootstate — a property, so it is
// exactly what an attestation chain exists to distrust. The attestation material's
// verifiedBootState comes from the KeyDescription's rootOfTrust, signed by the TEE. Comparing
// them is the one cross-check available without transporting the chain: a property edit that
// turns an orange bootloader green is invisible to the property pair (verifiedBoot/flashLock
// are both writable) but shows up here.
//
// The comparison is deliberately *one-directional*. `Verified` on the certificate side
// against `green` on the property side is agreement and is silent. `Unverified`/`SelfSigned`/
// `Failed` on the certificate side against a property claiming `green` is the conflict worth
// reporting. The reverse — a locked property with an Unverified certificate — is also a
// conflict, because a locked bootloader cannot produce an unverified attestation. What this
// rule never does is treat agreement as proof that the certificate was authentic: this is a
// consistency check over two self-authored strings, and the tier is what says whether
// anything was actually verified.
//
// ## R2
//
// It does not overlap with any existing code. Nothing else in this package reads
// environment.verifiedBoot or the attestation boot state — verified by grep across score.go,
// virtual_evidence.go, hardware_facts.go and identity_consistency.go before this was written —
// so there is no second code that could charge the same root cause. It is also deliberately
// NOT folded into the tier logic: the tier answers "was this verified", this answers "do two
// statements agree", and a device can legitimately be both unverified and consistent.
//
// The three-state discipline matches declarationTimeline and declarationFreqTable:
//
//   - certificate boot state absent or not parsed: silence. Nothing to compare.
//   - property absent: silence. Nothing to compare against.
//   - both present and disagreeing: a deduction.
//
// `alreadyPriced` carries R2, and it is the same guard firmwareReadDeniedDeductions uses: when
// the machine has already been convicted of being virtual, its boot-state disagreement is a
// symptom of that same cause rather than an independent lie. An emulator that reports green
// while its software-rooted certificate says Unverified is contradicting itself *because* it is
// an emulator; charging both VIRTUAL_BUILD_MARKERS (35, behavior, decisive) and this would price
// one root cause twice, which R2 forbids. There is no information lost: a decisive cap has
// already taken the device to band D.
func attestationConflict(parameters []Parameter, evidence AttestationEvidence, alreadyPriced bool) *scoreDeduction {
	if alreadyPriced {
		return nil
	}
	certified := evidence.VerifiedBootState
	source := "认证材料记录"
	if certified == "" {
		// Nothing was verified. Fall back to the boot state the device's own probe read out
		// of its certificate, and say so in the detail: that value is device-authored, so
		// the deduction it produces is a self-contradiction finding, not a proof of
		// tampering. Without this fallback the rule could never fire, because no capture
		// transports a chain — and a rule that cannot fire is the defect this task exists
		// to remove.
		certified = evidence.ClaimedBootState
		source = "设备自述的认证记录"
	}
	if certified == "" {
		return nil
	}
	claimed := ""
	for _, p := range parameters {
		if p.Group+"."+p.Key != "environment.verifiedBoot" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			// Asked and refused is a gap, not a conflict, and it is reported by the
			// axis's own coverage accounting. Refusing to answer is not lying.
			return nil
		}
		claimed = strings.ToLower(strings.TrimSpace(*p.Value))
	}
	if claimed == "" {
		return nil
	}

	// green/orange/yellow are the ro.boot.verifiedbootstate vocabulary; the certificate side
	// uses Verified/SelfSigned/Unverified/Failed.
	claimsLocked, claimsOpen, _ := propertyBootVocabulary(claimed)

	certifiedLocked, certifiedOpen, certificateKnown := certificateBootVocabulary(certified)
	_ = certificateKnown

	switch {
	case claimsLocked && certifiedOpen:
		return &scoreDeduction{
			Code: "ATTESTATION_CONFLICT", Label: "attestation_conflict",
			Axis: axisDeclaration, Points: attestationConflictPoints,
			Keys: []string{"environment.verifiedBoot", "environment.keyProtection"},
			Detail: "设备自述 verifiedBoot=" + claimed + "（声称启动链已验证），但" + source +
				"的 verifiedBootState=" + certified +
				"，两者矛盾：属性可以改写，认证记录不会跟着改",
		}
	case claimsOpen && certifiedLocked:
		return &scoreDeduction{
			Code: "ATTESTATION_CONFLICT", Label: "attestation_conflict",
			Axis: axisDeclaration, Points: attestationConflictPoints,
			Keys: []string{"environment.verifiedBoot", "environment.keyProtection"},
			Detail: "设备自述 verifiedBoot=" + claimed + "（声称启动链未验证），但" + source +
				"的 verifiedBootState=" + certified +
				"，两者矛盾：锁定的启动链不可能产生未验证的认证记录",
		}
	}
	return nil
}

// attestationGap 回答「认证通道这次到底核过没有」。
//
// 只在**认证材料侧有值、而属性侧（environment.verifiedBoot）读不到**时出声：
// 那是「一条证据在那儿，另一条没读到」，读者必须知道它没比成。
//
// 两种情况仍然保持沉默，因为它们是诚实的：
//   - 没有任何认证材料（绝大多数报告没带链）：这条通道压根没得比，
//     层级字段（evidenceTier=SELF_REPORTED）已经说清，再报一条缺口只是噪音；
//   - 两侧都有值：那由 attestationConflict 负责，比得上就扣分、比不上的情形它也自己覆盖。
func attestationGap(parameters []Parameter, evidence AttestationEvidence) *scoreUndetermined {
	// (c) 双方都有值、但证书那侧的取值落在词表之外：`attestationConflict` 认不出它，
	// 于是两个 case 都不命中、返回 nil —— 报告上既无扣分也无缺口，读者只能认为「比过了」。
	// 认不出的取值不是「一致」，得说出来。词表用 certificateBootVocabulary（唯一一份定义）。
	if _, _, known := certificateBootVocabulary(evidence.VerifiedBootState); evidence.VerifiedBootState != "" && !known {
		return &scoreUndetermined{Axis: axisDeclaration,
			Keys:   []string{"environment.keyProtection"},
			Reason: scoreReasonUnparseableValue}
	}
	if evidence.VerifiedBootState == "" && evidence.ClaimedBootState == "" {
		return nil
	}
	keys := []string{"environment.verifiedBoot"}
	for _, p := range parameters {
		if p.Group+"."+p.Key != "environment.verifiedBoot" {
			continue
		}
		if p.Status == "AVAILABLE" && p.Value != nil && strings.TrimSpace(*p.Value) != "" {
			return nil
		}
		reason := p.Status
		if reason == "" || reason == scoreReasonNotArchived {
			reason = scoreReasonNotArchived
		}
		return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: reason}
	}
	// 行根本不在档：认证材料有值却没有对照物——同样是「没比成」，写清是哪一侧缺席。
	return &scoreUndetermined{Axis: axisDeclaration, Keys: keys, Reason: scoreReasonNotArchived}
}

// propertyBootVocabulary / certificateBootVocabulary 是两个词表的**唯一一份**定义。
//
// 2026-12-08 抽出来的理由：attestationConflict 里原本是四行内联字面量比较，而
// attestationGap 需要回答「证书那侧的取值认不认识」。若在缺口那边再抄一份词表，
// 就是第二份实现——本仓库 J 类缺陷的典型进路。现在两边共用同一份。
//
// 词表不同源：属性侧是 ro.boot.verifiedbootstate 的 green/orange/yellow/red；
// 证书侧是 Verified/Unverified/SelfSigned/Failed 的多种拼写。两套不能混用。
func propertyBootVocabulary(state string) (locked, open, known bool) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "green":
		return true, false, true
	case "orange", "yellow":
		return false, true, true
	case "red":
		// red = 验证失败。既不是「已锁」也不是「未锁」，但它是**认识**的取值，
		// 所以 known=true、locked/open 都为 false，交给上层决定怎么用。
		return false, false, true
	}
	return false, false, false
}

func certificateBootVocabulary(state string) (locked, open, known bool) {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "verified":
		return true, false, true
	case "unverified", "self_signed", "selfsigned", "failed":
		return false, true, true
	}
	return false, false, false
}
