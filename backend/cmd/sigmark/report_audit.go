package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// This file exists because of one incident and three questions it could not answer.
//
// On 2026-11-27 16:32 every report in the library was soft-deleted in one statement. The API
// then returned an empty list, the database still held all 80 rows, and nobody could say who
// did it: admin_sessions recorded logins, not actions. The recovery had to go through the
// product's own restore endpoint because the alternative was hand-editing a production table.
//
// Three of the incident's four recommendations live here:
//
//  1. a row per management mutation, with the credential's digest (never the credential);
//  2. the list endpoint reporting what it is hiding, so "empty" and "all hidden" stop looking
//     identical to a caller;
//  3. /readyz reporting the archive's shape, because "61 active" silently becoming "0 active"
//     was invisible on the health probe.
//
// The lesson behind all three is the same one the scoring code keeps relearning: a query that
// cannot see a row reports "no row", and a reader cannot tell that apart from "no data".

// mutationActor is who performed a management mutation, reduced to what may be stored.
type mutationActor struct {
	Kind   string
	Digest string
}

// requestActor derives the actor from the credential the request actually carried.
//
// requireAdmin accepts two shapes and they are distinguished on purpose: a bearer token is the
// operator's own token, while a session cookie is an opaque handle minted by /login. Storing
// the cookie digest means one operator who logged in twice shows up as two digests — that is
// honest, because the server cannot prove they are the same person; the token digest is the
// stable key and is what an incident review would match on.
//
// Nothing here can be reached without requireAdmin having already accepted the request, so the
// "unattributed" fallback should not happen. It exists anyway: a mutation that *did* happen must
// never be dropped from the ledger because the actor could not be named.
func requestActor(r *http.Request) mutationActor {
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && bearer != "" {
		return mutationActor{Kind: "bearer", Digest: digest(bearer)}
	}
	if c, err := r.Cookie(sessionCookie); err == nil && sessionPattern.MatchString(c.Value) {
		return mutationActor{Kind: "session", Digest: digest(c.Value)}
	}
	return mutationActor{Kind: "unattributed", Digest: digest("admin-credential-not-in-request")}
}

// executor is the subset of pgx the audit row needs, so it can be written inside the caller's
// transaction (atomic with the mutation) or on the pool (best effort, after a rollback).
type executor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// recordReportMutation writes one audit row.
//
// When called inside the transaction it is atomic with the mutation: either the reports changed
// and the row exists, or neither happened. That is the only version of this that can be trusted,
// because a ledger written after commit can be lost by a crash exactly when it matters.
func recordReportMutation(ctx context.Context, db executor, action string, ids []string,
	affected int64, outcome string, actor mutationActor) error {
	_, err := db.Exec(ctx, `INSERT INTO report_mutations
		(action,report_ids,affected,outcome,actor_kind,actor_digest) VALUES($1,$2,$3,$4,$5,$6)`,
		action, ids, affected, outcome, actor.Kind, actor.Digest)
	return err
}

// reportMutationRow is one ledger entry as published. `ids` is the selection the request named,
// not the rows that changed — for `applied` they are the same, and for `selection_changed` the
// difference is exactly the information a reviewer needs.
type reportMutationRow struct {
	ID          int64     `json:"id"`
	Action      string    `json:"action"`
	IDs         []string  `json:"ids"`
	Affected    int64     `json:"affected"`
	Outcome     string    `json:"outcome"`
	ActorKind   string    `json:"actorKind"`
	ActorDigest string    `json:"actorDigest"`
	At          time.Time `json:"at"`
}

// listReportMutations publishes the ledger, newest first.
//
// It is deliberately admin-only rather than read-token: this is the record of who changed the
// archive, and a read-only integration (reporting dashboard, CI) has no reason to enumerate
// operator credentials' digests. The digest is not a secret, but a list of digests plus timings
// is a map of operator behaviour.
func (s server) listReportMutations(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			fail(w, 400, "invalid_limit")
			return
		}
		limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, `SELECT id,action,report_ids,affected,outcome,actor_kind,actor_digest,at
		FROM report_mutations ORDER BY at DESC,id DESC LIMIT $1`, limit)
	if err != nil {
		// An empty ledger and a missing table are different failures, and saying which one it
		// is saves the next person from re-learning the incident's lesson on this endpoint.
		if isUndefinedTable(err) {
			fail(w, 503, "mutation_ledger_missing")
			return
		}
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	items := make([]reportMutationRow, 0, limit)
	for rows.Next() {
		var item reportMutationRow
		if rows.Scan(&item.ID, &item.Action, &item.IDs, &item.Affected, &item.Outcome,
			&item.ActorKind, &item.ActorDigest, &item.At) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]any{"items": items})
}

// isUndefinedTable reports whether err is PostgreSQL's 42P01. The schema is applied at startup
// with CREATE TABLE IF NOT EXISTS, so a missing table means this binary is talking to a database
// that a different binary initialised — exactly the "stale image" shape /readyz already reports.
func isUndefinedTable(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42P01"
}

// archiveHealthSQL is one pass over the whole archive, published as the /readyz archive block.
// It is a named constant so the integration test runs the exact statement the handler runs —
// a copy pasted into a test proves the copy.
const archiveHealthSQL = `SELECT count(*) FILTER (WHERE trashed_at IS NULL),
	count(*) FILTER (WHERE trashed_at IS NOT NULL) FROM reports`

// archiveHealth is the archive's shape, published by /readyz.
//
// It is three counts and a state, not a boolean, because the incident's failure was precisely a
// collapse that a boolean would have reported as "fine": a library with 80 trashed rows and 0
// active ones answers every "is there data?" question with "no".
type archiveHealth struct {
	Active  int64  `json:"active"`
	Trashed int64  `json:"trashed"`
	Total   int64  `json:"total"`
	State   string `json:"state"`
}

const (
	archiveOK         = "ok"
	archiveEmpty      = "empty"
	archiveAllTrashed = "all_trashed"
	archiveUnknown    = "unknown"
)

// archiveStateOf names the two shapes a caller cannot tell apart from the counts alone.
//
// `empty` and `all_trashed` both publish active=0. The difference is whether anything exists at
// all: a fresh deployment is empty, and a library whose reports were all trash-filtered is
// all_trashed. Before this, both looked like a healthy "ready" probe.
func archiveStateOf(active, trashed int64) string {
	switch {
	case active > 0:
		return archiveOK
	case trashed > 0:
		return archiveAllTrashed
	default:
		return archiveEmpty
	}
}

// readArchiveHealth counts the whole archive. It is intentionally not scoped by batch or facet:
// /readyz answers for the deployment, and an operator reading it wants "how much data does this
// thing actually have", not the current UI filter.
//
// The scan is one pass over the reports table on the health path. That is acceptable here
// because the probe is called by monitoring at a low rate and the table holds captures, not
// events; when it stops being acceptable the fix is a materialised counter, not a timeout.
func (s server) readArchiveHealth(ctx context.Context) (archiveHealth, error) {
	var out archiveHealth
	err := s.db.QueryRow(ctx, archiveHealthSQL).Scan(&out.Active, &out.Trashed)
	if err != nil {
		return archiveHealth{State: archiveUnknown}, err
	}
	out.Total = out.Active + out.Trashed
	out.State = archiveStateOf(out.Active, out.Trashed)
	return out, nil
}

// reportVisibility is what a list response says about the rows it did not return.
//
// `active` and `trashed` are counted over the same batch/facet scope as `items`, but without the
// view filter, so the two numbers always describe the same universe the page came from.
type reportVisibility struct {
	Active  int64
	Trashed int64
}

func (s server) readReportVisibility(ctx context.Context, args []any) (reportVisibility, error) {
	var out reportVisibility
	err := s.db.QueryRow(ctx, reportVisibilitySQL, args...).Scan(&out.Active, &out.Trashed)
	return out, err
}

// reportVisibilitySQL counts both views over one scope. The page query adds
// `(trashed_at IS NOT NULL)=$8`; this one must not, or the two numbers would describe only the
// view the caller is already looking at and could never say what is hidden.
const reportVisibilitySQL = `SELECT count(*) FILTER (WHERE trashed_at IS NULL),
	count(*) FILTER (WHERE trashed_at IS NOT NULL) FROM reports ` + reportDimensions +
	` WHERE ` + archivePredicate + archiveFacets
