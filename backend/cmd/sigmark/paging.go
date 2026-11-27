package main

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Page size. The old constant was 30 with no way to ask for more, which is why the console
// could only ever show the newest thirty reports — the library grew past that on the first
// real collection round and the rest became invisible.
//
// 50 is the default because a reviewer scans a page by eye and thirty rows of device names
// fitted on one screen; 200 is the ceiling because each row is a whole report (≈217 archived
// parameters on field-set-29 captures) and a page is materialised in one query rather than
// streamed. Sizes in between are accepted instead of rejected: 20 is a display decision, not
// a mistake, and refusing it would turn a layout choice into an error response.
const (
	pageLimitDefault = 50
	pageLimitMax     = 200
)

func pageLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return pageLimitDefault, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > pageLimitMax {
		fail(w, 400, "invalid_limit")
		return 0, false
	}
	return n, true
}

func makeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.UTC().Format(time.RFC3339Nano) + "/" + id))
}

func parseCursor(raw string) (*time.Time, *string, error) {
	if raw == "" {
		return nil, nil, nil
	}
	invalid := errors.New("invalid cursor")
	if len(raw) > 128 {
		return nil, nil, invalid
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, nil, invalid
	}
	date, id, ok := strings.Cut(string(b), "/")
	if !ok || !requestPattern.MatchString(id) {
		return nil, nil, invalid
	}
	t, err := time.Parse(time.RFC3339Nano, date)
	if err != nil {
		return nil, nil, invalid
	}
	return &t, &id, nil
}
