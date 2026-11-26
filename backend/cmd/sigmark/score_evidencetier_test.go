package main

import (
	"strings"
	"testing"
)

// The evidence tier answers "how much of this verdict rests on evidence the device
// could not author" — a different question from Band's "how suspicious is it".
//
// These tests pin the two properties that make it safe to ship:
//  1. It never changes Value / Band / Coverage / Decisive.
//  2. A capture without attestation evidence must read SELF_REPORTED, never ATTESTED.
//     "We did not look" and "we looked and it was clean" must not collapse.

func paramWithNote(key, value, note string) Parameter {
	v := value
	return Parameter{Group: "environment", Key: key, Value: &v, Note: note, Status: "AVAILABLE"}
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

func TestEvidenceTierGoogleHardwareRootIsAttested(t *testing.T) {
	// The exact note text the App writes for a real Pixel 6, captured 2026-11-26.
	note := "临时密钥加解密通过。 硬件认证证书链 5 张；verifiedBootState=Verified；" +
		"bootloader 锁定=是；osVersion=140000；补丁级别=2024-07；信任根=Google 硬件认证根。" +
		" 采样时间 2026-11-26T14:16:55Z。本地临时密钥自测。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "TEE", note)})
	if tier != TierAttested {
		t.Fatalf("tier = %q, want %q", tier, TierAttested)
	}
}

func TestEvidenceTierSoftwareRootIsOnlyPartiallyAttested(t *testing.T) {
	// LDPlayer: a well-formed chain, but signed by the software root. Producing a chain is
	// still more than a setprop does, so it beats pure self-report — but we did not verify
	// a signature we trust, so it must not reach ATTESTED.
	note := "硬件认证证书链 3 张；verifiedBootState=Unverified；bootloader 锁定=否；" +
		"信任根=软件认证根（无 TEE）。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "TEE", note)})
	if tier != TierPartiallyAttested {
		t.Fatalf("tier = %q, want %q", tier, TierPartiallyAttested)
	}
}

func TestEvidenceTierUnknownOemRootIsOnlyPartiallyAttested(t *testing.T) {
	// A Chinese OEM ROM may sign with its own root. We cannot vouch for it, but we also
	// must not call the device self-reported just because the root is unfamiliar.
	note := "信任根=非 Google 根（CN=Some OEM Attestation Root,O=SomeOEM）。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "TEE", note)})
	if tier != TierPartiallyAttested {
		t.Fatalf("tier = %q, want %q", tier, TierPartiallyAttested)
	}
}

func TestEvidenceTierUnavailableProbeIsSelfReported(t *testing.T) {
	// MI 8: the probe threw. We learned nothing, so the tier must stay at the floor.
	// This is the "unknown rendered as clean" trap in reverse: unknown must not be
	// rendered as attested either.
	note := "临时密钥加解密通过。 硬件认证不可用（ProviderException: Failed to generate " +
		"attestation certificate chain）；ro.hardware.keystore 为空，该机型可能没有 TEE 认证实现，按未知处理。"
	tier, _ := evidenceTier([]Parameter{paramWithNote("keyProtection", "硬件保护（类型未细分）", note)})
	if tier != TierSelfReported {
		t.Fatalf("tier = %q, want %q", tier, TierSelfReported)
	}
}

func TestEvidenceTierDoesNotChangeScoreOrBand(t *testing.T) {
	// The whole point: tier is orthogonal. Feed the same labels twice, once with an
	// attestation note and once without, and the band must be identical.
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
	// And the tiers themselves must differ, otherwise the test proves nothing.
	if a.EvidenceTier == b.EvidenceTier {
		t.Fatalf("tier did not change: both %q", a.EvidenceTier)
	}
	if b.EvidenceTier != TierAttested {
		t.Fatalf("attested params gave tier %q", b.EvidenceTier)
	}
}

func TestEvidenceTierLabelIsNeverEmpty(t *testing.T) {
	for _, tier := range []string{TierAttested, TierPartiallyAttested, TierSelfReported, "UNKNOWN_VALUE"} {
		if strings.TrimSpace(evidenceTierLabel(tier)) == "" {
			t.Fatalf("tier %q has empty label", tier)
		}
	}
}
