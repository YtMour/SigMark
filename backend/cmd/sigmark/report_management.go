package main

import (
	"context"
	"log"
	"net/http"
	"time"
)

func trashFilter(w http.ResponseWriter, r *http.Request) (bool, bool) {
	switch r.URL.Query().Get("view") {
	case "", "archive":
		return false, true
	case "trash":
		return true, true
	default:
		fail(w, 400, "invalid_report_view")
		return false, false
	}
}

type reportMutation struct {
	Action       string   `json:"action"`
	IDs          []string `json:"ids"`
	Confirmation string   `json:"confirmation,omitempty"`
}

func (input reportMutation) statement() string {
	if len(input.IDs) < 1 || len(input.IDs) > 30 {
		return ""
	}
	seen := make(map[string]bool, len(input.IDs))
	for _, id := range input.IDs {
		if !requestPattern.MatchString(id) || seen[id] {
			return ""
		}
		seen[id] = true
	}
	switch input.Action {
	case "trash":
		return `UPDATE reports SET trashed_at=now() WHERE id=ANY($1::text[]::uuid[]) AND trashed_at IS NULL`
	case "restore":
		return `UPDATE reports SET trashed_at=NULL WHERE id=ANY($1::text[]::uuid[]) AND trashed_at IS NOT NULL`
	case "purge":
		if input.Confirmation == "DELETE" {
			return `DELETE FROM reports WHERE id=ANY($1::text[]::uuid[]) AND trashed_at IS NOT NULL`
		}
	}
	return ""
}

func (s server) manageReports(w http.ResponseWriter, r *http.Request) {
	var input reportMutation
	if decodeStrict(http.MaxBytesReader(w, r.Body, 4096), &input) != nil {
		fail(w, 400, "invalid_report_selection")
		return
	}
	statement := input.statement()
	if statement == "" {
		fail(w, 400, "invalid_report_selection")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer tx.Rollback(ctx)
	// Keep trash and purge from changing the preview snapshot while an asset
	// merge or undo holds the exclusive association lock.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared(714301,5527)`); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	// Who is doing this is recorded before anything else can fail, and the credential is
	// reduced to a digest: the ledger must never become a place where a token can be read
	// back out. See report_audit.go for why this row exists at all.
	actor := requestActor(r)
	result, err := tx.Exec(ctx, statement, input.IDs)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	affected := result.RowsAffected()
	if affected != int64(len(input.IDs)) {
		// A refused batch is not a no-op — it is the shape of the 2026-11-27 incident
		// ("61 selected, 0 changed") and the shape of a stale console. The row cannot go in
		// this transaction because the transaction is about to roll back, so it is written on
		// its own connection with its own deadline: the request's context may already be gone,
		// and the question "who tried this" outlives the connection that asked it. Failure to
		// record is logged, never returned — the caller still needs the 409 that explains the
		// state, and this write must not change the answer to their request.
		auditCtx, cancelAudit := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancelAudit()
		if err := recordReportMutation(auditCtx, s.db, input.Action, input.IDs, affected,
			"selection_changed", actor); err != nil {
			log.Print("report mutation ledger write failed")
		}
		fail(w, 409, "report_selection_changed")
		return
	}
	// The applied row goes in the same transaction as the change itself: either the archive
	// moved and the ledger says so, or neither happened. A ledger written after commit can be
	// lost by a crash exactly when the incident report is being written.
	if err := recordReportMutation(ctx, tx, input.Action, input.IDs, affected, "applied", actor); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	if tx.Commit(ctx) != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{"action": input.Action, "affected": result.RowsAffected()})
}
