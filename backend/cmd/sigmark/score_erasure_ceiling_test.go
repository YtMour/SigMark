// Verification of the erasure experiment's central claim, reproduced from the code rather
// than taken from the document.
//
// 本地专题文档 erasure-experiment.md（不进版本库） reports that on LDPlayer 9, erasing any single
// virtualization channel leaves the verdict untouched (71/D/decisive), and that erasing all
// five removes the decisive cap so the device rises to 80/B and stops being decisive.
//
// That second half is the important one: it is the difference between "the rule is
// multi-channel and therefore robust" and "the rule has a ceiling that a root adversary
// reaches by doing five cheap things". A document claim about a security ceiling has to be
// pinned by a test, otherwise a later refactor can quietly move the ceiling and nobody
// notices.
//
// The fixtures below are synthetic, built from the archived LDPlayer report 0ff4e3d3's
// shape. They do not need the emulator, which matters because it went offline at the end of
// the experiment (adbd died; see §5.4 of the document).
package main

import "testing"

// emulatorBase is the LDPlayer 9 device as it was archived, minus the virtual evidence.
// Only the channels under test are varied by the callers.
func emulatorBase() map[string]string {
	return map[string]string{
		"system.model":                      "RMX5010",
		"system.propertyModel":              "RMX5010",
		"system.device":                     "unicorn",
		"system.propertyDevice":             "unicorn",
		"system.sku":                        "RMX5010",
		"system.hardwareSku":                "RMX5010",
		"environment.overlayDeviceCodename": "unicorn",
		"system.product":                    "RMX5010",
		"system.board":                      "RMX5010",
		"system.boardPlatform":              "aosp-user",
		"system.bootHardware":               "qcom",
		"cpu.hardware":                      "qcom",
		"cpu.cores":                         "2",
		"cpu.coresConfigured":               "2",
		"cpu.cpuInfo":                       "AMD Ryzen 9 9950X 16-Core Processor",
		"runtime.glesRenderer":              "Adreno (TM) 750",
		// SELinux permissive is the emulator's factory setting and is *not* a
		// virtualization channel, so it survives every erasure below.
		"system.selinux":                 "Permissive（宽容模式）",
		"app.debuggerConnected":          "否",
		"environment.tracerPid":          "0",
		"environment.hookSignals":        "none",
		"environment.rootMountHints":     "none",
		"environment.rootManagerVisible": "none",
		"environment.userProfile":        "owner",
		"system.initialSdk":              "34",
		"system.bootCount":               "1",
	}
}

// allChannelsAlive is the baseline: every one of the five channels still speaks.
func allChannelsAlive() map[string]string {
	values := emulatorBase()
	values["system.bootQemu"] = "1"
	values["system.dmiIdentity"] = "VirtualBox,innotek GmbH,VirtualBox"
	values["system.virtualModules"] = "vboxguest,vboxsf,vboxvideo,virtio_blk,virtio_net"
	return values
}

// allChannelsErased is what a root adversary achieves with setprop plus three bind mounts,
// as measured in the experiment: qemu flag set to 0, DMI hidden behind an empty mount,
// /sys/module either hidden or made unreadable.
func allChannelsErased() map[string]string {
	values := emulatorBase()
	values["system.bootQemu"] = "0"
	values["system.dmiIdentity"] = "none"
	values["system.virtualModules"] = "none"
	// The structural channel needs cpu.cpuInfo to stop contradicting the declaration too.
	values["cpu.cpuInfo"] = "Qualcomm Technologies, Inc SM8550"
	values["system.boardPlatform"] = "pineapple"
	return values
}

// The baseline must be decisive, or the comparison below proves nothing.
func TestErasureBaselineIsDecisive(t *testing.T) {
	score := scoreEvidenceAt(allChannelsAlive(), nil, 2026)
	if !score.Decisive {
		t.Fatalf("baseline decisive = false, band = %s: the fixture must start decisive for "+
			"the erasure comparison to mean anything", score.Band)
	}
	if score.Band != "D" {
		t.Fatalf("baseline band = %s, want D", score.Band)
	}
	if len(score.Caps) == 0 {
		t.Fatal("baseline has no caps: nothing to erase")
	}
}

// Erasing every channel is what the experiment measured, and the result is worse than a
// clean device in one respect: the decisive cap disappears while the score rises.
//
// The absolute numbers here (83 -> 92) differ from the archived report's 71 -> 80 because
// this fixture is synthetic: it carries the five channels and the identity pairs, but not
// every deduction the real LDPlayer report accumulated. What must match — and what this
// test exists to pin — is the *shape*: score rises, band leaves D, decisive goes false, caps
// empty. Asserting the literal 80 would make this test a transcription of one measurement
// rather than a guard on the behaviour.
//
// Mutation note: deleting the cap statements does not make *this* test fail, because
// Decisive is derived from len(Caps) (score.go:399) and the baseline loses its cap too, so
// the comparison collapses at both ends. The pair TestErasureBaselineIsDecisive (which
// requires the baseline to be decisive) plus this test is what catches it; measured
// 2026-11-26, that mutation reddens six tests including the baseline guard and four in
// score_firmware_test.go.
func TestErasingEveryChannelLiftsTheBandAndDropsTheCap(t *testing.T) {
	baseline := scoreEvidenceAt(allChannelsAlive(), nil, 2026)
	erased := scoreEvidenceAt(allChannelsErased(), nil, 2026)

	if baseline.Value == nil || erased.Value == nil {
		t.Fatal("both fixtures must score for the comparison to mean anything")
	}
	if len(erased.Caps) != 0 {
		t.Fatalf("caps after erasure = %v, want none: this test exists because erasure *does* "+
			"remove the cap", erased.Caps)
	}
	if erased.Decisive {
		t.Fatal("erased device is still decisive: the experiment measured decisive=False")
	}
	if erased.Band == "D" {
		t.Fatalf("erased band = D: the whole point is that removing the cap lifts the band "+
			"off D (baseline was %s)", baseline.Band)
	}
	if *erased.Value < *baseline.Value {
		t.Fatalf("erased value %d < baseline %d: the experiment measured the score *rising* "+
			"when the cap is removed, because the cap was what held it down",
			*erased.Value, *baseline.Value)
	}
	t.Logf("baseline: value=%d band=%s decisive=%v caps=%d",
		*baseline.Value, baseline.Band, baseline.Decisive, len(baseline.Caps))
	t.Logf("erased  : value=%d band=%s decisive=%v caps=%d",
		*erased.Value, erased.Band, erased.Decisive, len(erased.Caps))
}

// The ceiling: erasing everything does not reach A, because two deductions are not
// virtualization channels and cannot be erased by this route.
func TestErasingEveryChannelStillCannotReachA(t *testing.T) {
	erased := scoreEvidenceAt(allChannelsErased(), nil, 2026)
	if erased.Band == "A" {
		t.Fatalf("erased band = A: the experiment measured B, held back by SELINUX_PERMISSIVE " +
			"and the revived FRESH_BOOT_ON_AGED_ROM. If this now reaches A the ceiling moved " +
			"and the document is stale")
	}
}

// Single-channel erasure must not move the verdict. This is the R2 claim at channel level:
// while any one channel still speaks, the deduction stands.
func TestErasingOneChannelLeavesTheVerdictAlone(t *testing.T) {
	baseline := scoreEvidenceAt(allChannelsAlive(), nil, 2026)

	cases := map[string]func(map[string]string){
		"erase qemu flag": func(v map[string]string) { v["system.bootQemu"] = "0" },
		"erase dmi":       func(v map[string]string) { v["system.dmiIdentity"] = "none" },
		"erase virtio":    func(v map[string]string) { v["system.virtualModules"] = "none" },
	}
	for name, erase := range cases {
		values := allChannelsAlive()
		erase(values)
		got := scoreEvidenceAt(values, nil, 2026)
		if got.Band != baseline.Band {
			t.Errorf("%s: band = %s, want %s (one surviving channel must still convict)",
				name, got.Band, baseline.Band)
		}
		if got.Decisive != baseline.Decisive {
			t.Errorf("%s: decisive = %v, want %v", name, got.Decisive, baseline.Decisive)
		}
		if got.Value == nil || baseline.Value == nil || *got.Value != *baseline.Value {
			t.Errorf("%s: value changed, want %d: erasing one channel must not move the score",
				name, *baseline.Value)
		}
	}
}
