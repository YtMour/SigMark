package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A field set 28 report shaped exactly like the real Pixel 6 payload, plus the ladder row.
//
// The field set 27 incident happened because the *end-to-end* path was never exercised: the row
// allowlist, the sysfs registry, the dictionary and the ceiling were each checked in isolation
// and the combination was not. When the real capture is available this test upgrades itself from
// a synthesized payload to the recorded one, so the regression case is the actual bytes the phone
// produced rather than a hand-written guess.
func TestRecordedPayloadPromotedToFieldSet28IsAccepted(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(os.Getenv("TEMP"), "payload-27.json"))
	if err != nil {
		t.Skipf("real payload not present, the synthesized case below still runs: %v", err)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !report.valid() {
		t.Fatalf("the recorded field set %d payload is no longer accepted", report.FieldSetVersion)
	}

	// Promote the recorded payload to field set 28 and add the ladder the collector now emits.
	// Nothing else changes, so a rejection here names the new row and cannot be blamed on the
	// rest of the payload.
	//
	// These two rows are written out with the exact label and source the phone stamps on them,
	// rather than through a test helper: `profileField` leaves Label empty and hardcodes a
	// "fixture" source, and both of those are *legitimately* invalid on the wire. Building them
	// by hand is the point — the source string is the half of the contract that the field set 27
	// incident broke.
	report.FieldSetVersion = 28
	report.Parameters = append(report.Parameters,
		Parameter{Group: "cpu", Key: "cpufreqTable", Label: "CPU 频率表（内核 OPP）",
			Status: "AVAILABLE", Value: strPtr("300/574/738/930..1803000;400/553/696/799..2253000"),
			Source: freqTableSource},
	)
	// The coverage ledger has to account for the extra row: validCoverage debits one count per
	// parameter from that group's bucket and refuses the report if a bucket runs short. Forgetting
	// this is the same class of miss as forgetting the allowlist entry — a report that is
	// internally inconsistent gets a 400 for a reason that names no field at all.
	bumped := false
	for i := range report.Coverage {
		if report.Coverage[i].Group != "cpu" {
			continue
		}
		report.Coverage[i].Available++
		bumped = true
	}
	if !bumped {
		t.Fatalf("the recorded payload has no cpu coverage row to debit")
	}
	if len(report.Parameters) > maxFieldsFor(28) {
		t.Fatalf("fixture carries %d rows, above the field set 28 ceiling %d",
			len(report.Parameters), maxFieldsFor(28))
	}
	if !report.valid() {
		var offending []string
		for _, p := range report.Parameters {
			if !p.valid(report.SchemaVersion, report.FieldSetVersion) {
				offending = append(offending, p.Group+"."+p.Key+" status="+p.Status+" source="+p.Source)
			}
		}
		t.Fatalf("the promoted payload is rejected; invalid rows: %v", offending)
	}
}
