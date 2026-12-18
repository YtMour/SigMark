// 证据档位：一份报告的结论建立在哪种强度的证据上（自述 / 部分存证 / 已存证）。
//
// 从 score.go 拆出。这一块在 /7 之后不再信任设备自己写的那句话，改为一律过
// attestationEvidence() 与 tierForState()。它是一根与 band 无关的独立判断，
// 和评分主流程挤在一起时容易被当成「分数的一部分」——那正是 /7 要否掉的理解。
//
// 2026-12-09 二次拆分：本文件只留**类型与档位判定**（状态 → 档位是一条政策映射，
// 四个分支就是全部政策），参数读取与状态组装搬到 score_evidence_tier_evidence.go。
// 拆的理由不是行数：原 attestationEvidence 一个函数里同时放了「读参数」「解 base64」
// 「验签」「判状态」四件事，而「拒绝是粘性的」这条纪律只在那段读循环中间出现一次，
// 改动它的人字面上看不见它。分开之后，粘性纪律只存在于 readAttestationInputs 一处，
// 档位政策只存在于 tierForState 一处，两边各自可读、各自可测。
package main

// Evidence tier values. Ordered from weakest to strongest.
const (
	// TierSelfReported: every conclusion rests on values the device itself reports
	// (properties, Build.*, /proc reads). An attacker who controls the ROM controls all of it.
	TierSelfReported = "SELF_REPORTED"
	// TierPartiallyAttested: at least one conclusion rests on a channel that is expensive
	// to author, but the chain was not verified end-to-end.
	TierPartiallyAttested = "PARTIALLY_ATTESTED"
	// TierAttested: a chain was submitted, its signatures verified under the Google
	// hardware root, and it was bound to this capture. Only then can we say a claim came
	// from outside the device's own property store.
	TierAttested = "ATTESTED"
)

// Attestation evidence states. These are the three cases the tier must never collapse:
// "nothing was submitted", "something was submitted and did not verify", and "it verified
// but is not bound to this capture". A single boolean cannot express them, and an earlier
// version of this file used one — a substring match on a Chinese sentence the App wrote,
// which meant the ATTESTED tier was awarded on the device's own say-so.
const (
	// AttestationStateAbsent: the capture never carried attestation material. This is the
	// state of every report filed before the chain was transported, and of any device whose
	// Key Attestation probe failed outright.
	AttestationStateAbsent = "NOT_SUBMITTED"
	// AttestationStateRejected: material was submitted and the verifier refused it. This
	// is a positive finding about the evidence, not an absence of evidence.
	AttestationStateRejected = "REJECTED"
	// AttestationStateUnbound: the chain verified, but no challenge was available to bind
	// it to this capture (absent or undecodable), so the statement stands on its own. A
	// replayed chain from another device looks exactly like this. A challenge that IS
	// present and mismatches is a different shape: the verifier compares it and refuses,
	// which prices as REJECTED with CHALLENGE_MISMATCH, not Unbound.
	AttestationStateUnbound = "UNBOUND"
	// AttestationStateVerified: verified against the Google hardware root AND bound to
	// this capture. The only state that supports ATTESTED.
	AttestationStateVerified = "VERIFIED"
)

// AttestationEvidence is what the tier decision rests on, kept structured so the report
// can show *why* a device did or did not reach ATTESTED. It is filled by
// attestationEvidence (score_evidence_tier_evidence.go) and consumed by evidenceTier.
type AttestationEvidence struct {
	// State is one of the AttestationState* constants.
	State string
	// Claimed is the root the device's own summary named, for comparison against what
	// the verifier found. It is recorded, never trusted.
	Claimed string
	// RootKind is the verifier's answer, or "" when nothing was verified.
	RootKind string
	// RootFingerprint is the verifier's root fingerprint (sha256 of the root cert's DER,
	// first 16 hex chars), or "" when nothing was verified. It is the chain's hardware
	// identity: the S-board's cross-asset check asks "is the same hardware playing two
	// roles?" and this is the only hardware-bound answer in the report.
	RootFingerprint string
	// Reason is the verifier's failure reason, or "" when it did not fail.
	Reason string
	// ChallengeChecked reports whether a challenge was compared at all. It is separate
	// from State because "verified with no challenge check" is a weaker result than
	// "verified and bound", and a reader must be able to tell them apart.
	ChallengeChecked bool
	// SecurityLevel and VerifiedBootState are the verified certificate's own statements,
	// empty when nothing was verified.
	SecurityLevel     string
	VerifiedBootState string
	// ClaimedBootState is the boot state the device's own summary reported, parsed from the
	// keyProtection text ("verifiedBootState=Unverified"). It is device-authored, so it is
	// not evidence of anything — but it was read out of a TEE-signed certificate on the
	// device, which makes it an independent witness from ro.boot.verifiedbootstate even
	// though neither side is verified here.
	//
	// It exists because the conflict rule would otherwise be unreachable: VerifiedBootState
	// is only populated once a chain has been verified, and no capture carries a chain yet.
	// A rule that cannot fire is indistinguishable from a rule that never ran, so the
	// comparison uses this weaker-but-live value and labels which one it used.
	ClaimedBootState string
	// Detail is a human-readable sentence for the report.
	Detail string
}

func evidenceTierLabel(tier string) string {
	switch tier {
	case TierAttested:
		return "含已验签的硬件证据"
	case TierPartiallyAttested:
		return "含认证材料，但未验签"
	default:
		return "仅设备自述"
	}
}

// evidenceTier derives the evidence tier from what the capture actually contains, and
// returns the structured evidence alongside it so the report can explain the decision.
//
// Design constraints, each learned the hard way:
//
//  1. Missing evidence must NOT read as weak evidence *and* must NOT read as strong.
//     A capture with no attestation material at all is SELF_REPORTED, never ATTESTED.
//  2. Only a chain that verified under the Google hardware root AND is bound to this
//     capture reaches ATTESTED. Everything else is capped below it, and the cap is
//     visible: the state and reason travel with the tier.
//  3. This never changes Value or Band. It is a separate axis of meaning: Band says
//     "how suspicious", tier says "how much of this rests on something the device could
//     not author".
//
// The previous version of this function returned ATTESTED on a substring match against a
// sentence the App wrote. That is gone; see attestationEvidence for what replaced it and why
// a substring is not evidence.
func evidenceTier(parameters []Parameter) (string, string) {
	tier := tierForState(attestationEvidence(parameters).State)
	return tier, evidenceTierLabel(tier)
}

// tierForState is the whole mapping from what was proven to what the report may claim, in
// one place so that a test can assert it without going through a fixture.
//
// It is a separate function from evidenceTier because the two questions are separate: which
// state applies is a fact about the evidence, and what tier that state supports is a policy
// decision. Keeping the policy in one four-line switch means the only way to make ATTESTED
// reachable from a new state is to edit that switch, which is a visible change.
func tierForState(state string) string {
	switch state {
	case AttestationStateVerified:
		return TierAttested
	case AttestationStateRejected, AttestationStateUnbound:
		// The device supplied attestation material and it did not establish what it
		// claimed. That is still more than a setprop author produces — a malformed or
		// foreign-rooted chain is not cheap to make — but it is explicitly NOT verified,
		// and the label says so rather than leaving a bare tier to be misread.
		return TierPartiallyAttested
	default:
		// Absent. The device may well have claimed a Google hardware root in its summary;
		// without a chain to check, that claim is self-report and is priced as such.
		return TierSelfReported
	}
}
