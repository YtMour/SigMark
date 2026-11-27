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

// A core set registered by two entries cannot identify either of them. sdm845 and sdm710 both
// report Qualcomm's {0x802, 0x803}; before this guard the answer was whichever map iteration
// reached first, so the same reading could convict a genuine Snapdragon 670 as an 845 or as a
// 710 across two runs.
func TestForeignCoresRequiresAUniqueMatch(t *testing.T) {
	if _, ok := socProfiles["sdm845"]; !ok {
		t.Skip("sdm845 no longer registered")
	}
	if _, ok := socProfiles["sdm710"]; !ok {
		t.Skip("sdm710 no longer registered")
	}
	if id, ok := foreignCores("", partsOf("0x51:0x802×2 / 0x51:0x803×6")); ok {
		t.Fatalf("foreignCores(shared Kryo set) = %q, want no identification: two entries fit", id)
	}
}

// The Snapdragon 8 Gen 2 shape has four parts (X3 + A715 + A710 + A510). The registry used to
// carry mt6985's three-part set, which would have charged every real 8 Gen 2 with the "measured
// a part the declared SoC does not have" arm.
func TestForeignCoresMatchesTheEightGenTwoShape(t *testing.T) {
	gen2 := partsOf("0x41:0xd4e×1 / 0x41:0xd4d×2 / 0x41:0xd47×2 / 0x41:0xd46×3")
	if id, ok := foreignCores("", gen2); !ok || id != "sm8550" {
		t.Fatalf("foreignCores(8 Gen 2 shape) = %q,%v, want sm8550,true", id, ok)
	}
	if id, ok := foreignCores("", partsOf("0x41:0xd4e×1 / 0x41:0xd4d×3 / 0x41:0xd46×4")); !ok || id != "mt6985" {
		t.Fatalf("foreignCores(9200+ shape) = %q,%v, want mt6985,true", id, ok)
	}
}

// Every SoC registered from a measured capture must accept that capture back. This is the
// test that would have caught the three false positives of 2026-11-28: a real device reading
// its own declared SoC has to come out not_observed, not hit.
func TestMeasuredSocsAcceptTheirOwnCapture(t *testing.T) {
	cases := []struct{ declared, parts, gpu string }{
		{"SM8350", "0x41:0xd05×4 / 0x41:0xd41×3 / 0x41:0xd44×1", "Adreno (TM) 660"}, // Xiaomi 11, M2011K2C
		{"SM8475", "0x41:0xd46×4 / 0x41:0xd47×3 / 0x41:0xd48×1", "Adreno (TM) 730"}, // Xiaomi 12S Pro, 2206122SC
		{"MT6833", "0x41:0xd05×6 / 0x41:0xd0b×2", "Mali-G57 MC2"},                   // Redmi Note 13 5G, 2312DRAABC
		{"SM4450", "0x41:0xd05×6 / 0x41:0xd41×2", "Adreno (TM) 613"},                // Redmi Note 12R, 23076RA4BC
		{"sdm710", "0x51:0x802×2 / 0x51:0x803×6", "Adreno (TM) 616"},                // Mi 9 SE (SD712 bin), 630996fb
		{"sdm660", "0x51:0x800×4 / 0x51:0x801×4", "Adreno (TM) 512"},                // vivo X21A, 67f835fb
		{"sdm845", "0x51:0x802×4 / 0x51:0x803×4", "Adreno (TM) 630"},                // Mi 8, 693735ae
	}
	for _, c := range cases {
		label := factsFrom(map[string]string{
			"system.socModel": c.declared, "cpu.cpuParts": c.parts, "runtime.glesRenderer": c.gpu,
		})
		if label.State == "hit" {
			t.Errorf("%s: a real capture of its own SoC was charged: basis %v", c.declared, label.Basis)
		}
		got := map[string]bool{}
		for _, b := range label.Basis {
			got[b] = true
		}
		if !got["cpu_core_set"] || !got["gpu_family"] {
			t.Errorf("%s: want cpu_core_set and gpu_family confirmed, got basis %v", c.declared, label.Basis)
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
