package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The three fixes in report_audit.go all answer questions the incident could not, so each test
// here is written as "would this have told the operator what they needed at 16:41 on 2026-11-27".

// A count cannot tell a fresh deployment from a library whose rows are all hidden. Both are
// active=0. That single collision is what made /readyz say `ready` for four minutes while the
// archive was unreachable through the API.
func TestArchiveStateNamesTheShapeACountCannot(t *testing.T) {
	cases := []struct {
		active, trashed int64
		want            string
		why             string
	}{
		{61, 19, archiveOK, "正常库：有可见报告"},
		{0, 0, archiveEmpty, "全新部署：什么都没有，这是合法的"},
		{0, 80, archiveAllTrashed, "全部被软删：active=0 但库里有 80 行，这正是事故形态"},
		{1, 79, archiveOK, "只要还有一份可见，就不是全删"},
	}
	for _, c := range cases {
		if got := archiveStateOf(c.active, c.trashed); got != c.want {
			t.Errorf("archiveStateOf(%d,%d) = %q, want %q（%s）", c.active, c.trashed, got, c.want, c.why)
		}
	}
	// The two zero-active shapes must never collapse into one string: if they do, the probe is
	// back to answering "is there data?" with a single word that hides the answer.
	if archiveStateOf(0, 0) == archiveStateOf(0, 80) {
		t.Fatal("empty and all_trashed are indistinguishable")
	}
}

// The ledger must never be a place where a credential can be read back out.
func TestRequestActorStoresADigestAndNeverTheCredential(t *testing.T) {
	const token = "operator-token-value-that-must-not-be-stored"
	req := httptest.NewRequest(http.MethodPost, "/api/admin/reports/manage", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	actor := requestActor(req)
	if actor.Kind != "bearer" {
		t.Fatalf("kind = %q, want bearer", actor.Kind)
	}
	if actor.Digest == token {
		t.Fatal("the ledger would store the token itself")
	}
	if actor.Digest != digest(token) {
		t.Fatalf("digest = %q, want sha256 of the token: the point is to be able to match one "+
			"operator across entries", actor.Digest)
	}
	if len(actor.Digest) != 64 || actor.Digest == digest("") {
		t.Fatalf("digest is not a sha256 hex string: %q", actor.Digest)
	}

	// A session cookie is a handle, not a token, and it is what /login hands the console. It is
	// digests either way, and the kind is recorded because "which credential shape" is what an
	// incident review asks after "who".
	cookieReq := httptest.NewRequest(http.MethodPost, "/api/admin/reports/manage", nil)
	cookieReq.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings64('a')})
	if got := requestActor(cookieReq); got.Kind != "session" || got.Digest != digest(strings64('a')) {
		t.Fatalf("cookie actor = %+v, want session + digest of the handle", got)
	}

	// Unreachable behind requireAdmin, but an applied mutation must never be dropped because the
	// actor could not be named — so the fallback is a value, not a panic and not an empty string.
	bare := requestActor(httptest.NewRequest(http.MethodPost, "/api/admin/reports/manage", nil))
	if bare.Kind != "unattributed" || bare.Digest == "" {
		t.Fatalf("no-credential actor = %+v, want unattributed with a stable digest", bare)
	}
}

func strings64(c byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = c
	}
	return string(out)
}

// The visibility query is the one the list handler runs. Testing the constant rather than a
// re-typed copy is deliberate: a copy proves the copy.
func TestReportVisibilityPostgres(t *testing.T) {
	dsn := os.Getenv("SIGMARK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SIGMARK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	// Temp tables hide the real relation for this session only, so the test never touches the
	// archive — the same discipline repository_stats_test.go uses.
	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE reports (
		id uuid PRIMARY KEY, batch text NOT NULL, request_id uuid NOT NULL,
		received_at timestamptz NOT NULL, body jsonb NOT NULL, trashed_at timestamptz, asset_id uuid)`); err != nil {
		t.Fatal(err)
	}
	// All 80 rows of the incident batch are trashed, which is what 16:32 on 2026-11-27 looked
	// like from the API's side: every row exists, none is visible.
	if _, err := conn.Exec(ctx, `INSERT INTO reports
		SELECT gen_random_uuid(),$1,gen_random_uuid(),now(),
			jsonb_build_object('schemaVersion',4,'model','QA','parameters','[]'::jsonb),
			now(),NULL::uuid
		FROM generate_series(1,80) n`, "qa-batch"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO reports
		SELECT gen_random_uuid(),$1,gen_random_uuid(),now(),
			jsonb_build_object('schemaVersion',4,'model','QA-other','parameters','[]'::jsonb),NULL,NULL::uuid`,
		"qa-other"); err != nil {
		t.Fatal(err)
	}

	count := func(args ...any) (active, trashed int64) {
		t.Helper()
		if err := conn.QueryRow(ctx, reportVisibilitySQL, args...).Scan(&active, &trashed); err != nil {
			t.Fatal(err)
		}
		return
	}

	// The incident, exactly: the whole batch is trashed. The old response was `items: []` with
	// nothing else, which is indistinguishable from an empty library.
	if active, trashed := count("qa-batch", "", "", "", "", "", ""); active != 0 || trashed != 80 {
		t.Fatalf("all-trashed batch = active %d / trashed %d, want 0/80", active, trashed)
	}
	// Scope is respected: another batch's active report must not be counted here, or the number
	// would describe the deployment while claiming to describe the filter.
	if active, trashed := count("", "", "", "", "", "", ""); active != 1 || trashed != 80 {
		t.Fatalf("unscoped = active %d / trashed %d, want 1/80", active, trashed)
	}
	// A genuinely empty scope still reports 0/0, and that is the honest answer there.
	if active, trashed := count("no-such-batch", "", "", "", "", "", ""); active != 0 || trashed != 0 {
		t.Fatalf("empty scope = active %d / trashed %d, want 0/0", active, trashed)
	}
}

func TestArchiveHealthAndMutationLedgerPostgres(t *testing.T) {
	dsn := os.Getenv("SIGMARK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SIGMARK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE reports (
		id uuid PRIMARY KEY, batch text NOT NULL, request_id uuid NOT NULL,
		received_at timestamptz NOT NULL, body jsonb NOT NULL, trashed_at timestamptz, asset_id uuid)`); err != nil {
		t.Fatal(err)
	}
	// CREATE TABLE inside a temp schema shadows the persistent one for this session.
	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE report_mutations (
		id bigserial PRIMARY KEY, action varchar(8) NOT NULL, report_ids text[] NOT NULL,
		affected bigint NOT NULL, outcome varchar(20) NOT NULL, actor_kind varchar(16) NOT NULL,
		actor_digest char(64) NOT NULL, at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO reports
		SELECT gen_random_uuid(),'qa',gen_random_uuid(),now(),'{}'::jsonb,
			CASE WHEN n>3 THEN now() ELSE NULL END,NULL::uuid FROM generate_series(1,5) n`); err != nil {
		t.Fatal(err)
	}
	var active, trashed int64
	if err := conn.QueryRow(ctx, archiveHealthSQL).Scan(&active, &trashed); err != nil {
		t.Fatal(err)
	}
	if active != 3 || trashed != 2 {
		t.Fatalf("archive counts = %d/%d, want 3/2", active, trashed)
	}
	if got := archiveStateOf(active, trashed); got != archiveOK {
		t.Fatalf("state = %q, want ok", got)
	}

	// The ledger row an applied mutation writes, read back through the same columns the handler
	// publishes. A row that cannot be read back is not a ledger.
	actor := mutationActor{Kind: "bearer", Digest: digest("qa-token")}
	ids := []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"}
	if err := recordReportMutation(ctx, conn, "trash", ids, 2, "applied", actor); err != nil {
		t.Fatal(err)
	}
	// And the refused one, which is the shape of the incident: selected 2, changed 0.
	if err := recordReportMutation(ctx, conn, "purge", ids[:1], 0, "selection_changed", actor); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, `SELECT action,array_length(report_ids,1),affected,outcome,actor_kind,
		length(actor_digest) FROM report_mutations ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type entry struct {
		action    string
		ids, aff  int64
		outcome   string
		kind      string
		digestLen int64
	}
	var got []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.action, &e.ids, &e.aff, &e.outcome, &e.kind, &e.digestLen); err != nil {
			t.Fatal(err)
		}
		got = append(got, e)
	}
	if len(got) != 2 {
		t.Fatalf("ledger has %d rows, want 2: %+v", len(got), got)
	}
	if got[0] != (entry{"trash", 2, 2, "applied", "bearer", 64}) {
		t.Errorf("applied row = %+v", got[0])
	}
	if got[1] != (entry{"purge", 1, 0, "selection_changed", "bearer", 64}) {
		t.Errorf("refused row = %+v; the attempt must be recorded, it is the whole point", got[1])
	}
	// The digest column must be exactly a sha256 hex string, never the credential itself.
	var stored string
	if err := conn.QueryRow(ctx, `SELECT actor_digest FROM report_mutations LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "qa-token" {
		t.Fatal("ledger stored the credential")
	}
}
