package main

import "testing"

// The frequency channel has now been wrong in both directions, and both times on the same real
// handset. These fixtures are the capture itself, so the next reader can tell whether a change
// keeps the honest device clean or merely keeps the tests green.
//
// History, both measured 2026-11-27 on the Pixel 6 (<serial-custom>), two reports sixteen minutes
// apart:
//
//	be09b564  disguised as SM-S911B (boardPlatform=kalama/sm8550)
//	c2bee523  undisguised (boardPlatform=gs101)
//
// Both carried this identical `cpu.cpufreqTable`:
//
//	300000/574000/738000/930000..1803000;
//	400000/553000/696000/799000..2253000;
//	500000/851000/984000/1106000..2802000
//
// Three failure modes were found and fixed while chasing them:
//  1. the registry held only two clusters, so full-equality comparison rejected the honest
//     device against its own SoC;
//  2. the registry's peak was one aggregate maximum, so the third cluster looked like the device
//     exceeding its SoC;
//  3. the fix for (1) made a short measurement "unmeasurable", which silently disarmed the
//     channel — four existing fixtures dropped to zero deductions and that is what caught it.
//
// The third one is the reason this file exists: a fix that makes a check quiet looks exactly
// like a check that passes.

const (
	// pixel6LadderFull is the whole capture, all three clusters.
	pixel6LadderFull = "300000/574000/738000/930000..1803000;" +
		"400000/553000/696000/799000..2253000;" +
		"500000/851000/984000/1106000..2802000"
	// pixel6LadderTwoClusters drops cpu7. Some collectors truncate; the channel must still
	// compare what it has instead of going silent.
	pixel6LadderTwoClusters = "300000/574000/738000/930000..1803000;" +
		"400000/553000/696000/799000..2253000"
	// mi8LadderFull is the Mi 8 capture, both clusters, with the maxima visible.
	mi8LadderFull = "300000/403200/480000/576000..1420800;" +
		"825600/902400/979200/1056000..1843200"
	// mi8LadderAsCaptured is what report 748b904d actually archived, byte for byte: the real
	// cluster maxima are 1766400 and 2649600 — both higher than the truncated fixture above — and
	// there is a third block that duplicates cpu4 because the collector walks every cluster index
	// while the Mi 8 has only two.
	//
	// This fixture caught a fabricated registry entry. Reading the truncated capture's eleventh
	// and thirteenth values as cluster maxima put {1420800, 1843200} into the registry, which made
	// this honest device fail SOC_FREQ_TABLE_MISMATCH (-12) and drop from 100/A to 92/B. sdm845
	// therefore carries no registered peaks, and the peak check stays silent for it.
	mi8LadderAsCaptured = "300000/403200/480000/576000..1766400;" +
		"825600/902400/979200/1056000..2649600;" +
		"825600/902400/979200/1056000..2649600"
)

func TestFreqChannelRealCaptures(t *testing.T) {
	cases := []struct {
		name   string
		soc    string
		ladder string
		want   bool // want a deduction
	}{
		{"pixel6 full capture", "gs101", pixel6LadderFull, false},
		{"pixel6 truncated to two clusters", "gs101", pixel6LadderTwoClusters, false},
		{"mi8 full capture", "sdm845", mi8LadderFull, false},
		{"mi8 as captured (real peaks, duplicated cluster)", "sdm845", mi8LadderAsCaptured, false},
		{
			// The fabricated-registry-entry regression, kept as an explicit case: the truncated
			// fixture claims peaks the real device exceeds. That must stay clean, because the
			// real device is the one that is right.
			name: "mi8 with peaks above the truncated fixture", soc: "sdm845",
			ladder: mi8LadderAsCaptured, want: false,
		},
	}
	for _, tc := range cases {
		score := freqScore(map[string]string{
			"system.socModel":  tc.soc,
			"cpu.cpufreqTable": tc.ladder,
		}, nil)
		got := freqDeductions(t, score)
		if tc.want && len(got) == 0 {
			t.Errorf("%s: no deduction, want one", tc.name)
		}
		if !tc.want && len(got) != 0 {
			t.Errorf("%s: deductions = %+v, want none — this is the real handset's own ladder",
				tc.name, got)
		}
	}
}

// TestFreqChannelForgedLaddersStillFire is the other half: the three fixes must not have sanded
// off the finding. Each forgery below is a ladder a disguised device would plausibly emit.
func TestFreqChannelForgedLaddersStillFire(t *testing.T) {
	cases := []struct {
		name   string
		soc    string
		ladder string
	}{
		{
			// A gs101 declaring itself gs101 but running CPU tables from a different SoC.
			name:   "gs101 claiming an unknown low end",
			soc:    "gs101",
			ladder: "100000/200000/300000/400000..1000000;500000/600000/700000/800000..1500000",
		},
		{
			// An inflated top: the disguised device keeps the low end and edits the maxima.
			name:   "gs101 with an inflated cpu4 peak",
			soc:    "gs101",
			ladder: "300000/574000/738000/930000..1803000;400000/553000/696000/799000..3000000;500000/851000/984000/1106000..2802000",
		},
		{
			// A lowered top: cheaper to miss, but it still cannot be this SoC.
			name:   "gs101 with a lowered cpu4 peak",
			soc:    "gs101",
			ladder: "300000/574000/738000/930000..1803000;400000/553000/696000/799000..2000000;500000/851000/984000/1106000..2802000",
		},
		{
			// The whole ladder replaced by the Mi 8's, which is what a careless disguise does.
			name:   "gs101 running the Snapdragon ladder",
			soc:    "gs101",
			ladder: mi8LadderFull,
		},
	}
	for _, tc := range cases {
		score := freqScore(map[string]string{
			"system.socModel":  tc.soc,
			"cpu.cpufreqTable": tc.ladder,
		}, nil)
		if got := freqDeductions(t, score); len(got) == 0 {
			t.Errorf("%s: no deduction, want one — a forged ladder must not look clean", tc.name)
		}
	}
}

// TestFreqOwnerNamesTheRightHandset keeps the attribution honest. Naming the wrong SoC in an
// accusation is worse than naming none.
func TestFreqOwnerNamesTheRightHandset(t *testing.T) {
	if got := socFreqLadderOwner(pixel6LadderFull); got != "gs101" {
		t.Errorf("pixel6 ladder owner = %q, want gs101", got)
	}
	if got := socFreqLadderOwner(mi8LadderFull); got != "sdm845" {
		t.Errorf("mi8 ladder owner = %q, want sdm845", got)
	}
	// A truncated capture still identifies the handset only if the registry's clusters are all
	// present; two of gs101's three is not enough to accuse.
	if got := socFreqLadderOwner("100000/200000/300000/400000..1000000"); got != "" {
		t.Errorf("unknown ladder owner = %q, want no opinion", got)
	}
}

// TestFreqOwnerSeesThroughAForeignDeclaration is the incident regression, kept in this file too
// because it is the reason the ladder channel matters: the disguise edits the declaration, and
// the declaration is what the old comparison trusted.
func TestFreqOwnerSeesThroughAForeignDeclaration(t *testing.T) {
	// The disguised report declared sm8550, which has no registered ladder, so the comparison
	// against the declaration had nothing to say.
	if compared, _, _ := socFreqComparison("sm8550", pixel6LadderFull); compared {
		t.Skip("sm8550 grew a ladder; this regression no longer describes the incident")
	}
	// The ladder itself still names the real handset, without consulting the declaration.
	if got := socFreqLadderOwner(pixel6LadderFull); got != "gs101" {
		t.Fatalf("owner = %q, want gs101 — the disguise must not silence attribution", got)
	}
}
