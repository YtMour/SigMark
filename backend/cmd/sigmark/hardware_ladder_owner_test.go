package main

// The ladder channel can be silenced by the declaration it is meant to police.
//
// socFreqComparison asks "does the kernel's ladder agree with the SoC the device claims".
// On 2026-11-27 the Pixel 6 was disguised as an SM-S911B, which moved `system.boardPlatform`
// to `kalama` (sm8550). sm8550 is registered but has no measured ladder, so the comparison
// returned `compared=false` and the report carried `SOC_FREQ_UNCOMPARABLE` — not a mismatch,
// not a pass, just silence. The measured ladder was byte-identical to the undisguised Pixel 6
// capture taken sixteen minutes earlier:
//
//	300000/574000/738000/930000..1803000;400000/553000/696000/799000..2253000;500000/851000/984000/1106000..2802000
//
// So the disguise did not defeat the check; it deleted it, using nothing but a property the
// disguise already writes. A channel whose reference point is the attacker's own claim is not
// a cross-check.
//
// socFreqLadderOwner answers the declaration-independent question instead, which is what these
// tests pin.

import (
	"strings"
	"testing"
)

// pixel6Ladder is the real capture, copied verbatim from reports be09b564 (disguised) and
// c2bee523 (undisguised). Both carry it, which is the whole point.
const pixel6Ladder = "300000/574000/738000/930000..1803000;" +
	"400000/553000/696000/799000..2253000;" +
	"500000/851000/984000/1106000..2802000"

func TestLadderOwnerIgnoresTheDeclaration(t *testing.T) {
	// The function takes only the value: there is no place to pass a declared SoC, so a
	// disguise cannot reach it. This is asserted by construction, and the test documents it.
	if got := socFreqLadderOwner(pixel6Ladder); got != "gs101" {
		t.Fatalf("ladder owner = %q, want gs101", got)
	}
}

func TestLadderOwnerIsSilentOnUnknownOrUnparseableValues(t *testing.T) {
	for name, value := range map[string]string{
		"empty":          "",
		"not a ladder":   "300000 574000 738000 930000",
		"unknown ladder": "111/222/333/444..555",
		"too few blocks": "300000/574000/738000/930000..1803000",
		"non numeric":    "abc/def/ghi/jkl..mno",
	} {
		if got := socFreqLadderOwner(value); got != "" {
			t.Errorf("%s: owner = %q, want no opinion (a guess here becomes a false accusation)",
				name, got)
		}
	}
}

// TestLadderOwnerSeparatesRegisteredSoCs is the guard against the function degenerating into
// "always return the only entry". Both registered ladders must be told apart, and neither may
// be returned for the other's value.
func TestLadderOwnerSeparatesRegisteredSoCs(t *testing.T) {
	mi8Ladder := "300000/403200/480000/576000..1420800;825600/902400/979200/1056000..1843200"
	if got := socFreqLadderOwner(pixel6Ladder); got != "gs101" {
		t.Fatalf("pixel6 ladder owner = %q, want gs101", got)
	}
	if got := socFreqLadderOwner(mi8Ladder); got != "sdm845" {
		t.Fatalf("mi8 ladder owner = %q, want sdm845", got)
	}
	if socFreqLadderOwner(pixel6Ladder) == socFreqLadderOwner(mi8Ladder) {
		t.Fatal("two different registered ladders resolved to the same SoC")
	}
}

// TestDisguisedDeclarationStillHasAnOwner is the regression case for the incident. Declaring a
// registered SoC with no ladder (sm8550) used to make every frequency-based check silent. The
// owner function must still name gs101 in that situation, because that is the only thing that
// keeps the channel alive when the declaration is hostile.
func TestDisguisedDeclarationStillHasAnOwner(t *testing.T) {
	// sm8550 is registered but carries no ladder — this is the condition that created the hole.
	if table, ok := socFreqTables["sm8550"]; ok && (table.prefix != "" || len(table.clusterPeaks) != 0) {
		t.Skip("sm8550 now has a measured ladder; the incident this test guards cannot recur this way")
	}
	// The owner function answers unambiguously against the ladder itself.
	if got := socFreqLadderOwner(pixel6Ladder); got != "gs101" {
		t.Fatalf("owner = %q, want gs101; the disguised report's ladder is a Pixel 6 ladder", got)
	}
	// And socFreqComparison now uses that answer instead of going quiet. This assertion used to be
	// the opposite (`compared == false`): at the time, silence was all the comparison could produce
	// for a declaration with no ladder, and the test documented that limitation. The fallback in
	// socFreqComparison removed the limitation, so the same input now yields a verdict — a
	// disagreement, not a comparison failure. Flipping this assertion is the point of the change,
	// not a relaxation of it.
	compared, agree, detail := socFreqComparison("sm8550", pixel6Ladder)
	if !compared {
		t.Fatal("socFreqComparison went silent on a gs101 ladder declared as sm8550")
	}
	if agree {
		t.Fatal("socFreqComparison accepted a gs101 ladder for sm8550")
	}
	if !strings.Contains(detail, "gs101") {
		t.Fatalf("detail must name the ladder's owner, got %q", detail)
	}
}

// TestLadderOwnerAgreesWithComparisonOnHonestDevices keeps the two functions from drifting: on
// a device that declares its real SoC, both must name the same thing.
func TestLadderOwnerAgreesWithComparisonOnHonestDevices(t *testing.T) {
	for soc, value := range map[string]string{
		"gs101":  pixel6Ladder,
		"sdm845": "300000/403200/480000/576000..1420800;825600/902400/979200/1056000..1843200",
	} {
		compared, agree, detail := socFreqComparison(soc, value)
		if !compared || !agree {
			t.Fatalf("%s: honest device rejected by socFreqComparison (compared=%v agree=%v %s)",
				soc, compared, agree, detail)
		}
		if got := socFreqLadderOwner(value); got != soc {
			t.Errorf("%s: owner = %q, want %q", soc, got, soc)
		}
	}
}
