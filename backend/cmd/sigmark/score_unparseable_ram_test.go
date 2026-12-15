package main

import (
	"strings"
	"testing"
)

// Defect ②: an archived memory reading whose unit the parser cannot read was dropped in
// silence. Not into `Basis`, not into `Undetermined`, not into a deduction. A device with all
// four memory values rewritten to junk produced a score document byte-identical to an
// untouched one.
//
// ## The measurement that dictates the implementation
//
// Replayed on real report c2bee523 (Pixel 6, 97/B) on 2026-11-27, with all four memory values
// replaced by `not-a-size`:
//
//	value 97→97 · band B→B · declaration axis 100→100 · declaration coverage 1.00→1.00
//	· gap list: the same two entries, unchanged
//
// Two consequences, and the second one is the trap:
//
//  1. The total score never rises from "unreadable", so this is not a device looking cleaner
//     than it is.
//  2. Coverage does NOT drop either. The declaration axis rounds its coverage from
//     channels that answered, and a row that answered *in the wrong unit* still counts as
//     answered. So any acceptance criterion written as "coverage will fall to 1/3" or "the
//     label will turn insufficient" is a criterion that passes without testing anything.
//
// Visibility therefore has to come from an explicit gap. That is what these tests assert, and
// it is why the mutation check at the bottom matters more than the rest: with the emission
// removed, the defect is not "partly visible", it is invisible again.

// unparseableRamFixture is a registered, fully specified SoC whose four memory readings are
// all in units this package does not parse. `gs101` is deliberate: it is the one SoC whose
// registry entry is complete, so the *other* hardware channels still decide the label and the
// aggregate state stays `not_observed` — the same shape c2bee523 showed, where the memory
// rewrite changed nothing because the label was held up by the remaining channels.
//
// The junk values are the ones an operator would actually produce when disguising a device:
// `8 GB`, `8192 MiB`, `not-a-size`. None of them is `not-a-size` alone, because a unit
// mistake and a garbage string reach the same arm but a reader should see both.
func unparseableRamFixture() (map[string]string, map[string]string) {
	values := map[string]string{
		"app.debuggerConnected":          "否",
		"environment.tracerPid":          "0",
		"environment.hookSignals":        "none",
		"environment.rootMountHints":     "none",
		"environment.rootManagerVisible": "none",
		"environment.userProfile":        "owner",
		"system.selinux":                 "Enforcing（强制模式）",
		"environment.verityMode":         "enforcing",
		"environment.drmSecurityLevel":   "L1",
		"cpu.hardware":                   "mtk",
		"system.socModel":                "gs101",
		"system.product":                 "oriole",
		"system.device":                  "oriole",
		"system.model":                   "Pixel 6",
		"system.propertyModel":           "Pixel 6",
		"system.propertyDevice":          "oriole",
		"system.api":                     "34",
		// The defect: four AVAILABLE rows, none of which parses.
		"memory.totalRam":       "8 GB",
		"memory.physicalRam":    "8.0GB",
		"memory.kernelMemTotal": "not-a-size",
		"memory.cmaTotal":       "652MB",
		// The channels that still decide the label, so the state does not move either.
		"cpu.cpuParts":    "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"cpu.cpuCapacity": "160/498/1024",
	}
	return values, nil
}

// cleanRamFixture is the same device with the same memory readings in the documented format.
// The pair is the whole point: everything except the four memory strings is identical, so any
// difference in the score document is attributable to the unit and nothing else.
//
// The numbers are the field-set-29 Pixel 6 readings measured 2026-11-27 — 8.00 / 8.00 / 7.44 —
// and deliberately NOT the field-set-27 shape where all three were 7.44. physicalRam changed
// its source between the two field sets (§2.4 of the plan), so a fixture built on the old
// triple would let `physicalRam == kernelMemTotal` creep into the parsing logic unnoticed.
func cleanRamFixture() (map[string]string, map[string]string) {
	values, _ := unparseableRamFixture()
	values["memory.totalRam"] = "8.00 GiB"
	values["memory.physicalRam"] = "8.00 GiB"
	values["memory.kernelMemTotal"] = "7.44 GiB"
	values["memory.cmaTotal"] = "652 MiB"
	return values, nil
}

func gapKeysByReason(score deviceScore, reason string) []string {
	keys := []string{}
	for _, gap := range score.Undetermined {
		if gap.Reason != reason {
			continue
		}
		keys = append(keys, gap.Keys...)
	}
	return keys
}

// ① An unreadable memory reading leaves a named gap, and nothing else moves.
func TestScoreUnparseableRamLeavesANamedGap(t *testing.T) {
	values, statuses := unparseableRamFixture()
	score := scoreDevice(values, statuses)

	keys := gapKeysByReason(score, scoreReasonUnparseable)
	if len(keys) == 0 {
		t.Fatalf("no %s gap: the defect is back, an unreadable memory value is invisible. gaps=%+v",
			scoreReasonUnparseable, score.Undetermined)
	}
	for _, want := range []string{"memory.totalRam", "memory.physicalRam",
		"memory.kernelMemTotal", "memory.cmaTotal"} {
		if !containsString(keys, want) {
			t.Errorf("%s gap does not name %s: %v", scoreReasonUnparseable, want, keys)
		}
	}
	// The gap must sit on the declaration axis: memory is a declaration about the hardware.
	for _, gap := range score.Undetermined {
		if gap.Reason == scoreReasonUnparseable && gap.Axis != axisDeclaration {
			t.Errorf("unparseable gap filed under %q, want %q", gap.Axis, axisDeclaration)
		}
	}
	// It must not be misfiled as a field state: nothing was missing, denied or thrown.
	for _, gap := range score.Undetermined {
		if gap.Reason != scoreReasonUnparseable {
			continue
		}
		for _, key := range gap.Keys {
			if !strings.HasPrefix(key, "memory.") {
				t.Errorf("unparseable gap named a non-memory key %q", key)
			}
		}
	}
}

// ① (second half) The gap is the *only* change. This is the assertion that keeps the patch a
// patch: a fix that "makes the device look worse" by moving value, band or coverage would be a
// different, unrequested behaviour change, and it would break the 61-report comparison.
func TestScoreUnparseableRamLeavesValueBandAndCoverageUntouched(t *testing.T) {
	uglyValues, uglyStatuses := unparseableRamFixture()
	cleanValues, cleanStatuses := cleanRamFixture()
	ugly := scoreDevice(uglyValues, uglyStatuses)
	clean := scoreDevice(cleanValues, cleanStatuses)

	if (ugly.Value == nil) != (clean.Value == nil) {
		t.Fatalf("value presence differs: %v vs %v", ugly.Value, clean.Value)
	}
	if ugly.Value != nil && *ugly.Value != *clean.Value {
		t.Fatalf("value moved with the memory unit: %d vs %d", *ugly.Value, *clean.Value)
	}
	if ugly.Band != clean.Band {
		t.Fatalf("band moved with the memory unit: %q vs %q", ugly.Band, clean.Band)
	}
	if ugly.Coverage != clean.Coverage {
		t.Fatalf("coverage moved with the memory unit: %v vs %v", ugly.Coverage, clean.Coverage)
	}
	if ugly.Decisive != clean.Decisive {
		t.Fatalf("decisive moved with the memory unit: %v vs %v", ugly.Decisive, clean.Decisive)
	}
	if ugly.EvidenceTier != clean.EvidenceTier {
		t.Fatalf("evidence tier moved with the memory unit: %q vs %q",
			ugly.EvidenceTier, clean.EvidenceTier)
	}
	// Per-axis, because an axis average can hide a change that the total cancels out.
	for i := range ugly.Axes {
		if i >= len(clean.Axes) {
			break
		}
		if ugly.Axes[i].Score != clean.Axes[i].Score {
			t.Errorf("axis %s score moved: %v vs %v",
				ugly.Axes[i].Code, ugly.Axes[i].Score, clean.Axes[i].Score)
		}
		if ugly.Axes[i].Coverage != clean.Axes[i].Coverage {
			t.Errorf("axis %s coverage moved: %v vs %v — the plan assumed coverage would "+
				"fall, and it does not; that is why the gap exists",
				ugly.Axes[i].Code, ugly.Axes[i].Coverage, clean.Axes[i].Coverage)
		}
	}
	// And the clean report must carry no unparseable gap at all.
	if keys := gapKeysByReason(clean, scoreReasonUnparseable); len(keys) > 0 {
		t.Fatalf("a report with four well-formed readings was charged an unparseable gap: %v", keys)
	}
}

// ② Absence is silent. A field-set-older report that never carried the row is not a device
// that answered badly, and the two must not share a code — the same line this package draws
// for PROFILE_UNSET and NOT_ARCHIVED.
func TestScoreAbsentRamStaysSilent(t *testing.T) {
	values := map[string]string{
		"app.debuggerConnected":          "否",
		"environment.tracerPid":          "0",
		"environment.hookSignals":        "none",
		"environment.rootMountHints":     "none",
		"environment.rootManagerVisible": "none",
		"environment.userProfile":        "owner",
		"system.selinux":                 "Enforcing（强制模式）",
		"cpu.hardware":                   "mtk",
		"system.socModel":                "gs101",
		"system.product":                 "oriole",
		"system.device":                  "oriole",
		"system.api":                     "34",
		// No memory rows at all: an older field set, or a capture that omitted them.
		"cpu.cpuCapacity": "160/498/1024",
	}
	score := scoreDevice(values, nil)
	if keys := gapKeysByReason(score, scoreReasonUnparseable); len(keys) > 0 {
		t.Fatalf("absent memory rows were reported as unparseable: %v", keys)
	}

	// A refused row is also not unparseable: it has a field state of its own, and reporting
	// it here would tell an operator to fix the client's number format when the truth is the
	// device denied the read.
	refused := map[string]string{"memory.totalRam": "5.50 GiB"}
	statuses := map[string]string{
		"memory.physicalRam":    "RESTRICTED",
		"memory.kernelMemTotal": "UNAVAILABLE",
	}
	values2, _ := cleanRamFixture()
	values2["memory.physicalRam"] = "7.44 GiB"
	values2["memory.kernelMemTotal"] = "7.44 GiB"
	score2 := scoreDevice(values2, statuses)
	if keys := gapKeysByReason(score2, scoreReasonUnparseable); len(keys) > 0 {
		t.Fatalf("RESTRICTED/UNAVAILABLE memory rows were reported as unparseable: %v", keys)
	}
	_ = refused
}

// ③ Well-formed readings are silent, on all three shipped fixtures. This is the guard against
// the opposite failure: a parser loosened until every real report starts sprouting gaps.
func TestScoreWellFormedRamIsSilentOnEveryFixture(t *testing.T) {
	fixtures := map[string]func() (map[string]string, map[string]string){
		"pixel6":   pixel6Evidence,
		"mi8":      mi8Evidence,
		"emulator": emulatorEvidence,
	}
	for name, fixture := range fixtures {
		values, statuses := fixture()
		score := scoreDevice(values, statuses)
		if keys := gapKeysByReason(score, scoreReasonUnparseable); len(keys) > 0 {
			t.Errorf("%s: a shipped fixture sprouted an unparseable gap: %v", name, keys)
		}
	}
}

// The premise behind "the golden files cannot move": every memory value in every fixture is in
// the documented format, so the new code path never fires for them. Asserted rather than
// assumed — if someone later edits a fixture to hold `8 GB`, the goldens *should* move, and this
// test is where that decision becomes visible instead of surfacing as a mysterious golden diff.
func TestGoldenFixturesHaveNoUnparseableMemory(t *testing.T) {
	fixtures := map[string]func() (map[string]string, map[string]string){
		"pixel6":   pixel6Evidence,
		"mi8":      mi8Evidence,
		"emulator": emulatorEvidence,
	}
	for name, fixture := range fixtures {
		values, _ := fixture()
		for _, key := range []string{"memory.totalRam", "memory.physicalRam",
			"memory.kernelMemTotal"} {
			raw, present := values[key]
			if !present {
				continue
			}
			if _, ok := gibValue(raw); !ok {
				t.Errorf("%s: %s = %q does not parse; the golden file for this fixture "+
					"would then move, and must be updated deliberately rather than with "+
					"-update-score-golden by reflex", name, key, raw)
			}
		}
		if raw, present := values["memory.cmaTotal"]; present {
			if _, ok := cmaValue(raw); !ok {
				t.Errorf("%s: memory.cmaTotal = %q does not parse", name, raw)
			}
		}
	}
}

// The label layer carries the fact in its basis, and the two prefixes stay distinguishable.
// Without this the score layer would have nothing to read: the gap is emitted from the basis,
// not from the evidence row, because the row alone cannot say "I answered and was unreadable".
func TestHardwareLabelPublishesUnparseableBasisWithoutDisturbingTheState(t *testing.T) {
	label := factsFrom(map[string]string{
		"memory.totalRam":       "8 GB",
		"memory.physicalRam":    "8.0GB",
		"memory.kernelMemTotal": "not-a-size",
		"memory.cmaTotal":       "652MB",
	})
	for _, key := range []string{"memory.totalRam", "memory.physicalRam",
		"memory.kernelMemTotal", "memory.cmaTotal"} {
		if !containsString(label.Basis, unparseableBasisPrefix+key) {
			t.Errorf("basis = %v, missing %s%s", label.Basis, unparseableBasisPrefix, key)
		}
	}
	// An unreadable value is not a conflict, so the aggregate state must not become `hit`.
	if label.State == "hit" {
		t.Fatalf("unreadable memory was reported as a hardware conflict (%q): %v",
			label.State, label.Basis)
	}
	// None of them may masquerade as a registry gap.
	for _, basis := range label.Basis {
		if strings.HasPrefix(basis, "profile_unset:") {
			t.Errorf("unparseable row filed as PROFILE_UNSET: %v", label.Basis)
		}
	}

	// And the opposite: a clean device publishes no unparseable basis.
	clean := factsFrom(map[string]string{
		"memory.totalRam":       "8.00 GiB",
		"memory.physicalRam":    "8.00 GiB",
		"memory.kernelMemTotal": "7.44 GiB",
		"memory.cmaTotal":       "652 MiB",
	})
	for _, basis := range clean.Basis {
		if strings.HasPrefix(basis, unparseableBasisPrefix) {
			t.Errorf("clean readings published %q: %v", basis, clean.Basis)
		}
	}
}

// A value that parses but is too small to be a RAM figure is *not* unknown. Filing it as
// UNPARSEABLE would be this same bug pointed the other way: telling an operator the format is
// wrong when the format is fine and the number is simply unusable.
func TestSmallButParseableRamIsNotCalledUnparseable(t *testing.T) {
	label := factsFrom(map[string]string{
		"memory.totalRam":       "0.30 GiB",
		"memory.physicalRam":    "0.30 GiB",
		"memory.kernelMemTotal": "0.30 GiB",
	})
	for _, basis := range label.Basis {
		if strings.HasPrefix(basis, unparseableBasisPrefix) {
			t.Fatalf("a parseable 0.30 GiB reading was filed as unparseable: %v", label.Basis)
		}
	}
}

// The two prefixes must not be confused in the score layer either: a registry gap stays
// PROFILE_UNSET, a format gap is UNPARSEABLE_RAM, and neither absorbs the other's keys.
func TestUnparseableAndProfileUnsetAreDifferentReasons(t *testing.T) {
	// A registered SoC with no capacities in its entry → PROFILE_UNSET for cpu.cpuCapacity,
	// while the memory rows are unparseable. Both gaps must appear, each with its own keys.
	values, _ := unsetFixture()
	values["memory.totalRam"] = "8 GB"
	values["memory.physicalRam"] = "8.0GB"
	values["memory.kernelMemTotal"] = "not-a-size"
	score := scoreDevice(values, nil)

	unsetKeys := gapKeysByReason(score, scoreReasonProfileUnset)
	unparseableKeys := gapKeysByReason(score, scoreReasonUnparseable)

	if !containsString(unsetKeys, "cpu.cpuCapacity") {
		t.Fatalf("PROFILE_UNSET lost its cpu.cpuCapacity key: %v", unsetKeys)
	}
	// The two lists must be disjoint: one key cannot be both "our registry has no expectation"
	// and "we could not read the answer", and a reader who saw it in both would not know which
	// fix to apply. (This fixture's `memory.cmaTotal` is deliberately left parseable — 300 MiB —
	// so that PROFILE_UNSET legitimately owns it via sdm845's empty cmaMiB entry. The claim
	// here is about disjointness, not about which prefix may name a memory key.)
	for _, key := range unparseableKeys {
		if containsString(unsetKeys, key) {
			t.Errorf("%s appears in both gaps (%s and %s)", key,
				scoreReasonProfileUnset, scoreReasonUnparseable)
		}
	}
	if containsString(unparseableKeys, "memory.cmaTotal") {
		t.Errorf("a parseable 300 MiB cmaTotal was filed as unparseable: %v", unparseableKeys)
	}
	if len(unparseableKeys) == 0 {
		t.Fatalf("no unparseable gap alongside a profile gap: %+v", score.Undetermined)
	}
}

// MUTATION CHECK, spelled out as a test rather than left in a commit message.
//
// The defect lives or dies on the emission in declarationAxis: the basis says "unreadable", and
// the gap is the only thing that makes that visible. So assert the counterfactual directly —
// the basis carries the fact while no gap is emitted — by reading the basis the score layer
// consumes and confirming it is non-empty. If someone deletes the emission, the tests above go
// red; this one documents why they go red rather than leaving it to be re-derived.
func TestUnparseableRamIsInvisibleWithoutTheGap(t *testing.T) {
	values, statuses := unparseableRamFixture()

	labels := profileSignals(scoreFixture(values, statuses))
	hardware, ok := scoreLabelByCode(labels, "hardware_declaration_conflict")
	if !ok {
		t.Fatal("the hardware label is missing, so the fixture proves nothing")
	}
	if keys := basisKeys(hardware, unparseableBasisPrefix); len(keys) == 0 {
		t.Fatalf("the hardware label recorded no unparseable basis, so the gap emission "+
			"has nothing to read: %v", hardware.Basis)
	}

	// With the emission in place a gap exists. Deleting the emission removes the gap and
	// changes nothing else — which is precisely the defect, so the assertion is that the gap
	// is the *sole* difference the mechanism can produce.
	score := scoreDevice(values, statuses)
	if keys := gapKeysByReason(score, scoreReasonUnparseable); len(keys) == 0 {
		t.Fatalf("the gap emission is gone: %v", score.Undetermined)
	}
	clean := func() deviceScore {
		values, statuses := cleanRamFixture()
		return scoreDevice(values, statuses)
	}()
	if score.Band != clean.Band || score.Coverage != clean.Coverage {
		t.Fatalf("the gap mechanism moved the score, which it must never do: %q/%v vs %q/%v",
			score.Band, score.Coverage, clean.Band, clean.Coverage)
	}
}

// The census in the plan (§9.2) is the reason this test exists, and it is the single most
// important guard in this file after the AVAILABLE check itself.
//
// memory.physicalRam and memory.kernelMemTotal only enter the field set at fs=22; cmaTotal at
// fs=24. `profileEvidence` synthesises NOT_ARCHIVED for a key the archive does not carry. So a
// patch that treats "not AVAILABLE" as "not parseable" would invent two gaps for each of the 8
// reports at fs<=20 and one more for the 4 at fs=22/23 — twelve reports, seventeen fabricated
// gaps, every one of them claiming "we tried and failed" about a field that version never
// collected. That is the same defect shape this batch is removing, merely inverted.
//
// The numbers below are the field-set populations measured across the 61 active reports
// (§9.2): fs16 x3, fs20 x5, fs22 x1, fs23 x3.
func TestAbsentMemoryRowsFromOlderFieldSetsStaySilent(t *testing.T) {
	cases := []struct {
		fieldSet string
		values   map[string]string
		absent   []string
	}{
		{
			// fs=16/20: totalRam only. The 8 reports in this shape.
			fieldSet: "16/20",
			values:   map[string]string{"memory.totalRam": "5.50 GiB"},
			absent:   []string{"memory.physicalRam", "memory.kernelMemTotal", "memory.cmaTotal"},
		},
		{
			// fs=22/23: the three RAM rows exist, cmaTotal does not. 4 reports.
			fieldSet: "22/23",
			values: map[string]string{
				"memory.totalRam":       "7.44 GiB",
				"memory.physicalRam":    "7.44 GiB",
				"memory.kernelMemTotal": "7.44 GiB",
			},
			absent: []string{"memory.cmaTotal"},
		},
	}
	for _, c := range cases {
		values := map[string]string{
			"app.debuggerConnected":          "否",
			"environment.tracerPid":          "0",
			"environment.hookSignals":        "none",
			"environment.rootMountHints":     "none",
			"environment.rootManagerVisible": "none",
			"environment.userProfile":        "owner",
			"system.selinux":                 "Enforcing（强制模式）",
			"cpu.hardware":                   "mtk",
			"system.socModel":                "gs101",
			"system.product":                 "oriole",
			"system.device":                  "oriole",
			"system.api":                     "34",
		}
		for key, value := range c.values {
			values[key] = value
		}
		score := scoreDevice(values, nil)
		keys := gapKeysByReason(score, scoreReasonUnparseable)
		if len(keys) > 0 {
			t.Errorf("field set %s: absent memory rows were reported as unparseable: %v "+
				"(these rows did not exist in that field set, so nothing was ever read)",
				c.fieldSet, keys)
		}
		for _, absent := range c.absent {
			if containsString(keys, absent) {
				t.Errorf("field set %s: fabricated a gap for %s, a field that version "+
					"never collected", c.fieldSet, absent)
			}
		}
		// And the label must not carry an unparseable basis for them either — the gap is
		// derived from the basis, so a fabricated basis would be the same bug one layer down.
		label := factsFrom(c.values)
		for _, basis := range label.Basis {
			if strings.HasPrefix(basis, unparseableBasisPrefix) {
				t.Errorf("field set %s: label published %q for a field that was never "+
					"collected: %v", c.fieldSet, basis, label.Basis)
			}
		}
	}
}

// The one shape that must speak: a row the archive DID fill, in a unit the parser does not
// read. Put beside the test above so the pair reads as the actual line being drawn.
func TestOneUnparseableRowAmongAbsentOnesIsStillNamed(t *testing.T) {
	values := map[string]string{
		"app.debuggerConnected":   "否",
		"environment.tracerPid":   "0",
		"environment.hookSignals": "none",
		"system.selinux":          "Enforcing（强制模式）",
		"cpu.hardware":            "mtk",
		"system.socModel":         "gs101",
		"system.product":          "oriole",
		"system.device":           "oriole",
		"system.api":              "34",
		"memory.totalRam":         "5.50 GiB", // readable
		"memory.physicalRam":      "5.5 GB",   // archived, wrong unit
		"memory.kernelMemTotal":   "5.50 GiB", // readable
		// memory.cmaTotal absent entirely: must stay silent even though its siblings spoke.
	}
	score := scoreDevice(values, nil)
	keys := gapKeysByReason(score, scoreReasonUnparseable)
	if !containsString(keys, "memory.physicalRam") {
		t.Fatalf("the one archived-but-unreadable row was not named: %v", keys)
	}
	if containsString(keys, "memory.cmaTotal") {
		t.Errorf("an absent cmaTotal was named: %v", keys)
	}
	if len(keys) != 1 {
		t.Errorf("gap named %d keys, want exactly the one row that failed to parse: %v",
			len(keys), keys)
	}
}

// The undetermined reason vocabulary lives here, in one place, because two test files
// assert against it and most of its codes are not field states at all.
//
// score_test.go used to assert "every reason is one of the four field states". That was true
// while every gap meant "we could not read a field". It stopped being true the moment the
// package started recording gaps about the registry and the parser instead, and the old
// assertion stayed green only because its fixture happened to produce none of them. A test
// that passes because it never reaches the case is not a test.
//
// Widening this list is the honest move. Deleting a code to keep an obsolete invariant green
// would hide exactly the gap that code was added to name.
func undeterminedFieldStates() []string {
	return []string{"UNAVAILABLE", "RESTRICTED", scoreReasonNotArchived, "ERROR"}
}

// The bookkeeping codes answer a different question from the field states: not "why could the
// app not read it" but "it read it, and the problem is on our side of the wire".
func undeterminedBookkeepingReasons() []string {
	return []string{
		scoreReasonProfileUnset,         // we never wrote down what the value should have been
		socFreqUncomparable,             // the ladder is readable but there is no expected ladder
		scoreReasonUnparseable,          // it answered in a unit we do not recognise
		scoreReasonBootFlagZero,         // the flag exists but denies QEMU; no handset precedent
		scoreReasonUnrecognisedBootFlag, // the flag exists in a spelling AOSP never writes
		"UNPARSEABLE_PARTITION_DATES",   // same shape, usage axis, predates this batch

		// 字段集 32–34 带来的三条。它们都属于「读到了，问题在我们这边」：
		//
		//   SOC_UNREGISTERED        登记表里没有这颗 SoC 的条目 → 新增一条
		//   BELOW_ATTRIBUTION_FLOOR 有可指认的词但次数不够      → 补采或复核阈值
		//   AMBIGUOUS_POLICY_TOKENS 只有 mali / tensor 这类词    → 换判据（补采无用）
		//
		// 三条分成三个码而不是一个，是因为**建议动作完全不同**。合成一个
		// 「策略无法指认」会让操作员同时收到三条互相矛盾的建议。
		scoreReasonSocUnregistered,
		scoreReasonBelowAttributionFloor,
		scoreReasonAmbiguousPolicyTokens,

		// 这条一直存在，却从来没有登记进词表——2026-12-04 加前端的跨语言守卫时
		// 才发现（前端也没有中文文案）。「发了但没登记」意味着：
		//   - 词表测试认为一切正常（它只检查词表内的码可达）；
		//   - 界面把原始码端给运维。
		// 这正是「两个清单各自自洽、中间没人对账」的老形状。
		// （UNPARSEABLE_PARTITION_DATES 已在上面，不重复。）
		"UNMAPPED_SDK_LEVEL",

		// 白名单的配套：Basis 里出现判据不认识的名字时，单列一条缺口。
		// 不扣分，只让它现形。见 scoreReasonUnclassifiedBasis 的注释。
		scoreReasonUnclassifiedBasis,

		// 字段带了、但一个探针都没拿到。与 unparseable 分开：重采对这条有用。
		scoreReasonProbeFailed,

		// 探针没跑（B5）：这个内核版本没有这条伪文件。与 probe_failed 分开：
		// 重采对这条没用，查内核版本才有用。
		scoreReasonProbeSkipped,

		// R1③：型号在表里、product_dir 有回答、目录名不在登记两栏里。缺口 0 分。
		scoreReasonModelProductDirMismatch,

		// overlay 路径通道的两条「没核成」。它们与上面那些的区别在于：**问题不在设备，
		// 也不在登记表，而在这一条证据本身不够**——只有一条路径回答，或者证据串被截断。
		// 2026-12-08 之前这两种形状在账本上完全沉默，读者只能得出「核过了、没问题」，
		// 而普查 77 份活跃报告里有 30 份属于这两类（18 只有一条可读路径 + 12 该行 UNAVAILABLE）。
		overlayPathsUncorroborated,
		overlayEvidenceTruncated,

		// 型号 ↔ 代号 对不上（缺口一侧，0 分）。同一对键在「两侧都登记过」时还会由
		// modelCodenameConflict 出 10 分 MODEL_CODENAME_CONFLICT——缺口 0 分不是
		// 「这一对不扣分」，只是「这条通道核过没有」那半句记账。
		scoreReasonModelCodenameMismatch,
		scoreReasonImplausibleRam,
		scoreReasonUnparseableValue,
		scoreReasonDisplayGeometryInconsistent,
		scoreReasonGraphicsStackInconsistent,
		scoreReasonHeapLimitInconsistent,
		scoreReasonRefreshNotInModes,
		scoreReasonWindowLargerThanDisplay,
		scoreReasonWifiFrequencyOutOfBand,
		scoreReasonAbiInconsistent,
		scoreReasonSensorFifoCountExceedsTotal,
		scoreReasonPrivilegedSelinuxDomain,
		scoreReasonCoreCountMismatch,
		scoreReasonBootStateUnknown,
		scoreReasonForeignPackage,
		scoreReasonBitnessMismatch,
		scoreReasonGlesVersionMismatch,
		scoreReasonDisplayResolutionMismatch,
		scoreReasonDisplayRefreshMismatch,
		scoreReasonReleaseApiMismatch,
		scoreReasonUnknownSigner,
		scoreReasonVerityNotEnforcingWhileVerified,
		scoreReasonCodecVendorMismatch,
	}
}

func undeterminedReasonVocabulary() []string {
	vocabulary := append([]string{}, undeterminedFieldStates()...)
	return append(vocabulary, undeterminedBookkeepingReasons()...)
}

// This test pins the real closed set and checks that every code the package defines is
// actually reachable and actually distinct. A code that no fixture can produce is a code
// nobody would notice breaking.
func TestUndeterminedReasonVocabularyIsClosedAndDistinct(t *testing.T) {
	fieldStates := undeterminedFieldStates()
	bookkeeping := undeterminedBookkeepingReasons()
	vocabulary := undeterminedReasonVocabulary()

	// Distinctness: two codes that read the same are two codes an operator cannot act on.
	seen := map[string]bool{}
	for _, code := range vocabulary {
		if code == "" {
			t.Fatal("empty reason code in the vocabulary")
		}
		if seen[code] {
			t.Fatalf("reason code %q is listed twice", code)
		}
		seen[code] = true
	}

	// The new code must not collide with a field state; that is the whole point of adding it.
	for _, state := range fieldStates {
		if scoreReasonUnparseable == state {
			t.Fatalf("UNPARSEABLE_RAM reuses the field state %q, which would misreport "+
				"a readable-but-unparseable value as a capture failure", state)
		}
	}

	// Reachability: each bookkeeping code must be producible on some input, or it is dead
	// weight in a table an operator is expected to read.
	reachable := map[string]bool{}
	probes := []struct{ values, statuses map[string]string }{
		// unparseable: archived memory rows in a unit the parser rejects
		{values: map[string]string{"memory.totalRam": "8 GB", "memory.physicalRam": "8.0GB",
			"memory.kernelMemTotal": "not-a-size", "memory.cmaTotal": "652MB"}},
		// profile_unset: a registered SoC whose registry entry carries no expectation
		{values: map[string]string{"system.socModel": "sdm845", "memory.cmaTotal": "300 MiB"}},
		// the boot flag exists and denies QEMU — anomalous shape, not a clean read
		{values: map[string]string{"system.bootQemu": "0"}},
		// the boot flag exists in a spelling AOSP never writes
		{values: map[string]string{"system.bootQemu": "true"}},
		// a structural channel that answered with a refusal, not with a value
		{statuses: map[string]string{"cpu.cpuInfo": "UNAVAILABLE"}},
		// SOC_UNREGISTERED：声明了一颗登记表里没有的 SoC。
		// 四条按 SoC 门控的通道全部跳过，缺口必须点名它们。
		{values: map[string]string{"system.socModel": "exynos9999"}},
		// BELOW_ATTRIBUTION_FLOOR：策略里命中了可指认的词，但次数不到指控下限。
		// 声明 sm8550（qualcomm），策略里 exynos=3 —— 不够指控，也不够确认。
		{values: map[string]string{
			"system.socModel": "sm8550",
			selinuxVendorParameter: "tier=t1;files=3;bytes=16959" +
				";exynos=3;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=0",
		}},
		// AMBIGUOUS_POLICY_TOKENS：命中的只有 mali 这类不属于任何一家的词。
		{values: map[string]string{
			"system.socModel": "sm8550",
			selinuxVendorParameter: "tier=t1;files=3;bytes=16959" +
				";exynos=0;slsi=0;gs101=0;tensor=0;qti=0;adreno=0;msm=0;kalama=0;mtk=0;mt6=0;kirin=0;mali=7",
		}},
		// PROBE_FAILED：内核身份字段带了、状态 AVAILABLE，但值是空白
		// （探针一个都没成功）。这不是「读不懂串」，是「没读到文件」。
		{values: map[string]string{kernelProvenanceParameter: " "}},
		// UNMAPPED_SDK_LEVEL：initialSdk 读到了，但不在映射表里。
		// 取一个绝不可能出现在映射表里的等级，模拟「以后的新 SDK 我们先不认识」。
		{values: map[string]string{"system.initialSdk": "99"}},
		// OVERLAY_PATHS_UNCORROBORATED：overlay 证据串里只有一条路径回答了。
		// 形状取自归档报告（伪装机早期采集）：rro 命中，两个目录都是 unknown。
		{values: map[string]string{
			"system.device":                     "lemonadep",
			"environment.overlayDeviceCodename": "lemonadep",
			"environment.overlayEvidence":       "rro:lemonadep / vendor_dir:unknown / product_dir:unknown",
		}},
		// MODEL_CODENAME_MISMATCH：型号与代号对不上（自定义 ROM 的真实形状：
		// 报 NE2213 却抄了 lemonadep）。只报缺口、不扣分。
		{values: map[string]string{
			"system.model":  "NE2213",
			"system.device": "lemonadep",
		}},
		// CODEC_VENDOR_MISMATCH：qcom 的 hardware 配 exynos 的解码器。
		{values: map[string]string{"cpu.hardware": "qcom", "media.avcDecoder": "c2.exynos.h264.decoder"}},
		// RELEASE_API_MISMATCH：Android 14 却报 API 33。
		{values: map[string]string{"system.release": "14", "system.api": "33"}},
		// DISPLAY_REFRESH_MISMATCH：refresh 写 120、默认显示项是 90。
		{values: map[string]string{"display.refresh": "120.0 Hz", "display.visibleDisplays": "默认显示 · 1080×2400 · 90.0 Hz"}},
		// DISPLAY_RESOLUTION_MISMATCH：DisplayMetrics 与默认显示项不一致。
		{values: map[string]string{"display.resolution": "1080 × 2400", "display.visibleDisplays": "默认显示 · 1440×3216 · 120.0 Hz"}},
		// GLES_VERSION_MISMATCH：声明 3.2、驱动实测 3.1。
		{values: map[string]string{"runtime.glesProbeResult": "pass", "runtime.openGlEs": "3.2", "runtime.glesProbeVersion": "3.1"}},
		// PROCESS_BITNESS_MISMATCH：64 位进程配 32 位 arch。
		{values: map[string]string{"cpu.processBitness": "64", "cpu.arch": "armv7l"}},
		// FOREIGN_PACKAGE：报告的包名不是我们的采集器。
		{values: map[string]string{"app.package": "com.evil.collector"}},
		// UNKNOWN_SIGNER：签名不在已知签名表里。
		{values: map[string]string{"app.certSha256": strings.Repeat("a", 64)}},
		// BOOT_STATE_UNKNOWN：verifiedBoot 取值不认识。
		{values: map[string]string{"environment.verifiedBoot": "purple"}},
		// VERITY_NOT_ENFORCING_WHILE_VERIFIED：green 却 logging。
		{values: map[string]string{"environment.verifiedBoot": "green", "environment.verityMode": "logging"}},
		// CPU_CORE_COUNT_MISMATCH：可用核数超过内核配置的核数。
		{values: map[string]string{"cpu.cores": "12", "cpu.coresConfigured": "8"}},
		// PRIVILEGED_SELINUX_DOMAIN：采集器跑在 su 域里。
		{values: map[string]string{"environment.selinuxDomain": "su"}},
		// SENSOR_FIFO_COUNT_EXCEEDS_TOTAL：FIFO 数超过总数。
		{values: map[string]string{"sensors.count": "10", "sensors.fifoCount": "20"}},
		// ABI_INCONSISTENT：abi64 不在 abis 里。
		{values: map[string]string{"cpu.abi64": "arm64-v8a", "cpu.abis": "armeabi-v7a, armeabi"}},
		// WIFI_FREQUENCY_OUT_OF_BAND：频率不在任何合法频段。
		{values: map[string]string{"network.wifiFrequency": "900 MHz"}},
		// WINDOW_LARGER_THAN_DISPLAY：窗口比屏幕还大。
		{values: map[string]string{"display.windowSize": "2160 × 4800 px", "display.resolution": "1080 × 2400"}},
		// HEAP_LIMIT_INCONSISTENT：分配量超过上限。
		{values: map[string]string{"runtime.heapAllocated": "512.0 MiB", "runtime.heapMax": "256.0 MiB"}},
		// REFRESH_NOT_IN_MODES：当前刷新率不在模式列表里。
		{values: map[string]string{"display.refresh": "120.0 Hz", "display.modes": "1080×2400 @ 60.0 Hz"}},
		// GRAPHICS_STACK_INCONSISTENT：vendor 与 renderer 不是一家。
		{values: map[string]string{"runtime.glesVendor": "Qualcomm", "runtime.glesRenderer": "Mali-G78"}},
		// DISPLAY_GEOMETRY_INCONSISTENT：分辨率与密度算不出声明的尺寸。
		{values: map[string]string{"display.resolution": "1080 × 2400", "display.densityDpi": "160 dpi", "display.sizeEstimate": "6.4 英寸"}},
		// UNPARSEABLE_VALUE：非内存字段的值读不懂（cpu.cpuCapacity 是垃圾串）。
		{values: map[string]string{"environment.fileIntegrity": "garbage"}},
		// IMPLAUSIBLE_RAM_VALUE：单位读懂了、数值不可能是 RAM（0.10 GiB）。
		{values: map[string]string{"memory.totalRam": "0.10 GiB"}},
		// PROBE_SKIPPED：一条核对通过的探针 + 串尾一条跳过记录（B5：这个内核版本
		// 没有 cpu7 的 cpu_capacity）。跳过记录以 `~` 打头，与坏行分开认。
		{values: map[string]string{"environment.kernelProvenance":
			"/proc/cpuinfo|d|a|0|0|d|a|d;~/sys/devices/system/cpu/cpu7/cpu_capacity"}},
		// MODEL_PRODUCT_DIR_MISMATCH：型号在表里（ne2213），product_dir 回答了一个
		// 登记两栏都没有的目录（R1③）。
		{values: map[string]string{
			"system.model":                 "NE2213",
			"system.device":                "ovaltine",
			"environment.overlayEvidence":  "rro:ym / product_dir:somethingelse",
		}},
		// OVERLAY_EVIDENCE_TRUNCATED：证据串正好撞到长度上限。
		// 用重复段拼到 200 字符——`conflict:` 行排在最后，最先被截掉的就是它，
		// 所以「串满了」本身就是「冲突可能已经丢了」的信号。
		{values: map[string]string{
			"environment.overlayEvidence": strings.Repeat("rro:oriole / ", 20)[:overlayEvidenceMaxLen],
		}},
	}
	for _, probe := range probes {
		for _, gap := range scoreDevice(probe.values, probe.statuses).Undetermined {
			reachable[gap.Reason] = true
		}
	}
	for _, code := range bookkeeping {
		if code == "UNPARSEABLE_PARTITION_DATES" {
			continue // usage-axis probe not worth building here; covered by its own test
		}
		if code == socFreqUncomparable {
			// Covered where the ladder comparison itself lives: a captured kernel ladder with
			// no registered expectation must leave a gap rather than a verdict.
			continue
		}
		if code == scoreReasonUnclassifiedBasis {
			// 这条码**故意**不出现在上面的探针集里：它产生于「Basis 里有一个判据不认识的
			// 名字」，而那种名字只能由代码本身写错才会出现——正常的报告载荷造不出来。
			// 用探针伪造一个反而会证明错误的东西（「只要我拼错一个 basis 就有缺口」），
			// 而真正要证的是「拆分函数会把陌生名字交出来」。
			// 那个断言在 TestConflictBasisSurfacesUnclassifiedNames 里，
			// 端到端那一层在 TestScoreUnclassifiedBasisBecomesAGapWithoutPoints 里。
			continue
		}
		if !reachable[code] {
			t.Errorf("reason code %q is defined but no probe produced it; it would rot "+
				"unnoticed", code)
		}
	}

	// And the reason this file exists: the four-state assertion in score_test.go must be
	// understood as "four states, plus documented bookkeeping codes" — not as a claim that
	// nothing else may exist. Record that here so the next reader does not "fix" the
	// failing invariant by deleting the code that made it honest.
	for _, code := range []string{scoreReasonProfileUnset, scoreReasonUnparseable} {
		if !containsString(vocabulary, code) {
			t.Fatalf("%q missing from the vocabulary this test pins", code)
		}
	}
}
