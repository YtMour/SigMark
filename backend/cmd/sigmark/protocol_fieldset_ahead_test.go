package main

// The two 400s that look identical to the app but have opposite remedies.
//
// A report whose field set is newer than the server's is rejected by the same branch that
// rejects a malformed payload, so the phone used to print one message for both: "usually the
// captured fields and the backend version disagree, update the app and capture again".
// Measured on 2026-11-27 that advice was actively wrong: the APK was current and the
// deployed container still carried field set 28, so recapturing the phone produced another
// 400 every time. Rebuilding the server was the fix, and nothing in the response said so.
//
// Keeping the codes apart is what lets the app tell the operator which side to touch.

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func submitProbe(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	s := server{token: "test-token", batch: "lan-direct"}
	h := s.routes()
	r := httptest.NewRequest("POST", "/api/v1/reports", strings.NewReader(body))
	r.Header.Set("X-SigMark-Client", "android-lan")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var decoded map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("response body is not JSON: %q", w.Body.String())
		}
	}
	return w.Code, decoded
}

// reportWithFieldSet builds the smallest payload that survives decodeStrict. Only the fields
// the Report struct actually declares may appear — decodeStrict rejects anything else — and
// requestId must already match requestPattern, because the version branch sits behind the
// decoder and a rejected decode would mask it.
func reportWithFieldSet(fieldSet int) string {
	return fmt.Sprintf(`{"schemaVersion":4,"requestId":"9f1c0d2e-8a4b-4c6d-9e0f-1a2b3c4d5e6f",`+
		`"capturedAtEpochMs":1795760289959,"model":"RMX5010","androidApi":34,"appVersion":"1.23.0",`+
		`"collectorVersion":"1.23.0","fieldSetVersion":%d,"network":"wifi","metrics":[]}`, fieldSet)
}

// TestFieldSetAheadIsDistinguishable pins the diagnosis the operator needs: the server says
// which side is behind, and it says it with numbers rather than prose.
func TestFieldSetAheadIsDistinguishable(t *testing.T) {
	code, body := submitProbe(t, reportWithFieldSet(latestFieldSet+1))
	if code != 400 {
		t.Fatalf("status = %d, want 400", code)
	}
	if got := body["error"]; got != "field_set_ahead" {
		t.Fatalf("error = %v, want field_set_ahead (body %v)", got, body)
	}
	// The numbers are the whole point: they let the app write "server is at 28, the phone
	// is at 29" instead of making the operator compare builds by hand.
	if got, want := body["serverFieldSet"], float64(latestFieldSet); got != want {
		t.Errorf("serverFieldSet = %v, want %v", got, want)
	}
	if got, want := body["reportFieldSet"], float64(latestFieldSet+1); got != want {
		t.Errorf("reportFieldSet = %v, want %v", got, want)
	}
}

// TestFieldSetBehindStaysInvalid keeps the new branch narrow. An older app is a supported
// client — its report is either valid under the older contract or genuinely malformed, and
// in neither case is the server "behind". Anything that is not strictly ahead must fall
// through to the original diagnosis.
func TestFieldSetBehindStaysInvalid(t *testing.T) {
	for _, fieldSet := range []int{1, 2, latestFieldSet} {
		code, body := submitProbe(t, reportWithFieldSet(fieldSet))
		if code != 400 {
			t.Fatalf("fieldSet %d: status = %d, want 400", fieldSet, code)
		}
		if got := body["error"]; got == "field_set_ahead" {
			t.Errorf("fieldSet %d reported field_set_ahead; a report this old is not ahead "+
				"of the server and the operator would be told to rebuild the wrong side", fieldSet)
		}
	}
}

// TestFieldSetAheadIsNotAHidden401 keeps the ordering of the marker gate intact. The client
// marker is checked before the body is even decoded, so a cURL with no marker must still be
// refused with 403 rather than leaking the server's field set to an unauthenticated caller.
func TestFieldSetAheadIsNotAHidden401(t *testing.T) {
	s := server{token: "test-token", batch: "lan-direct"}
	h := s.routes()
	r := httptest.NewRequest("POST", "/api/v1/reports", strings.NewReader(reportWithFieldSet(latestFieldSet+1)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("status = %d, want 403 before the version is inspected", w.Code)
	}
	if strings.Contains(w.Body.String(), "serverFieldSet") {
		t.Error("the field-set disclosure must sit behind the client marker, not in front of it")
	}
}
