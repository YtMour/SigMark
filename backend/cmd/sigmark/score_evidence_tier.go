// 证据档位：一份报告的结论建立在哪种强度的证据上（自述 / 部分存证 / 已存证）。
//
// 从 score.go 拆出。这一块在 /7 之后不再信任设备自己写的那句话，改为一律过
// attestationEvidence() 与 tierForState()。它是一根与 band 无关的独立判断，
// 和评分主流程挤在一起时容易被当成「分数的一部分」——那正是 /7 要否掉的理解。
package main

import (
	"encoding/base64"
	"strings"
)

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
	// AttestationStateUnbound: the chain verified, but the challenge did not match, so the
	// statement cannot be tied to this capture. A replayed chain from another device looks
	// exactly like this.
	AttestationStateUnbound = "UNBOUND"
	// AttestationStateVerified: verified against the Google hardware root AND bound to
	// this capture. The only state that supports ATTESTED.
	AttestationStateVerified = "VERIFIED"
)

// AttestationEvidence is what the tier decision rests on, kept structured so the report
// can show *why* a device did or did not reach ATTESTED. It is filled by
// attestationEvidence below and consumed by evidenceTier.
type AttestationEvidence struct {
	// State is one of the AttestationState* constants.
	State string
	// Claimed is the root the device's own summary named, for comparison against what
	// the verifier found. It is recorded, never trusted.
	Claimed string
	// RootKind is the verifier's answer, or "" when nothing was verified.
	RootKind string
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

// attestationChainParameter is the wire key that carries the certificate chain, when a
// capture includes one. It is deliberately NOT in the protocol allowlist yet: the App does
// not transport the chain, so a report cannot carry this field today, and adding it to the
// allowlist without the client half would reject every report that omitted it or accept a
// field nothing fills.
//
// Reading it anyway is what makes the wiring real rather than decorative: the moment a
// future field set adds this key (client + allowlist + registry together), the tier starts
// using verified evidence with no change here. Until then every capture resolves to
// AttestationStateAbsent, which is the truth, and the report says so out loud.
const attestationChainParameter = "environment.attestationChain"

// attestationChallengeParameter 与链成对。字段集 31 起进白名单；在此之前
// ExpectedChallenge 恒为 nil，任何采集最多只能到 Unbound。
const attestationChallengeParameter = "environment.attestationChallenge"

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

// attestationEvidence extracts the attestation material from a capture and decides which
// of the four AttestationState* cases applies.
//
// ## Why this replaced a substring match
//
// The previous implementation read environment.keyProtection's detail text and returned
// ATTESTED when it contained "信任根=Google 硬件认证根". That sentence is written by the App,
// on the device, from a string comparison of the certificate's issuer name against the text
// "Key Attestation CA". So the tier asserted "hardware-signed evidence" on the strength of
// the device's own claim — exactly the property an attestation chain exists to escape. Any
// ROM that emitted that sentence reached ATTESTED with no chain at all.
//
// ## What it does now
//
//  1. If the capture carries chain bytes (attestationChainParameter), the chain is run
//     through VerifyAttestationChain. Trusted + Google hardware root + challenge match is
//     the only path to AttestationStateVerified. A failure is AttestationStateRejected with
//     the verifier's reason preserved; a chain that verifies but is not bound to this
//     capture is AttestationStateUnbound.
//  2. If the capture carries no chain, the state is AttestationStateAbsent — regardless of
//     how confident the device's own summary sounds. The summary is still parsed, into
//     AttestationEvidence.Claimed, because "the device claimed a Google root and submitted
//     nothing" is a useful thing for a reviewer to see. It just cannot buy a tier.
//
// The three states are distinct on the wire because the tier decision must be able to say
// "we could not look" (absent), "we looked and it is wrong" (rejected) and "it is right but
// belongs to another capture" (unbound) — the collapse of those three into one boolean is
// the defect this whole change is about.
func attestationEvidence(parameters []Parameter) AttestationEvidence {
	var chain, challenge string
	var summary string
	var haveChain, haveChallenge bool
	// A refusal is sticky. A capture that carries a RESTRICTED row and an AVAILABLE row for the
	// same key must not be read generously — the refusal is the one fact that must never be
	// dropped, which is the same rule parameterStatus follows elsewhere in this file. Without
	// this flag, a later AVAILABLE row would silently overwrite the denial.
	var refused bool
	for _, p := range parameters {
		switch {
		case p.Group+"."+p.Key == attestationChainParameter:
			if p.Status != "AVAILABLE" {
				refused = true
				continue
			}
			if p.Value != nil {
				chain, haveChain = *p.Value, true
			}
		case p.Group+"."+p.Key == attestationChallengeParameter:
			// 挑战值只做「记录」，真正的消费校验在 submit 里做（那里有 db 与 ctx）。
			// 这里保留读取，是因为离线校验（evidence-verify / romcheck）没有 db，
			// 仍然需要把挑战值带进验签，只是无法判断它是否服务端下发。
			if p.Status != "AVAILABLE" {
				refused = true
				continue
			}
			if p.Value != nil {
				challenge, haveChallenge = *p.Value, true
			}
		case p.Key == "keyProtection":
			if p.Value != nil {
				summary = *p.Value
			}
			if p.Note != "" {
				summary += "\x00" + p.Note
			}
		}
	}
	if refused {
		haveChain = false
	}

	evidence := AttestationEvidence{State: AttestationStateAbsent}
	// The claim is recorded even when no chain is submitted: it is what the device said,
	// and comparing it to a verified result is the point of ATTESTATION_CONFLICT below.
	switch {
	case strings.Contains(summary, "信任根=Google 硬件认证根"):
		evidence.Claimed = AttestationRootGoogleHardware
	case strings.Contains(summary, "信任根=软件认证根"):
		evidence.Claimed = "SOFTWARE"
	case strings.Contains(summary, "信任根=非 Google 根"):
		evidence.Claimed = "OEM"
	}
	// The boot state the device read out of its own certificate. Recorded the same way:
	// useful for the conflict cross-check, never counted as verified.
	evidence.ClaimedBootState = summaryBootState(summary)

	// 线上格式是 base64 的单行字符串（字段值不能含换行），而验证器要的是 DER 字节。
	// 解码失败时**不要**退回原文去验：那会把一段乱码当成"链"喂进解析器，
	// 得到一个 PARSE_FAILED，看起来像"链是假的"。宁可显式说"这段值不是链"。
	var chainBytes []byte
	if haveChain {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(chain))
		if err != nil {
			evidence.State = AttestationStateRejected
			evidence.Reason = AttestationReasonParseFailed
			evidence.Detail = "attestationChain 不是合法 base64，无法当作证书链验签。"
			return evidence
		}
		chainBytes = decoded
	}

	if !haveChain || !AttestationChainSubmitted(chainBytes) {
		// No material to verify. Say so plainly rather than inferring a tier from a
		// sentence the device authored.
		evidence.Detail = "本次采集没有提交可用于验签的证书链，认证结论只能算设备自述。"
		if evidence.Claimed == AttestationRootGoogleHardware {
			evidence.Detail = "本次采集没有提交可用于验签的证书链，" +
				"但设备自述信任根为 Google 硬件认证根——这一句是设备自己写的，未经验签，不能作为证据。"
		}
		return evidence
	}

	// 字段集 31 起，挑战值随链一起传输。有挑战值才可能到 Verified：
	// 只验签名只能证明「这条链是真的」，不能证明「它是这次采集的」。
	var expectedChallenge []byte
	if haveChallenge {
		decoded, err := base64.StdEncoding.DecodeString(challenge)
		if err != nil {
			// 挑战值解不开时不要猜：显式记为未绑定，而不是当作没有挑战值放行。
			evidence.State = AttestationStateUnbound
			evidence.Reason = AttestationReasonParseFailed
			evidence.Detail = "挑战值不是合法 base64，无法确认这条链属于本次采集。"
			return evidence
		}
		expectedChallenge = decoded
	}
	result := VerifyAttestationChain(chainBytes, AttestationOptions{
		ExpectedChallenge: expectedChallenge,
	})
	evidence.RootKind = result.RootKind
	evidence.Reason = result.Reason
	evidence.ChallengeChecked = result.ChallengeChecked
	evidence.SecurityLevel = result.SecurityLevel
	evidence.VerifiedBootState = result.VerifiedBootState

	if !result.Trusted {
		evidence.State = AttestationStateRejected
		evidence.Detail = "提交了认证证书链，但验签失败（" + result.Reason + "，失败阶段 " +
			result.FailedAt + "）。这是对证据本身的否定，不是「没读到」。"
		return evidence
	}
	if result.RootKind != AttestationRootGoogleHardware {
		evidence.State = AttestationStateRejected
		evidence.Detail = "证书链自洽，但信任根不是 Google 硬件认证根（" + result.RootKind +
			"），无法据此认定硬件签名证据。"
		return evidence
	}
	if !result.ChallengeChecked {
		// Verified, but nothing ties the statement to this capture. A chain copied from
		// another device would pass every signature check above.
		evidence.State = AttestationStateUnbound
		evidence.Detail = "证书链验签通过，但本次采集没有挑战值可比对，" +
			"无法确认这份声明属于本次采集（可能是从别的设备抄来的）。"
		return evidence
	}
	evidence.State = AttestationStateVerified
	evidence.Detail = "证书链验签通过并绑定本次采集，信任根为 Google 硬件认证根。"
	return evidence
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
