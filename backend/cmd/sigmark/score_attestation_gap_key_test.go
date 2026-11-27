package main

import "testing"

// The attestation gap must name the field that is actually missing.
//
// Measured 2026-11-27 on report c2bee523 (honest Pixel 6, field set 29). The response carried
//
//	declaration: environment.keyProtection → NOT_ARCHIVED
//
// and, in the same document,
//
//	[AVAILABLE] environment.keyProtection = TEE
//
// A gap that names a row the report did archive, and calls it not-archived, contradicts the
// evidence sitting next to it. The operator consequence is worse than cosmetic: it sends
// someone hunting a collection bug that does not exist, while the real hole — the client never
// transports chain bytes, so nothing was ever verifiable — goes unnamed.
//
// The defect survived because `pixel6Evidence()` has no `environment.keyProtection` row at all.
// A fixture that lacks the row cannot contradict a gap that names it. That is why the test
// below adds the row explicitly instead of trusting the archived fixture to cover it.
func TestAttestationGapNamesTheFieldThatIsActuallyMissing(t *testing.T) {
	values, statuses := pixel6Evidence()
	// Real value from report c2bee523, status AVAILABLE. This is the row the old gap denied.
	values["environment.keyProtection"] = "TEE"

	score := scoreEvidenceAt(values, statuses, 2026)

	var attestationGaps []scoreUndetermined
	for _, gap := range scoreUndeterminedForAxis(score, axisDeclaration) {
		if gap.Reason == scoreReasonAttestationUnsubmitted {
			attestationGaps = append(attestationGaps, gap)
		}
	}
	if len(attestationGaps) != 1 {
		t.Fatalf("attestation gaps = %+v, want exactly one", attestationGaps)
	}
	gap := attestationGaps[0]

	if containsString(gap.Keys, "environment.keyProtection") {
		t.Fatalf("CONFIRMED DEFECT: the attestation gap names %q, but the report archived that "+
			"row as AVAILABLE=%q. A gap must name what is missing (%q), otherwise the document "+
			"contradicts its own evidence and the real absence stays unnamed.",
			"environment.keyProtection", values["environment.keyProtection"], attestationChainParameter)
	}
	if !containsString(gap.Keys, attestationChainParameter) {
		t.Fatalf("gap keys = %v, want %q: that is the row the client would fill, and until it "+
			"does, NOT_ARCHIVED is literally true of it", gap.Keys, attestationChainParameter)
	}

	// The other half of the claim: the gap is about the absent chain, not about the summary.
	// A capture that carries chain bytes reaches a decided state (here REJECTED, because the
	// bytes are garbage), and a decided state is a finding rather than a hole — so the gap
	// must disappear. If this half ever fails, the gap is keyed on the summary again.
	withChain, chainStatuses := pixel6Evidence()
	withChain["environment.keyProtection"] = "TEE"
	withChain[attestationChainParameter] = "not-a-real-chain"
	chained := scoreEvidenceAt(withChain, chainStatuses, 2026)
	for _, other := range scoreUndeterminedForAxis(chained, axisDeclaration) {
		if other.Reason == scoreReasonAttestationUnsubmitted {
			t.Fatalf("a capture carrying chain bytes still reported the attestation gap: %+v. "+
				"REJECTED is a finding, not a gap.", other)
		}
	}
}
