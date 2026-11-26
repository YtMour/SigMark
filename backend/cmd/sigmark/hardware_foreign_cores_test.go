// Regression tests for reverse-MIDR identification (foreignCores).
//
// The attack this closes, measured on 2026-11-26:
//
//	declare an unregistered SoC  +  forge cpuCapacity/cmaTotal to non-registry values
//	= every hardware channel silent  =  not_observed  =  a clean bill of health
//
// The fix reuses core sets already in the registry instead of inventing expectations: if the
// declared SoC is unknown but every measured MIDR part belongs to exactly one registered SoC,
// the conflict arm fires. cpu.cpuParts comes from /proc/cpuinfo, which the observed disguise
// layer does not touch, so this raises the bar from "edit three properties" to "patch the
// kernel".
package main

import "testing"

// partsOf is a convenience wrapper so each case reads as the signature a device reports.
func partsOf(signature string) map[string]bool { return coreParts(signature) }

// The core case: a registered part set, under an unregistered declaration.
//
// The assertion is deliberately *not* a single expected id. mt6985 and sm8550 register the
// identical part set {0xd4e, 0xd4d, 0xd46}, so either is a correct answer and the map
// iteration order decides which one comes back. Pinning one id would make this test flaky
// for a reason that has nothing to do with the behaviour under test.
func TestForeignCoresIdentifiesAKnownCoreSet(t *testing.T) {
	parts := partsOf("0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4")
	id, ok := foreignCores("", parts)
	if !ok {
		t.Fatalf("foreignCores(%v) = false, want a match: this set is registered", parts)
	}
	if id != "sm8550" && id != "mt6985" {
		t.Fatalf("candidate = %q, want sm8550 or mt6985 (the two entries sharing this set)", id)
	}
}

// A single shared little-core part must never identify anything: 0xd46 (Cortex-A510) is in
// mt6985, sm8550 and sm8450 at once, so one part would point at three SoCs.
func TestForeignCoresRejectsASingleSharedPart(t *testing.T) {
	for _, signature := range []string{"0x41:0xd46×4", "0x41:0xd46×8", "0x41:0xd05×4"} {
		if id, ok := foreignCores("", partsOf(signature)); ok {
			t.Fatalf("foreignCores(%q) = %q, want no match: one part is not an identification",
				signature, id)
		}
	}
}

// An empty reading must not identify anything either.
func TestForeignCoresRejectsAnEmptyReading(t *testing.T) {
	if id, ok := foreignCores("", partsOf("")); ok {
		t.Fatalf("foreignCores(empty) = %q, want no match", id)
	}
}

// The superset guard: a genuine newer SoC that adds cores a registered one lacks must stay
// unidentified rather than being charged. 0xd0e is not in any registry entry.
func TestForeignCoresRejectsASuperset(t *testing.T) {
	parts := partsOf("0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4 / 0x41:0xd0e×1")
	if id, ok := foreignCores("", parts); ok {
		t.Fatalf("foreignCores(superset) = %q, want no match: an extra core means a different SoC",
			id)
	}
}

// The declared SoC is skipped, exactly like foreignProfile does, so a registered device can
// never be identified as *itself* through this path.
//
// Note the asymmetry this test has to respect: mt6985 and sm8550 share the identical part set
// {0xd4e, 0xd4d, 0xd46}. Excluding one therefore does not make the set unidentifiable — it
// just moves the candidate to the twin. The invariant being pinned is only "never the
// declared id", not "no match at all".
func TestForeignCoresSkipsTheDeclaredSoC(t *testing.T) {
	parts := partsOf("0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4")
	for _, declared := range []string{"sm8550", "mt6985"} {
		if id, ok := foreignCores(declared, parts); ok && id == declared {
			t.Fatalf("foreignCores(%q) returned the declared SoC itself", declared)
		}
	}
	// A set unique to one entry, with that entry declared, must produce no match at all.
	// gs101's parts {0xd44, 0xd0b, 0xd05} appear in no other registry entry.
	gs101 := partsOf("0x41:0xd44×2 / 0x41:0xd0b×2 / 0x41:0xd05×4")
	if id, ok := foreignCores("gs101", gs101); ok {
		t.Fatalf("foreignCores(gs101) = %q, want no match: gs101 is the only entry with this set",
			id)
	}
	if id, ok := foreignCores("", gs101); !ok || id != "gs101" {
		t.Fatalf("foreignCores(unregistered, gs101 parts) = %q,%v, want gs101,true", id, ok)
	}
}

// End to end: the forged-capacity attack from the audit document must now be caught.
func TestForgedCapacitiesAreStillCaughtByReverseMIDR(t *testing.T) {
	forged := map[string]string{
		"memory.totalRam":       "11.20 GiB",
		"memory.physicalRam":    "11.20 GiB",
		"memory.kernelMemTotal": "11.20 GiB",
		"system.socModel":       "Snapdragon 8 Gen 3", // unregistered
		"cpu.cpuParts":          "0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4",
		"runtime.glesRenderer":  "Adreno (TM) 750",
		// Both forged away from gs101's 160/498/1024 and 652 MiB.
		"cpu.cpuCapacity":                   "178/422/1024",
		"memory.cmaTotal":                   "1024 MiB",
		"system.device":                     "aurora",
		"environment.overlayDeviceCodename": "aurora",
	}
	label := factsFrom(forged)
	if label.State != "hit" {
		t.Fatalf("state = %q, want hit: forged capacities must not hide a known core set",
			label.State)
	}
	if !hasPrefix(joinBasis(label.Basis), "foreign_profile:cpu.cpuParts") &&
		!containsString(label.Basis, "foreign_profile:cpu.cpuParts") {
		t.Fatalf("basis = %v, want foreign_profile:cpu.cpuParts", label.Basis)
	}
}

// A device whose core set matches nothing stays a named gap, not a conflict.
func TestUnidentifiableCoreSetStaysAGap(t *testing.T) {
	label := factsFrom(map[string]string{
		"system.socModel":      "Exynos 2400",
		"cpu.cpuParts":         "0x41:0xd85×1 / 0x41:0xd87×3 / 0x41:0xd88×4",
		"runtime.glesRenderer": "Xclipse 940",
	})
	if label.State == "hit" {
		t.Fatalf("state = %q, want not hit: an unknown core set is not a conflict", label.State)
	}
	for _, basis := range label.Basis {
		if basis == "foreign_profile:cpu.cpuParts" {
			t.Fatalf("basis = %v, want no foreign core match", label.Basis)
		}
	}
}

func joinBasis(basis []string) string {
	out := ""
	for _, b := range basis {
		out += b + ","
	}
	return out
}
