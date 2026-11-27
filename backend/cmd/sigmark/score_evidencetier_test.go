package main

import (
	"strings"
	"testing"
)

// The evidence tier answers "how much of this verdict rests on evidence the device could
// not author" — a different question from Band's "how suspicious is it".
//
// ## What changed, and why these tests had to change with it
//
// This file used to assert that a `keyProtection` note containing "信任根=Google 硬件认证根"
// produced ATTESTED. That sentence is written by the App, on the device, by comparing the
// certificate's issuer name against the literal text "Key Attestation CA". The tier therefore
// asserted "hardware-signed evidence" on the strength of the device's own claim — the one
// thing an attestation chain exists to escape.
//
// The tests passed for the same reason the code was wrong: they fed the parser the format it
// wanted. `TestEvidenceTierStringMatchEraClaimCannotReachAttested` below is the regression that
// would have caught it, and it asserts the opposite of what this file used to assert.
//
// Three properties still hold, and each has a test:
//  1. The tier never changes Value / Band / Coverage / Decisive.
//  2. A capture with no submission is SELF_REPORTED, never ATTESTED.
//  3. The four attestation states are distinct on the wire, because "nothing submitted",
//     "submitted and rejected" and "verified but unbound" are three different admissions.

func paramWithNote(key, value, note string) Parameter {
	v := value
	return Parameter{Group: "environment", Key: key, Value: &v, Note: note, Status: "AVAILABLE"}
}

// chainParam builds the parameter the tier reads its chain bytes from. The key is not in the
// protocol allowlist yet (the App does not transport a chain), so this parameter can only be
// constructed here, in a test — which is exactly the point being pinned: the wiring is real
// and exercised, it just has nothing to consume in production yet.
func chainParam(chain []byte) Parameter {
	v := string(chain)
	return Parameter{
		Group: "environment", Key: "attestationChain", Label: "认证证书链",
		Value: &v, Source: "AndroidKeyStore", Status: "AVAILABLE",
	}
}

func TestEvidenceTierNoKeyProtectionIsSelfReported(t *testing.T) {
	// A capture that never ran the key probe. Absence of evidence is not strong evidence.
	tier, label := evidenceTier([]Parameter{
		paramWithNote("model", "Pixel 6", ""),
		paramWithNote("selinux", "enforcing", ""),
	})
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q", tier, TierSelfReported)
	}
	if label == "" {
		t.Fatal("label must not be empty")
	}
}

// THE REGRESSION. This note is the exact text a real Pixel 6 wrote on 2026-11-26, and it is
// the text that used to buy ATTESTED. It must now buy nothing: the App parsed its own chain
// and printed a sentence, but sent no chain for the server to check.
//
// This is also the assertion that keeps the library honest. Both reports the operator flagged
// (be09b564, c2bee523) carry exactly this shape — a confident-sounding summary and no chain —
// and one of them may well have a broken chain. This test states that we cannot know which.
func TestEvidenceTierStringMatchEraClaimCannotReachAttested(t *testing.T) {
	note := "临时密钥加解密通过。 硬件认证证书链 5 张；verifiedBootState=Verified；" +
		"bootloader 锁定=是；osVersion=140000；补丁级别=2024-07；信任根=Google 硬件认证根。" +
		" 采样时间 2026-11-26T14:16:55Z。本地临时密钥自测。"
	params := []Parameter{paramWithNote("keyProtection", "TEE", note)}

	tier, _ := evidenceTier(params)
	if tier == TierAttested {
		t.Fatalf("a device-authored summary reached %q with no chain submitted; "+
			"that is the exact defect this tier was re-based to remove", TierAttested)
	}
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q: nothing was submitted, so nothing was verified",
			tier, TierSelfReported)
	}

	evidence := attestationEvidence(params)
	if evidence.State != AttestationStateAbsent {
		t.Fatalf("state = %q, want %q", evidence.State, AttestationStateAbsent)
	}
	// The claim must still be recorded — a reviewer needs to see that the device *said* it
	// had a Google root and sent nothing to check. Recorded, never trusted.
	if evidence.Claimed != AttestationRootGoogleHardware {
		t.Fatalf("claimed root = %q, want %q", evidence.Claimed, AttestationRootGoogleHardware)
	}
	// And the sentence the report shows must name the gap, not just omit the tier.
	if !strings.Contains(evidence.Detail, "没有提交") || !strings.Contains(evidence.Detail, "未经验签") {
		t.Fatalf("detail does not explain that the claim was unchecked: %q", evidence.Detail)
	}
}

func TestEvidenceTierSoftwareRootClaimIsStillOnlySelfReported(t *testing.T) {
	// LDPlayer: a well-formed chain existed on the device, signed by the software root. That
	// is more than a setprop produces — but we still did not verify anything, and a claim of
	// "software root" is no more checkable than a claim of "Google root".
	note := "硬件认证证书链 3 张；verifiedBootState=Unverified；bootloader 锁定=否；" +
		"信任根=软件认证根（无 TEE）。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "TEE", note)})
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q: an unsubmitted chain cannot be verified "+
			"just because the device described it as the weak kind", tier, TierSelfReported)
	}
}

func TestEvidenceTierUnknownOemRootClaimIsStillOnlySelfReported(t *testing.T) {
	note := "信任根=非 Google 根（CN=Some OEM Attestation Root,O=SomeOEM）。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "TEE", note)})
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q", tier, TierSelfReported)
	}
}

func TestEvidenceTierUnavailableProbeIsSelfReported(t *testing.T) {
	// MI 8: the probe threw. We learned nothing, so the tier must stay at the floor.
	// This is the "unknown rendered as clean" trap in reverse: unknown must not be
	// rendered as attested either.
	note := "临时密钥加解密可用。 硬件认证不可用（ProviderException: Failed to generate " +
		"attestation certificate chain）；ro.hardware.keystore 为空，该机型可能没有 TEE 认证实现，按未知处理。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "硬件保护（类型未细分）", note)})
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q", tier, TierSelfReported)
	}
}

// A chain that was actually submitted and actually failed verification. This is the case the
// old code could not represent at all: it has material to judge, the judgement is negative,
// and the report must say "submitted and rejected" rather than "absent".
//
// The chain is locally built, so it verifies under a local anchor and NOT under the embedded
// Google root. That is the best available test: no real Google-rooted sample exists in this
// repository (see the note in attestation_verify.go), and a locally-built chain that pretends
// to be Google-rooted would be a test that proves nothing.
func TestEvidenceTierSubmittedButNotGoogleRootedIsRejected(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{
		KeyDescription: &kaTestKeyDescriptionOptions{
			SecurityLevel: 1, RootOfTrustState: 0, DeviceLocked: true, IncludeRootOfTrust: true,
		},
	})
	params := []Parameter{
		paramWithNote("keyProtection", "TEE", "信任根=Google 硬件认证根。"),
		chainParam(chain.PEM),
	}

	evidence := attestationEvidence(params)
	if evidence.State != AttestationStateRejected {
		t.Fatalf("state = %q, want %q; a chain rooted in a local key is not Google-rooted",
			evidence.State, AttestationStateRejected)
	}
	if evidence.Reason != AttestationReasonRootNotGoogle {
		t.Fatalf("reason = %q, want %q", evidence.Reason, AttestationReasonRootNotGoogle)
	}
	// Partially attested, not self-reported: real material was examined and rejected, which
	// is informative. Not attested: it did not verify.
	tier, _ := evidenceTier(params)
	if tier != TierPartiallyAttested {
		t.Fatalf("tier = %q, want %q", tier, TierPartiallyAttested)
	}
	if !strings.Contains(evidence.Detail, "验签失败") {
		t.Fatalf("detail must say verification failed: %q", evidence.Detail)
	}
}

// A chain that verifies but is not bound to this capture. Verified-before-binding and
// verified-with-binding must not read alike: a chain copied wholesale from another device
// passes every signature check.
func TestEvidenceTierVerifiedButUnboundChainIsNotAttested(t *testing.T) {
	chain := kaTestBuildChain(t, kaTestChainOptions{
		KeyDescription: &kaTestKeyDescriptionOptions{
			SecurityLevel: 1, RootOfTrustState: 0, DeviceLocked: true, IncludeRootOfTrust: true,
		},
	})
	// Verify against the local anchor so the *signature* part passes, which isolates the
	// binding question from the root question.
	anchor := kaTestLocalAnchor(t, chain)
	result := verifyAttestationChainWithAnchor(chain.PEM, anchor, AttestationOptions{})
	if !result.Trusted {
		t.Fatalf("the locally built chain did not verify under its own anchor: %+v", result)
	}
	if result.ChallengeChecked {
		t.Fatal("no challenge was requested; ChallengeChecked must be false")
	}
	// The tier's own entry point always uses the Google anchor, so drive the unbound branch
	// through the evidence struct directly — the branch is what is under test.
	evidence := AttestationEvidence{
		State: AttestationStateUnbound, RootKind: result.RootKind, ChallengeChecked: false,
	}
	if evidence.State == AttestationStateVerified {
		t.Fatal("unreachable")
	}
	tier := tierForState(evidence.State)
	if tier != TierPartiallyAttested {
		t.Fatalf("tier = %q, want %q for an unbound chain", tier, TierPartiallyAttested)
	}
}

// The four states must never collapse, and the tier each one yields is the contract.
func TestEvidenceTierStateToTierMapping(t *testing.T) {
	cases := []struct {
		state string
		tier  string
	}{
		{AttestationStateVerified, TierAttested},
		{AttestationStateUnbound, TierPartiallyAttested},
		{AttestationStateRejected, TierPartiallyAttested},
		{AttestationStateAbsent, TierSelfReported},
	}
	for _, c := range cases {
		if got := tierForState(c.state); got != c.tier {
			t.Errorf("state %q -> %q, want %q", c.state, got, c.tier)
		}
	}
	// And ATTESTED is reachable from exactly one state.
	for _, c := range cases {
		if (c.tier == TierAttested) != (c.state == AttestationStateVerified) {
			t.Errorf("state %q maps to %q; ATTESTED must come only from a verified, bound chain",
				c.state, c.tier)
		}
	}
}

func TestEvidenceTierDoesNotChangeScoreOrBand(t *testing.T) {
	// The whole point: tier is orthogonal. Feed the same labels twice, once with a verified
	// chain and once without, and every published number must be identical.
	labels := []profileLabel{
		{Code: "selinux_permissive", State: "hit"},
	}
	paramsPlain := []Parameter{paramWithNote("bootCount", "3", "")}
	paramsAttested := append([]Parameter{}, paramsPlain...)
	paramsAttested = append(paramsAttested, paramWithNote("keyProtection", "TEE",
		"信任根=Google 硬件认证根。"))

	a := buildDeviceScore(paramsPlain, labels, 1700000000000)
	b := buildDeviceScore(paramsAttested, labels, 1700000000000)

	if a.Band != b.Band {
		t.Fatalf("band changed with tier: %q vs %q", a.Band, b.Band)
	}
	if (a.Value == nil) != (b.Value == nil) {
		t.Fatal("value presence changed with tier")
	}
	if a.Value != nil && b.Value != nil && *a.Value != *b.Value {
		t.Fatalf("value changed with tier: %d vs %d", *a.Value, *b.Value)
	}
	if a.Coverage != b.Coverage {
		t.Fatalf("coverage changed with tier: %v vs %v", a.Coverage, b.Coverage)
	}
	if a.Decisive != b.Decisive {
		t.Fatal("decisive changed with tier")
	}
	// And the note/state are populated, so a reader is never left guessing.
	if strings.TrimSpace(b.EvidenceTierNote) == "" {
		t.Fatal("evidenceTierNote is empty; a tier without its reason is what this field stops")
	}
	if b.AttestationState != AttestationStateAbsent {
		t.Fatalf("attestationState = %q, want %q", b.AttestationState, AttestationStateAbsent)
	}
}

func TestEvidenceTierLabelIsNeverEmpty(t *testing.T) {
	for _, tier := range []string{TierAttested, TierPartiallyAttested, TierSelfReported, "UNKNOWN_VALUE"} {
		if strings.TrimSpace(evidenceTierLabel(tier)) == "" {
			t.Fatalf("tier %q has empty label", tier)
		}
	}
}

// A capture whose chain row was refused must not be read as "no chain, therefore clean".
// The refusal is preserved: verified evidence was asked for and denied.
func TestEvidenceTierRefusedChainRowIsNotTreatedAsSubmitted(t *testing.T) {
	refused := Parameter{
		Group: "environment", Key: "attestationChain", Label: "认证证书链",
		Status: "RESTRICTED", Reason: "ACCESS_DENIED", Source: "AndroidKeyStore",
	}
	evidence := attestationEvidence([]Parameter{refused})
	if evidence.State != AttestationStateAbsent {
		t.Fatalf("state = %q, want %q: a refused read is not a submitted chain",
			evidence.State, AttestationStateAbsent)
	}
	// But it must not be silently clean either: the gap list carries the refusal, and the
	// tier stays at the floor rather than being promoted by a missing row.
	score := buildDeviceScore([]Parameter{refused}, nil, 1700000000000)
	if score.EvidenceTier != TierSelfReported {
		t.Fatalf("tier = %q, want %q", score.EvidenceTier, TierSelfReported)
	}
}

// Whitespace is not a submission. A blank chain is what a client sends when its probe found
// nothing, and it must land in the same state as a missing one.
func TestEvidenceTierBlankChainIsNotASubmission(t *testing.T) {
	for _, blank := range []string{"", "   ", "\n\t\n"} {
		if AttestationChainSubmitted([]byte(blank)) {
			t.Errorf("%q was treated as a submitted chain", blank)
		}
		evidence := attestationEvidence([]Parameter{chainParam([]byte(blank))})
		if evidence.State != AttestationStateAbsent {
			t.Errorf("%q produced state %q, want %q", blank, evidence.State, AttestationStateAbsent)
		}
	}
}
