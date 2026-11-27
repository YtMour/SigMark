package main

import (
	"reflect"
	"testing"
)

// environment.capBnd (field set 29): collected, projected, archived — and deliberately not priced.
//
// ## Why there is no rule here
//
// The first version of this file tested a deduction, UNCONFINED_CAPABILITY_SET, that charged a
// process whose capability bounding set was "clearly wider than a single digit". It passed 11
// tests. It was also dead: the fixtures fed it 0x1ffffffffff, which is what `adb shell` and
// `init` report, not what an app reports.
//
// Measured on a Pixel 6 and on LDPlayer 14, with v1.23.0 collecting into its own database:
//
//	{"key":"capBnd","value":"0000000000000000","status":"AVAILABLE"}   // both devices
//
// Enumerating every process on both machines shows why. Only init, zygote and the system daemons
// hold 0x1ffffffffff; every process whose uid is an app uid (u0_a*) holds 0, on the handset and on
// the emulator alike, and no app-uid process on either machine holds anything else:
//
//	559  CapBnd: 000001ffffffffff   (Pixel 6, init/zygote/daemons)
//	 47  CapBnd: 0000000000000000   (Pixel 6, every app + a few others)
//
// That is the Android process model, not an emulator artifact: an app process is forked by zygote
// with its bounding set cleared, so this is a constant for us. A threshold over a constant can only
// ever answer "normal" — and a check that cannot fire is indistinguishable, from the outside, from
// a check that never ran. The repository has paid for that confusion before (field set 27's
// firmware channels); this file exists so it does not pay again.
//
// The field stays because it records a fact: what bounding set this process was actually given.
// That is worth archiving even when it is always zero — "the app asked and got 0" and "the app
// could not ask" are different, and the row's status distinguishes them. It is just not evidence
// of anything a score should price.
//
// ## What is still tested
//
// Collection correctness, which is independent of any judgement: the wire row is legal, both
// spellings the kernel has used are accepted, an unread file leaves a gap rather than a zero, and
// no value — real, wide, malformed or absent — can move a score. That last one is the load-bearing
// assertion now: it is what stops the rule from being reintroduced by accident.

// Measured byte-for-byte from both a Pixel 6 and an LDPlayer 14 app process. This is the value
// every capture carries, so it is the one the score must ignore.
const capBndRecorded = "0000000000000000"

// The value the dead rule charged. Kept as a test input precisely because it must still cost
// nothing: if someone reintroduces a threshold, this is the fixture that will notice.
const capBndWideBitmap = "000001ffffffffff"

// capBndFindings returns every deduction that cites the capBnd row, by code *or* by key. Keying on
// the key rather than the old code means a reinstated rule under a new name is still caught.
func capBndFindings(score deviceScore) []scoreDeduction {
	out := []scoreDeduction{}
	for _, axis := range score.Axes {
		for _, deduction := range axis.Deductions {
			hit := false
			for _, key := range deduction.Keys {
				if key == "environment.capBnd" {
					hit = true
				}
			}
			if hit {
				out = append(out, deduction)
			}
		}
	}
	return out
}

func capBndScore(value string) deviceScore {
	parameters := scoreFixture(map[string]string{"environment.capBnd": value}, nil)
	return buildDeviceScore(parameters, profileSignals(parameters), 0)
}

// The assertion the whole file now rests on. Every shape the field can take must leave the score
// untouched, because the field carries no verdict.
func TestCapBndRecordedValueIsNeverPriced(t *testing.T) {
	cases := []struct{ name, value string }{
		{"real capture (Pixel 6 / LDPlayer, the value every report carries)", capBndRecorded},
		{"the wide bitmap the removed rule used to charge", capBndWideBitmap},
		{"AOSP untrusted_app boundary", "00000000000000c0"},
		{"twelve bits, one past the old floor", "0000000000000fff"},
		{"every bit set", "ffffffffffffffff"},
		{"unpadded, as older kernels printed it", "c0"},
		{"uppercase", "00000000000000C0"},
		{"malformed", "zzzz"},
		{"hex prefix, not the kernel's format", "0x00000000000000c0"},
		{"empty", ""},
	}
	for _, c := range cases {
		score := capBndScore(c.value)
		if got := capBndFindings(score); len(got) != 0 {
			t.Errorf("%s (%q) produced a deduction %q of %d point(s) on the %s axis.\n"+
				"environment.capBnd is a recorded fact: an app process is forked by zygote "+
				"with its bounding set cleared, so the archived value is 0 on real hardware "+
				"and on emulators alike. A threshold over it can only ever report \"normal\", "+
				"and a check that cannot fire reads the same as one that never ran",
				c.name, c.value, got[0].Code, got[0].Points, got[0].Axis)
		}
	}
}

// The strongest form of the same statement, on a real capture: adding the row the device actually
// reported must leave the *whole document* identical. A rule that is silent in its own ledger but
// still moves coverage or a gap list would be caught here and not by the test above.
func TestCapBndRealPixel6CaptureIsInvisible(t *testing.T) {
	values, statuses := pixel6Evidence()
	before := buildDeviceScore(scoreFixture(values, statuses), profileSignals(scoreFixture(values, statuses)), 0)

	values["environment.capBnd"] = capBndRecorded
	after := buildDeviceScore(scoreFixture(values, statuses), profileSignals(scoreFixture(values, statuses)), 0)

	if got := capBndFindings(after); len(got) != 0 {
		t.Fatalf("the real Pixel 6 capture produced a capBnd deduction: %+v", got[0])
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("adding the really-recorded CapBnd value changed the score document.\n"+
			"before: value=%v band=%q coverage=%v\nafter:  value=%v band=%q coverage=%v\n"+
			"The value is a constant of the process model, so it must not move any number",
			before.Value, before.Band, before.Coverage,
			after.Value, after.Band, after.Coverage)
	}
}

// A refusal still costs nothing and still claims nothing. This is a collection property rather
// than a scoring one now, but it is asserted here because it is what keeps "unread" and "zero"
// distinguishable: the row's status and reason carry the difference, and neither may be
// collapsed into a finding or into a clean zero.
func TestCapBndUnreadableIsSilent(t *testing.T) {
	for _, status := range []string{"RESTRICTED", "UNAVAILABLE", "ERROR"} {
		parameters := scoreFixture(nil, map[string]string{"environment.capBnd": status})
		score := buildDeviceScore(parameters, profileSignals(parameters), 0)
		if got := capBndFindings(score); len(got) != 0 {
			t.Errorf("%s was charged %d point(s); a read that did not happen is not a finding",
				status, got[0].Points)
		}
		for _, gap := range score.Undetermined {
			for _, key := range gap.Keys {
				if key == "environment.capBnd" {
					t.Errorf("%s produced an undetermined gap naming %q (reason %q); this row has "+
						"no profileLabel and no rule, so its unread state belongs on the wire row",
						status, key, gap.Reason)
				}
			}
		}
	}
}

// A report that predates field set 29 never carried the row. It must score exactly as it did
// before the field existed — no finding, and no gap invented to explain the absence.
func TestCapBndIsSilentOnOldReports(t *testing.T) {
	values := map[string]string{
		"system.model":  "Pixel 6",
		"system.device": "oriole",
	}
	parameters := scoreFixture(values, nil)
	score := buildDeviceScore(parameters, profileSignals(parameters), 0)
	if got := capBndFindings(score); len(got) != 0 {
		t.Errorf("a report without the row produced a deduction: %+v", got[0])
	}
	for _, gap := range score.Undetermined {
		if gap.Reason == "RESTRICTED" && len(gap.Keys) == 1 && gap.Keys[0] == "environment.capBnd" {
			t.Error("a report that predates field set 29 produced a gap for the row; absence " +
				"must never be backfilled into a finding")
		}
	}
}

// The dictionary contract, which is what actually has to keep working: the row is legal at field
// set 29 and not before, and both spellings the kernel has used are accepted so that a capture is
// never rejected over formatting. The raw hex is at most 16 characters and textValid allows 512,
// so nothing here approaches a limit.
func TestCapBndBothKernelSpellingsAreLegalRows(t *testing.T) {
	for _, value := range []string{capBndRecorded, capBndWideBitmap, "c0", "1ffffffffff"} {
		row := Parameter{Group: "environment", Key: "capBnd", Label: "进程能力边界",
			Source: capBndSource, Status: "AVAILABLE", Value: strPtr(value)}
		if !row.valid(4, 29) {
			t.Errorf("value %q was rejected at field set 29", value)
		}
	}
}
