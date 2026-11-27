package main

import (
	"strings"
	"testing"
)

// ATTESTATION_CONFLICT: the device's self-reported boot state disagreed with the boot state
// recorded in its attestation material.
//
// ## Why this rule exists, precisely
//
// environment.verifiedBoot comes from ro.boot.verifiedbootstate — a property, rewritten by any
// root. The attestation material's rootOfTrust comes out of a TEE-signed certificate. They
// answer the same question from two different sources, so a disagreement means one side was
// edited, and which side is not something this rule needs to know.
//
// ## Why it does not require a transported chain
//
// The App already parses its own chain on-device and writes verifiedBootState into the
// keyProtection summary. That value is device-authored, so it proves nothing on its own — but
// it is read from the certificate, not from the property store, so it is an independent witness
// against ro.boot.verifiedbootstate. Using it keeps the rule live today; the detail text says
// which source was used so a reader can weigh it correctly.
//
// Without that fallback the rule could only fire once a chain is verified, and no capture
// carries a chain yet — a check that cannot fire, which is the defect this whole task is about.

// A ROM that flipped ro.boot.verifiedbootstate to green while the certificate still says
// Unverified. This is the case the rule is for.
func TestAttestationConflictChargesAGreenClaimAgainstAnUnverifiedCertificate(t *testing.T) {
	params := []Parameter{
		paramWithNote("verifiedBoot", "green", ""),
		paramWithNote("keyProtection", "TEE",
			"硬件认证证书链 3 张；verifiedBootState=Unverified；bootloader 锁定=否；信任根=Google 硬件认证根。"),
	}
	evidence := attestationEvidence(params)
	if evidence.ClaimedBootState != "Unverified" {
		t.Fatalf("claimed boot state = %q, want Unverified", evidence.ClaimedBootState)
	}
	deduction := attestationConflict(params, evidence, false)
	if deduction == nil {
		t.Fatal("a green property against an Unverified certificate produced no deduction")
	}
	if deduction.Code != "ATTESTATION_CONFLICT" {
		t.Fatalf("code = %q", deduction.Code)
	}
	if deduction.Points != attestationConflictPoints {
		t.Fatalf("points = %d, want %d", deduction.Points, attestationConflictPoints)
	}
	if deduction.Axis != axisDeclaration {
		t.Fatalf("axis = %q, want %q", deduction.Axis, axisDeclaration)
	}
	if len(deduction.Keys) != 2 {
		t.Fatalf("keys = %v, want both sides named", deduction.Keys)
	}
	// The detail must name the weaker source, since nothing was verified.
	if !strings.Contains(deduction.Detail, "设备自述的认证记录") {
		t.Fatalf("detail does not disclose that the certificate value was unverified: %q", deduction.Detail)
	}
}

// The mirror: a property claiming an open boot chain while the certificate says Verified. A
// locked bootloader cannot produce an Unverified record, and equally an Unverified record
// cannot come from a chain the property describes as unlocked — one of them was edited.
func TestAttestationConflictChargesAnOpenClaimAgainstAVerifiedCertificate(t *testing.T) {
	params := []Parameter{
		paramWithNote("verifiedBoot", "orange", ""),
		paramWithNote("keyProtection", "TEE", " verifiedBootState=Verified；信任根=Google 硬件认证根。"),
	}
	deduction := attestationConflict(params, attestationEvidence(params), false)
	if deduction == nil {
		t.Fatal("an orange property against a Verified certificate produced no deduction")
	}
	if !strings.Contains(deduction.Detail, "锁定的启动链") {
		t.Fatalf("detail should explain why an open claim contradicts a verified record: %q", deduction.Detail)
	}
}

// Agreement is silent, in both directions. This is the case that keeps honest devices clean:
// a green property with a Verified certificate is what a healthy locked handset looks like.
func TestAttestationConflictIsSilentWhenTheTwoSidesAgree(t *testing.T) {
	for _, c := range []struct{ property, certified string }{
		{"green", "Verified"},
		{"orange", "Unverified"},
		{"yellow", "Unverified"},
	} {
		params := []Parameter{
			paramWithNote("verifiedBoot", c.property, ""),
			paramWithNote("keyProtection", "TEE", " verifiedBootState="+c.certified+"；"),
		}
		if d := attestationConflict(params, attestationEvidence(params), false); d != nil {
			t.Errorf("verifiedBoot=%s with certificate %s was charged %+v",
				c.property, c.certified, d)
		}
	}
}

// Half the evidence is not a conflict. Each missing side is silent, and silence must not be
// mistaken for agreement in the other direction either.
func TestAttestationConflictNeedsBothSides(t *testing.T) {
	cases := []struct {
		name  string
		param []Parameter
	}{
		{"no keyProtection", []Parameter{paramWithNote("verifiedBoot", "green", "")}},
		{"summary without a boot state", []Parameter{
			paramWithNote("verifiedBoot", "green", ""),
			paramWithNote("keyProtection", "TEE", "临时密钥加解密通过。"),
		}},
		{"no verifiedBoot property", []Parameter{
			paramWithNote("keyProtection", "TEE", " verifiedBootState=Unverified；"),
		}},
		{"verifiedBoot refused", []Parameter{
			{Group: "environment", Key: "verifiedBoot", Label: "Verified Boot 颜色线索",
				Status: "RESTRICTED", Reason: "ACCESS_DENIED", Source: "getprop"},
			paramWithNote("keyProtection", "TEE", " verifiedBootState=Unverified；"),
		}},
	}
	for _, c := range cases {
		if d := attestationConflict(c.param, attestationEvidence(c.param), false); d != nil {
			t.Errorf("%s produced a deduction: %+v", c.name, d)
		}
	}
}

// A boot state the probe could not parse is unknown, not a value. "未解出" must not be coerced
// into anything, or a probe failure becomes a conflict finding.
func TestAttestationBootStateParserRefusesUnknownSpellings(t *testing.T) {
	cases := map[string]string{
		"verifiedBootState=Verified；":        "Verified",
		"verifiedBootState=Unverified；":      "Unverified",
		"verifiedBootState=SelfSigned；":      "SelfSigned",
		"verifiedBootState=Failed；":          "Failed",
		"verifiedBootState=未解出；":             "",
		"verifiedBootState=；":                "",
		"临时密钥加解密通过。":                         "",
		"":                                   "",
		"\x00verifiedBootState=Verified；":    "Verified",
		"verifiedBootState=Verified":         "Verified",
		"verifiedBootState=UNVERIFIED；":      "", // wrong case is a different string; refuse it
		"verifiedBootState=Verifiedgarbage；": "",
	}
	for summary, want := range cases {
		if got := summaryBootState(summary); got != want {
			t.Errorf("summaryBootState(%q) = %q, want %q", summary, got, want)
		}
	}
}

// The deduction must cost a band but must never declare the device fake: an unlocked bootloader
// is a legitimate configuration, and a D-grade verdict would be a claim the evidence cannot
// support.
func TestAttestationConflictIsNotDecisive(t *testing.T) {
	values := map[string]string{
		"environment.verifiedBoot": "green",
		"environment.keyProtection": "硬件认证证书链 3 张；verifiedBootState=Unverified；" +
			"bootloader 锁定=否；信任根=软件认证根（无 TEE）。",
	}
	score := scoreDevice(values, nil)
	if score.Decisive {
		t.Fatalf("a boot-state disagreement made the device decisive: caps=%+v", score.Caps)
	}
	for _, cap := range score.Caps {
		if strings.Contains(cap.Reason, "启动链") || strings.Contains(cap.Reason, "认证") {
			t.Fatalf("the attestation conflict produced a cap: %+v", cap)
		}
	}
	// It is on the declaration ledger exactly once.
	found := 0
	for _, axis := range score.Axes {
		for _, d := range axis.Deductions {
			if d.Code == "ATTESTATION_CONFLICT" {
				found++
			}
		}
	}
	if found != 1 {
		t.Fatalf("ATTESTATION_CONFLICT appeared %d times, want exactly 1", found)
	}
}

// R2: one root cause, one code. Nothing else in the package prices environment.verifiedBoot, so
// a device carrying this conflict must not also be charged by a second rule for the same fact.
func TestAttestationConflictDoesNotDoubleCharge(t *testing.T) {
	values := map[string]string{
		"environment.verifiedBoot":  "green",
		"environment.keyProtection": " verifiedBootState=Unverified；信任根=软件认证根（无 TEE）。",
	}
	score := scoreDevice(values, nil)
	keys := map[string]int{}
	for _, axis := range score.Axes {
		for _, d := range axis.Deductions {
			for _, key := range d.Keys {
				keys[key]++
			}
		}
	}
	// environment.verifiedBoot may be cited by this one rule and no other.
	if keys["environment.verifiedBoot"] != 1 {
		t.Fatalf("environment.verifiedBoot cited by %d deductions, want 1: %v",
			keys["environment.verifiedBoot"], keys)
	}
}

// A verified chain takes precedence over the device's own summary: if the two ever disagree,
// the certificate that actually verified is the one that counts.
func TestAttestationConflictPrefersTheVerifiedCertificateOverTheSummary(t *testing.T) {
	evidence := AttestationEvidence{
		State:             AttestationStateVerified,
		VerifiedBootState: "Verified",
		// The device's own summary, contradicting the thing that verified.
		ClaimedBootState: "Unverified",
	}
	params := []Parameter{paramWithNote("verifiedBoot", "orange", "")}
	deduction := attestationConflict(params, evidence, false)
	if deduction == nil {
		t.Fatal("the verified value should have been compared, and it disagrees with orange")
	}
	if strings.Contains(deduction.Detail, "设备自述的认证记录") {
		t.Fatalf("a verified chain must be cited as verified, not as self-reported: %q",
			deduction.Detail)
	}
	if !strings.Contains(deduction.Detail, "Verified") {
		t.Fatalf("detail should cite the verified value: %q", deduction.Detail)
	}
}

// R2: one root cause, one code. A machine already convicted of being virtual must not also be
// charged for contradicting itself about its boot chain — the contradiction is a symptom of the
// virtualisation, not an independent finding. Same guard, same argument, as
// FIRMWARE_READ_DENIED: `alreadyPriced` suppresses it.
func TestAttestationConflictYieldsToAnAlreadyPricedVirtualMachine(t *testing.T) {
	params := []Parameter{
		paramWithNote("verifiedBoot", "green", ""),
		paramWithNote("keyProtection", "TEE", " verifiedBootState=Unverified；信任根=软件认证根（无 TEE）。"),
	}
	evidence := attestationEvidence(params)
	// Unguarded, this pair is a conflict...
	if d := attestationConflict(params, evidence, false); d == nil {
		t.Fatal("the fixture is not a conflict, so the guard would prove nothing")
	}
	// ...but a machine already priced as virtual is not charged twice for it.
	if d := attestationConflict(params, evidence, true); d != nil {
		t.Fatalf("an already-priced virtual machine was charged again: %+v", d)
	}
}

// And the same guard in the real scoring path: an emulator fixture that trips the virtual build
// markers must carry no ATTESTATION_CONFLICT, while a genuine handset with the same boot-state
// contradiction must carry exactly one.
func TestAttestationConflictIsSuppressedForVirtualFixtures(t *testing.T) {
	conflict := map[string]string{
		"environment.verifiedBoot":  "green",
		"environment.keyProtection": " verifiedBootState=Unverified；信任根=软件认证根（无 TEE）。",
	}

	// A real handset: no virtual markers, so the contradiction is the finding.
	real := scoreDevice(conflict, nil)
	if n := countDeductionCode(real, "ATTESTATION_CONFLICT"); n != 1 {
		t.Fatalf("real device: ATTESTATION_CONFLICT appeared %d times, want 1", n)
	}

	// An emulator: the virtual build markers already convict it, so the contradiction is the
	// same cause and must not be charged again.
	virtual := map[string]string{
		"cpu.hardware":              "goldfish",
		"system.product":            "sdk_gphone_x86",
		"system.device":             "generic_x86",
		"environment.verifiedBoot":  "green",
		"environment.keyProtection": " verifiedBootState=Unverified；信任根=软件认证根（无 TEE）。",
	}
	emulated := scoreDevice(virtual, nil)
	if n := countDeductionCode(emulated, "VIRTUAL_BUILD_MARKERS"); n != 1 {
		t.Fatalf("the emulator fixture did not trip the virtual markers (%d)", n)
	}
	if n := countDeductionCode(emulated, "ATTESTATION_CONFLICT"); n != 0 {
		t.Fatalf("emulator: ATTESTATION_CONFLICT appeared %d times, want 0 (R2)", n)
	}
}

func countDeductionCode(score deviceScore, code string) int {
	n := 0
	for _, axis := range score.Axes {
		for _, d := range axis.Deductions {
			if d.Code == code {
				n++
			}
		}
	}
	return n
}
