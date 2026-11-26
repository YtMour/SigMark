// Regression tests for the unregistered-declaration downgrade.
//
// Measured on 2026-11-26 on one physical Pixel 6 (gs101, Tensor G1), disguised twice:
//
//	disguise A: Xiaomi 23078PND5G / mt6985   -> band D, DECISIVE_FOREIGN_PROFILE
//	disguise B: Samsung SM-S928B  / pineapple -> band B, HARDWARE_CHANNEL_CONFLICT
//
// Both reports carried identical measured hardware (cpuParts 0xd05/0xd0b/0xd44,
// cpuCapacity 160/498/1024, cmaTotal 652 MiB). The only difference was the *declared*
// SoC name, and only because `pineapple` is absent from socProfiles while `mt6985` is
// present. A verdict must never depend on which unregistered name an adversary picks.
package main

import "testing"

// unregisteredDisguise is the evidence a disguised Pixel 6 actually reports: the declared
// SoC is a name the registry has never seen, while every measured hardware channel still
// matches the real gs101 entry exactly.
func unregisteredDisguise(declaredPlatform string) map[string]string {
	return map[string]string{
		"system.boardPlatform": declaredPlatform,
		"system.socModel":      "SM8650",
		"cpu.cpuParts":         "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
		"runtime.glesRenderer": "Adreno (TM) 750",
	}
}

func hasBasisPrefix(basis []string, prefix string) bool {
	for _, b := range basis {
		if len(b) >= len(prefix) && b[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// The exact regression: an unregistered declaration must still reach FOREIGN_PROFILE.
func TestUnregisteredDeclarationStillReachesForeignProfile(t *testing.T) {
	for _, declared := range []string{"pineapple", "nonexistent-soc", "sm9999"} {
		t.Run(declared, func(t *testing.T) {
			label := factsFrom(unregisteredDisguise(declared))
			if label.State != "hit" {
				t.Fatalf("state = %q, want hit", label.State)
			}
			if !hasBasisPrefix(label.Basis, "foreign_profile:") {
				t.Fatalf("basis = %v, want a foreign_profile channel even though %q is unregistered",
					label.Basis, declared)
			}
		})
	}
}

// The score layer is where the downgrade actually showed up: the same 30 points, but no
// decisive cap, so the band came out B instead of D. Pin the band, not just the basis.
func TestUnregisteredDeclarationIsDecisiveNotMerelyConflicting(t *testing.T) {
	values := unregisteredDisguise("pineapple")
	values["system.device"] = "e3q"
	values["environment.overlayDeviceCodename"] = "oriole"

	score := scoreDevice(values, nil)
	if score.Band != bandD {
		t.Fatalf("band = %q, want %q: an unregistered declared SoC must not soften the verdict",
			score.Band, bandD)
	}
	hasCap := false
	for _, c := range score.Caps {
		if c.Code == "DECISIVE_FOREIGN_PROFILE" {
			hasCap = true
		}
	}
	if !hasCap {
		t.Fatalf("caps = %+v, want DECISIVE_FOREIGN_PROFILE", score.Caps)
	}
	declaration := scoreAxisByCode(t, score, axisDeclaration)
	if len(scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")) != 1 {
		t.Fatalf("deductions = %+v, want one FOREIGN_PROFILE", declaration.Deductions)
	}
	if len(scoreDeductionsByCode(declaration, "HARDWARE_CHANNEL_CONFLICT")) != 0 {
		t.Fatalf("deductions = %+v, want no HARDWARE_CHANNEL_CONFLICT once the foreign arm decides",
			declaration.Deductions)
	}
}

// The fix must not invent agreement: an unregistered SoC whose measured values match
// nothing in the registry still gets no foreign channel, and stays a named gap.
func TestUnregisteredDeclarationWithUnknownHardwareStaysAGap(t *testing.T) {
	label := factsFrom(map[string]string{
		"system.boardPlatform": "pineapple",
		"cpu.cpuCapacity":      "111/222/333",
		"memory.cmaTotal":      "999 MiB",
	})
	if hasBasisPrefix(label.Basis, "foreign_profile:") {
		t.Fatalf("basis = %v, want no foreign channel for values matching nothing", label.Basis)
	}
	if !hasBasisPrefix(label.Basis, "unregistered_soc:") {
		t.Fatalf("basis = %v, want unregistered_soc gap markers preserved", label.Basis)
	}
}

// A registered SoC that matches its own entry must never be charged. The foreign arm now
// runs unconditionally, so guard the confirmed path against a false positive.
func TestRegisteredMatchIsStillConfirmedNotForeign(t *testing.T) {
	label := factsFrom(map[string]string{
		"system.boardPlatform": "gs101",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
	})
	if label.State == "hit" {
		t.Fatalf("state = %q, want not hit: gs101 matching its own entry is agreement", label.State)
	}
	if hasBasisPrefix(label.Basis, "foreign_profile:") {
		t.Fatalf("basis = %v, want no foreign channel when the SoC matches its own entry", label.Basis)
	}
}

// A registered SoC that matches a *different* entry still fires, unchanged by the fix.
func TestRegisteredForeignProfileStillFires(t *testing.T) {
	label := factsFrom(map[string]string{
		"system.boardPlatform": "mt6985",
		"cpu.cpuCapacity":      "160/498/1024",
		"memory.cmaTotal":      "652 MiB",
	})
	if label.State != "hit" {
		t.Fatalf("state = %q, want hit", label.State)
	}
	if !hasBasisPrefix(label.Basis, "foreign_profile:") {
		t.Fatalf("basis = %v, want the foreign channels the disguise reports", label.Basis)
	}
}
