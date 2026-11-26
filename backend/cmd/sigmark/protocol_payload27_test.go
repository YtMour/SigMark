package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The Pixel 6 payload was rejected with a 400 and the app's generic message blamed the
// device clock. It was not the clock: the payload carries a RESTRICTED row with errno 13,
// and Report.valid rejects an errno row whose field is not registered as a sysfs field.
// These tests replay the real rejected payload so the failure cannot come back silently.

func loadRejectedPayload(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join(os.Getenv("TEMP"), "payload-27.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("real payload not present: %v", err)
	}
	return raw
}

func decodeRejectedReport(t *testing.T, raw []byte) Report {
	t.Helper()
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return report
}

// The whole point: this exact payload must be accepted. It is a handset with an unreadable
// module listing, which is the ordinary case, not an attack.
func TestPixelPayloadWithDeniedModuleListingIsAccepted(t *testing.T) {
	report := decodeRejectedReport(t, loadRejectedPayload(t))
	if report.FieldSetVersion != 27 {
		t.Fatalf("fieldSetVersion = %d, want 27", report.FieldSetVersion)
	}
	if !report.valid() {
		var offending []string
		for _, p := range report.Parameters {
			if !p.valid(report.SchemaVersion, report.FieldSetVersion) {
				offending = append(offending, p.Group+"."+p.Key+" status="+p.Status)
			}
		}
		t.Fatalf("the real handset payload is rejected; invalid rows: %v", offending)
	}
}

// The errno row is the reason it used to fail, so name it explicitly.
func TestDeniedModuleListingNeedsItsErrnoPathRegistered(t *testing.T) {
	row := Parameter{
		Group: "system", Key: "virtualModules", Label: "虚拟化驱动模块",
		Status: "RESTRICTED", Reason: "ACCESS_DENIED",
		Errno:  func() *int { n := 13; return &n }(),
		Source: "/sys/module",
	}
	if !row.valid(4, 27) {
		t.Fatalf("a RESTRICTED errno row must be accepted once the field has a path")
	}
}

// dmiIdentity answering "none" is the clean negative reading every handset gives. It must
// be an AVAILABLE row with a value, never a gap.
func TestDmiIdentityNoneIsAnAvailableReading(t *testing.T) {
	report := decodeRejectedReport(t, loadRejectedPayload(t))
	var found bool
	for _, p := range report.Parameters {
		if p.Group == "system" && p.Key == "dmiIdentity" {
			found = true
			if p.Status != "AVAILABLE" {
				t.Errorf("status = %q, want AVAILABLE", p.Status)
			}
			if p.Value == nil || *p.Value != "none" {
				t.Errorf("value = %v, want \"none\"", p.Value)
			}
		}
	}
	if !found {
		t.Fatalf("dmiIdentity missing from the real payload")
	}
}
