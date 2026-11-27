package main

import (
	"strings"
	"testing"
)

// The channel's anchor used to be the declared SoC, which meant the declaration could switch the
// channel off: pick an SoC the registry has no measured ladder for, and every capture comes back
// "could not compare" instead of "does not match".
//
// Measured 2026-11-27 on the Pixel 6 (<serial-custom>): report c2bee523 declared gs101 and report
// be09b564, sixteen minutes later on the same handset, declared kalama/sm8550. The
// `cpu.cpufreqTable` was byte-identical in both. The first was compared and agreed; the second
// carried SOC_FREQ_UNCOMPARABLE. No property the disguise touched could reach the kernel's OPP
// ladder, and yet the ladder stopped being read.
//
// These tests hold the second half of that fix: when the declaration has no ladder of its own,
// the ladder is asked who it belongs to.

// The ladder both of those reports carried.
const disguisedPixelLadder = "300000/574000/738000/930000..1803000;" +
	"400000/553000/696000/799000..2253000;" +
	"500000/851000/984000/1106000..2802000"

func TestUndeclaredLadderIsAttributedToItsOwner(t *testing.T) {
	// sm8550 is the SoC an SM-S911B disguise declares. Whether it is absent from the registry or
	// present without a measured ladder, the outcome must be the same: the ladder still speaks.
	for _, soc := range []string{"sm8550", "kalama", "samsung-unregistered"} {
		compared, agree, detail := socFreqComparison(soc, disguisedPixelLadder)
		if !compared {
			t.Fatalf("%s: the ladder was not compared at all, so the channel is off again", soc)
		}
		if agree {
			t.Fatalf("%s: a gs101 ladder was accepted for %s", soc, soc)
		}
		if !strings.Contains(detail, "gs101") {
			t.Fatalf("%s: the detail must name the SoC that owns the ladder, got %q", soc, detail)
		}
		if strings.Contains(detail, "无法比较") && !strings.Contains(detail, "不是「无法比较」") {
			t.Fatalf("%s: the detail still reports the old uncomparable wording: %q", soc, detail)
		}
	}
}

func TestHonestDeclarationWithItsOwnLadderIsUnchanged(t *testing.T) {
	// The fix above must not have turned the honest path into a finding. gs101 has a ladder, so
	// the owner lookup is never consulted and the answer is the ordinary one.
	compared, agree, detail := socFreqComparison("gs101", disguisedPixelLadder)
	if !compared || !agree || detail != "" {
		t.Fatalf("gs101 vs its own capture: compared=%v agree=%v detail=%q", compared, agree, detail)
	}
}

func TestAttributionStaysSilentWhenNoSoCLaimsTheLadder(t *testing.T) {
	// A ladder this registry has never seen, under a declaration it also has never seen. There is
	// no opinion to have, and inventing one would be the fail-closed mirror of the original bug.
	unknown := "111111/222222..3333333;444444/555555..6666666"
	compared, agree, detail := socFreqComparison("unregistered-soc", unknown)
	if compared || agree || detail != "" {
		t.Fatalf("an unattributable ladder produced a verdict: compared=%v agree=%v detail=%q",
			compared, agree, detail)
	}
}

func TestAttributionDoesNotFireOnAShortMeasurement(t *testing.T) {
	// Two of gs101's three clusters. The owner lookup requires every registered cluster, so this
	// is not attributed to gs101 — a truncated capture must not be promoted to a finding against
	// whatever SoC the device happens to declare.
	short := "300000/574000/738000/930000..1803000;400000/553000/696000/799000..2253000"
	compared, _, _ := socFreqComparison("sm8550", short)
	if compared {
		t.Fatal("a two-cluster truncation was attributed to a full-ladder SoC")
	}
}

func TestDisguisedDeclarationIsPricedByTheExistingCode(t *testing.T) {
	// One cause, one deduction (R2): the disguise is priced by SOC_FREQ_TABLE_MISMATCH, the code
	// that already exists, rather than by a new one that would need its own weight and would
	// double-price a single contradiction.
	//
	// The declaration resolves through socProfiles (sm8550 is a registered *chip*), but sm8550 has
	// no entry in socFreqTables (no measured *ladder*). That asymmetry is exactly what the
	// disguise exploited, and it is why the two tables are not the same table.
	score := freqScore(map[string]string{
		"system.boardPlatform": "kalama",
		"system.socModel":      "sm8550",
		"cpu.cpufreqTable":     disguisedPixelLadder,
	}, nil)
	found := freqDeductions(t, score)
	if len(found) != 1 {
		t.Fatalf("disguised ladder produced %d deductions, want exactly 1 (R2)", len(found))
	}
	if found[0].Code != "SOC_FREQ_TABLE_MISMATCH" {
		t.Fatalf("disguised ladder priced as %q", found[0].Code)
	}
	if !strings.Contains(found[0].Detail, "gs101") {
		t.Fatalf("the deduction must name the SoC that owns the ladder, got %q", found[0].Detail)
	}
	if gaps := freqGaps(t, score); len(gaps) != 0 {
		t.Fatalf("a decided ladder left %d gaps behind; it should be a verdict, not a gap", len(gaps))
	}
}

func TestHonestLadderLeavesNoFindingAndNoGap(t *testing.T) {
	// The mirror of the test above, on the same fixture shape: when the declaration and the ladder
	// agree, the channel says neither "mismatch" nor "could not compare".
	score := freqScore(map[string]string{
		"system.boardPlatform": "gs101",
		"system.socModel":      "gs101",
		"cpu.cpufreqTable":     disguisedPixelLadder,
	}, nil)
	if found := freqDeductions(t, score); len(found) != 0 {
		t.Fatalf("honest ladder produced %d deductions", len(found))
	}
	if gaps := freqGaps(t, score); len(gaps) != 0 {
		t.Fatalf("honest ladder left %d gaps", len(gaps))
	}
}
