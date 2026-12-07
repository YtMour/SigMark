package main

// Band-reachability regression guard.
//
// Why this file exists: on 2026-11-27 the question "is band C reachable?" was answered
// wrong three times in a row, each time because the enumeration was incomplete while
// looking complete. The two failure shapes were:
//
//  1. Only one fixture was enumerated, and its result was written up as a property of the
//     rules. A fixture is one world, not the rule's value domain.
//  2. Four of the twelve doping inputs were silently inert — the apply function wrote a
//     value without clearing the RESTRICTED/UNAVAILABLE status, used a frequency format the
//     parser rejects, or named a key in the wrong group. An inert input contributes zero
//     deductions while still occupying a slot in the enumeration, so the measured space was
//     a subset while the reported space was the whole thing.
//
// Neither failure raises an error at run time. That is the point: a probe that has silently
// stopped measuring still prints plausible numbers. So the liveness check below is written
// as an assertion rather than as a log line, and the reachability claim is made against
// three fixtures of different shapes rather than one.
//
// These tests are deliberately about the RULES, not about a device. If a future change to
// the point table or the band thresholds makes a whole tier unreachable, that is a rule
// defect and these tests should fail.

import (
	"testing"
)

// scoreDoping is one input the score layer can react to. `apply` mutates a fixture's value
// and status maps the way a real capture carrying that condition would differ from a clean
// one — including clearing the status, because a value behind a RESTRICTED status is not
// readable and the scoring code is right to ignore it.
type scoreDoping struct {
	name  string
	want  string
	apply func(values, statuses map[string]string)
}

// scoreDopings is every non-decisive deduction the score layer can emit, one input each.
//
// The five virtualisation channels are deliberately absent: each of them carries a decisive
// cap that assigns the band directly (score.go:655-658), so including them would measure
// "can the cap fire" rather than "is the weighted range reachable". They are covered by the
// golden files instead.
func scoreDopings() []scoreDoping {
	return []scoreDoping{
		// declaration, 40% weight
		{"declaration/HARDWARE_CHANNEL_CONFLICT", "HARDWARE_CHANNEL_CONFLICT", func(v, s map[string]string) {
			// A third RAM channel disagreeing with the other two.
			v["memory.physicalRam"] = "16.00 GiB"
		}},
		{"declaration/IDENTITY_SKU", "IDENTITY_SKU", func(v, s map[string]string) {
			// The SKU-only branch: both SKU fields readable and split.
			delete(s, "system.hardwareSku")
			v["system.sku"] = "G9S1A"
			v["system.hardwareSku"] = "G9S1B"
		}},
		{"declaration/OVERLAY_CODENAME_MISMATCH", "OVERLAY_CODENAME_MISMATCH", func(v, s map[string]string) {
			// The overlay key ships UNAVAILABLE on some fixtures; the gate in
			// score.go:917-919 requires AVAILABLE, so the status must be cleared or the
			// channel never becomes comparable.
			delete(s, "environment.overlayDeviceCodename")
			v["environment.overlayDeviceCodename"] = "raven"
		}},
		{"declaration/DECLARATION_TIMELINE_INVERSION", "DECLARATION_TIMELINE_INVERSION", func(v, s map[string]string) {
			v["system.buildTime"] = "2024-08-13T00:00:00Z"
			v["system.patch"] = "2026-07-05"
		}},
		{"declaration/SOC_FREQ_TABLE_MISMATCH", "SOC_FREQ_TABLE_MISMATCH", func(v, s map[string]string) {
			// Must satisfy cpuFreqBlockPattern (hardware_facts.go:102): four ascending
			// low frequencies, then the max, per cluster block. A space-separated triple
			// is rejected by the parser and yields SOC_FREQ_UNCOMPARABLE instead.
			v["cpu.cpufreqTable"] = "300000/400000/500000/600000..1800000;500000/600000/700000/800000..2800000"
		}},

		// behaviour, 35% weight
		{"behavior/HOOK_INJECTION", "HOOK_INJECTION", func(v, s map[string]string) {
			v["environment.hookSignals"] = "magisk,frida"
		}},
		{"behavior/DEBUGGER_ATTACHED", "DEBUGGER_ATTACHED", func(v, s map[string]string) {
			// Both halves are needed, and the key lives in the environment group —
			// runtime.tracerPid does not exist and silently reads nothing.
			v["environment.tracerPid"] = "1"
			v["app.debuggerConnected"] = "是"
		}},
		{"behavior/SELINUX_PERMISSIVE", "SELINUX_PERMISSIVE", func(v, s map[string]string) {
			// system.selinux ships RESTRICTED on the MI 8 fixture; status beats value.
			delete(s, "system.selinux")
			v["system.selinux"] = "Permissive"
			v["system.selinuxEvidence"] = "exact"
		}},
		{"behavior/ROOT_MANAGER_VISIBLE", "ROOT_MANAGER_VISIBLE", func(v, s map[string]string) {
			v["environment.rootManagerVisible"] = "com.topjohnwu.magisk"
		}},
		{"behavior/MULTI_OPEN", "MULTI_OPEN", func(v, s map[string]string) {
			v["environment.userProfile"] = "secondary"
		}},
		// 2026-12-07: 探针从 `system.virtualModules` 换成 `system.dmiIdentity`。
		// 前者在原版 Pixel 6 上就是 RESTRICTED（SELinux 拒绝 untrusted_app 列 /sys/module），
		// 于是它对诚实设备误报 -10，已从规则里删除。后者才是这条扣分现在唯一的活通道。
		{"behavior/FIRMWARE_READ_DENIED", "FIRMWARE_READ_DENIED", func(v, s map[string]string) {
			delete(v, "system.dmiIdentity")
			s["system.dmiIdentity"] = "RESTRICTED"
		}},

		// usage, 25% weight
		{"usage/FRESH_BOOT_ON_AGED_ROM", "FRESH_BOOT_ON_AGED_ROM", func(v, s map[string]string) {
			v["system.bootCount"] = "2"
			v["system.partitionBuildDates"] = "system 2021-10-28 · vendor 2021-10-28"
		}},
	}
}

// scoreAnchors are the fixtures the reachability claim is made against. Three, because one
// fixture is one device shape: pixel6 is a disguised flagship whose decisive channels are
// already firing, mi8 is a clean older device that can reach A, and emulator is a virtual
// build. They disagree about almost everything except the band layout, which is the point.
func scoreAnchors() []struct {
	name string
	load func() (map[string]string, map[string]string)
} {
	return []struct {
		name string
		load func() (map[string]string, map[string]string)
	}{
		{"pixel6", pixel6Evidence},
		{"mi8", mi8Evidence},
		{"emulator", emulatorEvidence},
	}
}

func scoreOf(values, statuses map[string]string) deviceScore {
	params := scoreFixture(values, statuses)
	return buildDeviceScore(params, profileSignals(params), 0)
}

func bandReachDeductionCodes(sc deviceScore) map[string]bool {
	codes := map[string]bool{}
	for _, axis := range sc.Axes {
		for _, d := range axis.Deductions {
			codes[d.Code] = true
		}
	}
	return codes
}

// liveDopingsFor returns the dopings that can actually reach their own deduction on the
// given anchor, plus the ones that cannot.
//
// Some inputs are genuinely inert on a specific device shape, and that is a real property
// rather than a probe defect: the scoring layer attributes one root cause to one label
// (R2), so on a fixture where that cause already routes to a different code, adding a
// second input for it produces nothing. What must never happen is trusting the inert one
// as if it were live — so the enumeration below runs only over the live subset, and the
// global oneness in TestScoreDopingsAreLive keeps every doping honest somewhere.
func liveDopingsFor(anchor func() (map[string]string, map[string]string), dopings []scoreDoping) (live, inert []scoreDoping) {
	values, statuses := anchor()
	baseline := bandReachDeductionCodes(scoreOf(values, statuses))
	for _, doping := range dopings {
		v, s := anchor()
		doping.apply(v, s)
		if bandReachDeductionCodes(scoreOf(v, s))[doping.want] {
			live = append(live, doping)
		} else {
			inert = append(inert, doping)
		}
	}
	_ = baseline
	return live, inert
}

// TestScoreDopingsAreLive keeps every doping honest: each one must reach its own deduction
// on at least one anchor, and every anchor must have enough live inputs to vary all three
// axes. A doping that is inert everywhere is a broken probe, not a device property — that
// is exactly the failure mode that made the first two reachability attempts wrong.
func TestScoreDopingsAreLive(t *testing.T) {
	dopings := scoreDopings()
	liveSomewhere := map[string]int{}
	for _, anchor := range scoreAnchors() {
		live, inert := liveDopingsFor(anchor.load, dopings)
		for _, d := range live {
			liveSomewhere[d.name]++
		}
		names := []string{}
		for _, d := range inert {
			names = append(names, d.name)
		}
		if len(live) < 6 {
			t.Errorf("anchor %s has only %d live dopings (%v); the enumeration cannot "+
				"span the scale on this fixture", anchor.name, len(live), names)
		}
		t.Logf("anchor %-9s live=%d inert=%d %v", anchor.name, len(live), len(inert), names)
	}
	for _, d := range dopings {
		if liveSomewhere[d.name] == 0 {
			t.Errorf("doping %s is inert on every anchor and never produces %s. "+
				"The probe is broken: it is measuring fewer inputs than it names.",
				d.name, d.want)
		}
	}
}

// TestBandCIsReachable enumerates every subset of the doping inputs on every anchor and
// asserts that band C (50-69) is fully covered — all twenty integers — on each of them.
//
// Coverage of the middle band matters for a practical reason: a report that lands in C is
// "there is real evidence and it is not good", which is the band a reviewer most needs to
// trust. If a scoring change makes C unreachable, every such report silently becomes either
// B ("mostly fine") or D ("condemned"), and the library's histogram stops showing a middle
// at all. That failure is not visible in any single report — only in the aggregate — which
// is why it needs to be pinned here.
func TestBandCIsReachable(t *testing.T) {
	dopings := scoreDopings()
	for _, anchor := range scoreAnchors() {
		// Only the live subset: an inert input would add enumeration worlds without
		// adding outcomes, which makes the measured space narrower than it looks.
		live, _ := liveDopingsFor(anchor.load, dopings)
		reachable := map[int]bool{}
		for mask := 0; mask < (1 << len(live)); mask++ {
			values, statuses := anchor.load()
			for i := range live {
				if mask&(1<<i) != 0 {
					live[i].apply(values, statuses)
				}
			}
			if sc := scoreOf(values, statuses); sc.Value != nil {
				reachable[*sc.Value] = true
			}
		}
		missing := []int{}
		for value := 50; value <= 69; value++ {
			if !reachable[value] {
				missing = append(missing, value)
			}
		}
		if len(missing) > 0 {
			t.Errorf("anchor %s cannot reach band C at %v (%d of 20 reachable). "+
				"Band C is reachable on all three anchors as of 2026-11-27; a change that "+
				"removes it collapses (50,70) into B or D for every report.",
				anchor.name, missing, 20-len(missing))
		}
	}
}

// TestScoreFloorIsNotPinned pins the lower end of the weighted range loosely on purpose.
//
// The exact floor depends on how many dopings a fixture can accept simultaneously, so it is
// not a property of the rules in isolation and must not be asserted tightly. What IS worth
// asserting is that the range stays wide: a scoring change that lifts the floor toward the
// band thresholds would make D unreachable by arithmetic and leave the cap as the only way
// to reach it. 45 is a sanity bound, not a specification.
func TestScoreFloorIsNotPinned(t *testing.T) {
	dopings := scoreDopings()
	floor := 101
	for _, anchor := range scoreAnchors() {
		live, _ := liveDopingsFor(anchor.load, dopings)
		for mask := 0; mask < (1 << len(live)); mask++ {
			values, statuses := anchor.load()
			for i := range live {
				if mask&(1<<i) != 0 {
					live[i].apply(values, statuses)
				}
			}
			if sc := scoreOf(values, statuses); sc.Value != nil && *sc.Value < floor {
				floor = *sc.Value
			}
		}
	}
	if floor > 45 {
		t.Errorf("lowest reachable score is %d; the doping space no longer spans the "+
			"lower half of the scale, so band D is reachable only through a decisive cap. "+
			"Check whether a point value or a band threshold moved.", floor)
	}
	t.Logf("lowest reachable score across three anchors: %d", floor)
}
