// Regression tests for the "registered SoC with a complete registry entry goes silent" defect.
//
// Found by the 2026-11-26 downgrade audit (docs/disguise/downgrade-audit.md defect 1).
//
// The switch in hardwareFactsLabel had three arms per channel:
//
//	known && equal to expectation   -> confirmed
//	foreignProfile(...)             -> conflict (matches another entry)
//	known && expectation is blank   -> unset
//
// There was no arm for "known, expectation written down, and the reading matches neither".
// That combination is the *most* informative one — we recorded what this SoC should measure
// and it measured something else — yet it appended nothing at all.
//
// The direction of the bug is the nasty part: only gs101 has capacities/cmaMiB filled in, so
// the single best-covered entry in the registry was also the only one that went completely
// silent when its readings were edited. Measured before the fix:
//
//	honest gs101 (160/498/1024, 652 MiB)              -> 100/A, basis [cpu_capacity cma_total]
//	same device, both values edited away              -> 100/A, basis []            <- identical
//
// After the fix the edited device is a conflict and cannot keep an A band.
package main

import "testing"

// gs101Honest is a Pixel 6 reporting its true, registry-matching hardware.
func gs101Honest() map[string]string {
	return map[string]string{
		"memory.totalRam":                   "7.44 GiB",
		"memory.physicalRam":                "7.43 GiB",
		"memory.kernelMemTotal":             "7.44 GiB",
		"system.boardPlatform":              "gs101",
		"cpu.cpuParts":                      "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer":              "Mali-G78",
		"system.device":                     "oriole",
		"environment.overlayDeviceCodename": "oriole",
		"cpu.cpuCapacity":                   "160/498/1024",
		"memory.cmaTotal":                   "652 MiB",
	}
}

// The exact regression: a registered, fully-specified SoC must never produce an empty basis.
func TestRegisteredSocWithEditedCapacityIsNotSilent(t *testing.T) {
	edited := gs101Honest()
	edited["cpu.cpuCapacity"] = "178/422/1024" // not gs101, not any other entry
	edited["memory.cmaTotal"] = "1024 MiB"

	label := factsFrom(edited)
	if len(label.Basis) == 0 {
		t.Fatal("basis is empty: a registered SoC with a written-down expectation that does " +
			"not match must be named, not silently dropped")
	}
	if label.State != "hit" {
		t.Fatalf("state = %q, want hit: edited readings disagree with a known expectation",
			label.State)
	}
	if !containsString(label.Basis, "cpu_capacity_mismatch") {
		t.Fatalf("basis = %v, want cpu_capacity_mismatch", label.Basis)
	}
	if !containsString(label.Basis, "cma_total_mismatch") {
		t.Fatalf("basis = %v, want cma_total_mismatch", label.Basis)
	}
}

// The honest device must keep confirming, not start conflicting. This is the false-positive
// guard for the new arm.
func TestRegisteredSocWithTrueReadingsStillConfirms(t *testing.T) {
	label := factsFrom(gs101Honest())
	if label.State == "hit" {
		t.Fatalf("state = %q, want not hit: honest gs101 readings must agree", label.State)
	}
	if !containsString(label.Basis, "cpu_capacity") {
		t.Fatalf("basis = %v, want cpu_capacity", label.Basis)
	}
	if !containsString(label.Basis, "cma_total") {
		t.Fatalf("basis = %v, want cma_total", label.Basis)
	}
	for _, basis := range label.Basis {
		if basis == "cpu_capacity_mismatch" || basis == "cma_total_mismatch" {
			t.Fatalf("basis = %v, honest readings must not mismatch", label.Basis)
		}
	}
}

// One channel edited, the other honest: only the edited one mismatches.
//
// Note what is *not* asserted. hardwareFactsLabel builds `Basis = conflicts + unset` once any
// conflict exists (hardware_facts.go:333-337), so a confirming channel is deliberately dropped
// from the basis in that case — once something is wrong, the channels that agreed are no
// longer the interesting part. So the honest cmaTotal must be absent from the basis, and must
// not have been turned into a mismatch either.
func TestOnlyTheEditedChannelMismatches(t *testing.T) {
	edited := gs101Honest()
	edited["cpu.cpuCapacity"] = "178/422/1024"

	label := factsFrom(edited)
	if !containsString(label.Basis, "cpu_capacity_mismatch") {
		t.Fatalf("basis = %v, want cpu_capacity_mismatch", label.Basis)
	}
	if containsString(label.Basis, "cma_total_mismatch") {
		t.Fatalf("basis = %v, cmaTotal was untouched and must not mismatch", label.Basis)
	}
	if containsString(label.Basis, "foreign_profile:memory.cmaTotal") {
		t.Fatalf("basis = %v, cmaTotal was untouched and must not look foreign", label.Basis)
	}
}

// Ordering guard, the accident score_profile_unset_test.go:120 records: unset must stay
// *after* the mismatch arm, or a registry entry with a value would report "we never wrote it
// down" instead of "it disagrees".
func TestMismatchOutranksUnset(t *testing.T) {
	// gs101 has a written-down capacity, so an edited value must be a mismatch, never unset.
	edited := gs101Honest()
	edited["cpu.cpuCapacity"] = "999/999/999"
	label := factsFrom(edited)
	if containsString(label.Basis, "profile_unset:cpu.cpuCapacity") {
		t.Fatalf("basis = %v, gs101 has a recorded capacity: this is a mismatch, not an unset",
			label.Basis)
	}
	if !containsString(label.Basis, "cpu_capacity_mismatch") {
		t.Fatalf("basis = %v, want cpu_capacity_mismatch", label.Basis)
	}

	// And a SoC whose entry is deliberately blank must still report unset, not mismatch.
	blank := map[string]string{
		"system.boardPlatform": "sdm845",
		"cpu.cpuCapacity":      "1/2/3",
		"memory.cmaTotal":      "999 MiB",
	}
	blankLabel := factsFrom(blank)
	for _, basis := range blankLabel.Basis {
		if basis == "cpu_capacity_mismatch" || basis == "cma_total_mismatch" {
			t.Fatalf("basis = %v, sdm845 records no expectation: this must be unset, not a "+
				"mismatch", blankLabel.Basis)
		}
	}
	if !containsString(blankLabel.Basis, "profile_unset:cpu.cpuCapacity") {
		t.Fatalf("basis = %v, want profile_unset:cpu.cpuCapacity", blankLabel.Basis)
	}
}

// End to end at the score layer: the edited device must be charged on the declaration axis.
//
// The band is deliberately not the assertion. A sparse fixture leaves the declaration axis
// under-covered and yields band "?", which says nothing about this defect; what must move is
// the declaration axis score and the presence of the hardware deduction.
func TestEditedRegisteredSocIsChargedOnTheDeclarationAxis(t *testing.T) {
	base := fullCleanFixture()
	honest := scoreEvidenceAt(base, nil, 2026)
	honestAxis := scoreAxisByCode(t, honest, axisDeclaration)
	if len(scoreDeductionsFor(honestAxis, "hardware_declaration_conflict")) != 0 {
		t.Fatalf("honest fixture already carries a hardware deduction: this proves nothing")
	}

	base["cpu.cpuCapacity"] = "178/422/1024"
	base["memory.cmaTotal"] = "1024 MiB"
	edited := scoreEvidenceAt(base, nil, 2026)
	editedAxis := scoreAxisByCode(t, edited, axisDeclaration)

	if len(scoreDeductionsFor(editedAxis, "hardware_declaration_conflict")) == 0 {
		t.Fatal("editing two readings produced no hardware deduction: the mismatch arm is " +
			"not reaching the score layer")
	}
	if editedAxis.Score == nil || honestAxis.Score == nil {
		t.Fatalf("declaration score is null (edited=%v honest=%v): this fixture must score",
			editedAxis.Score, honestAxis.Score)
	}
	if *editedAxis.Score >= *honestAxis.Score {
		t.Fatalf("declaration score %d >= honest %d, want strictly lower: editing two "+
			"readings must cost something", *editedAxis.Score, *honestAxis.Score)
	}
}

// fullCleanFixture is the complete, genuinely-clean device from
// score_redteam_decisive_test.go, promoted to a helper because the defect-1 test needs a
// fixture that actually scores: a map containing only the hardware keys leaves the
// declaration axis under the coverage floor and Score comes back nil, which would make the
// comparison prove nothing.
func fullCleanFixture() map[string]string {
	return map[string]string{
		"system.model":                      "23078PND5G",
		"system.propertyModel":              "23078PND5G",
		"system.device":                     "corot",
		"system.propertyDevice":             "corot",
		"system.sku":                        "GR1YH",
		"system.hardwareSku":                "GR1YH",
		"environment.overlayDeviceCodename": "corot",
		"cpu.cpuCapacity":                   "160/498/1024",
		"memory.cmaTotal":                   "652 MiB",
		"memory.totalRam":                   "12.00 GiB",
		"memory.physicalRam":                "12.00 GiB",
		"memory.kernelMemTotal":             "11.20 GiB",
		"system.socModel":                   "Tensor",
		"runtime.glesRenderer":              "Mali-G78",
		"cpu.cpuParts":                      "4x2.80 GHz Cortex-X1 + 4x2.20 GHz Cortex-A76",
		"system.selinux":                    "Enforcing（强制模式）",
		"app.debuggerConnected":             "否",
		"environment.tracerPid":             "0",
		"environment.hookSignals":           "none",
		"environment.rootMountHints":        "none",
		"environment.rootManagerVisible":    "none",
		"environment.userProfile":           "owner",
		"cpu.hardware":                      "qcom",
		"system.product":                    "corot",
		"system.partitionBuildDates":        "system 2026-01-15",
		"system.initialSdk":                 "34",
		"system.bootCount":                  "80",
	}
}
