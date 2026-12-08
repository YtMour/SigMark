// 声明轴的证明（attestation）通道：设备自述的启动状态 vs 认证材料里的启动状态。
//
// ## 为什么单独一份文件
//
// 这一段是声明轴里唯一会被**别处的结论**一票否决的地方（alreadyPriced：机器已经被判成
// 虚拟时，它的启动状态自相矛盾只是同一个根因的症状，不是第二条独立的谎）。它也是唯一
// 拥有两套词表的地方（属性侧 green/orange/yellow/red、证书侧 Verified/SelfSigned/…）。
// 这两件事都必须在读者看「扣分」两个字之前就知道，所以它们不和别的东西挤在一起。
//
// ## 为什么词表与缺口判定放在一起
//
// attestationGap 要回答「证书那侧的取值认不认识」，而认得认不得由 certificateBootVocabulary
// 定义。两份定义分开写就等于让「矛盾判定」和「缺口判定」各有一套词表——本仓库 J 类缺陷
// 的典型进路（第二份实现）。同一个理由也把已废弃的「在缺口那边再抄一遍字面量」挡在外面：
// 词表在这里只有一份，改它的时候两边的行为一起动。
package main

import "strings"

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
