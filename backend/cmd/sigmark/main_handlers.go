package main

// 其余 HTTP 处理函数：健康检查与报告读取。
//
// ## 为什么它们不在 main.go 里了
//
// 这些函数与启动逻辑没有关系，与上传路径也没有关系：它们读库、拼响应，改它们的人
// 关心的是「查询形状与分页语义」，而不是「进程怎么起来」。挤在 main.go 里的代价是
// 任何一次读接口改动都要动那个同时装着 main() 的文件——而这正是这个包反复出现
// 「一处改动踩到别处守卫」的原因。
//
// 这里按域只分一个文件（健康 + 报告读取）。没有继续往下切，是因为它们的共同点比差异
// 更重要：都在读同一张 reports 表、都复用 archivePredicate / reportDimensions /
// archiveFacets 这三块拼图，拆开反而要跨文件对照 SQL 片段。

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

func (s server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		fail(w, 503, "not_ready")
		return
	}
	// The release block is what makes a stale image visible. A container can be Up while
	// its binary was compiled before the field set moved; only a value baked into the
	// binary can tell that apart, so the field set this build was compiled with is
	// reported here rather than derived at runtime. This is the existing health probe —
	// no new endpoint — and the numbers are the same ones the 400 `field_set_ahead`
	// reply already returns to a client that sends the app marker.
	//
	// The archive block answers a different question the same probe was silently answering
	// "yes" to: does this deployment still have data? On 2026-11-27 the library went from 61
	// active reports to 0 in one statement and /readyz kept saying `ready`, because readiness
	// only ever asked whether the database answered. The counts make that collapse visible
	// without turning an empty archive into an unhealthy container — a fresh deployment is
	// legitimately empty, and failing readiness there would block the first capture.
	payload := readyzReleasePayload()
	payload["archive"] = s.archiveBlock(ctx)
	send(w, 200, payload)
}

// archiveBlock is the archive's shape for /readyz, with its own timeout so a slow count cannot
// make the health probe hang. A failure is reported as `unknown` rather than omitted: an absent
// key reads as "this build predates the check", which is a different fact.
func (s server) archiveBlock(ctx context.Context) archiveHealth {
	countCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	health, err := s.readArchiveHealth(countCtx)
	if err != nil {
		log.Print("archive health unavailable")
		return archiveHealth{State: archiveUnknown}
	}
	return health
}

type storedReport struct {
	ID             string          `json:"id"`
	Batch          string          `json:"batch"`
	Received       time.Time       `json:"receivedAt"`
	Report         Report          `json:"report"`
	TrashedAt      *time.Time      `json:"trashedAt,omitempty"`
	AssetID        *string         `json:"assetId,omitempty"`
	IdentityReview json.RawMessage `json:"identityReview,omitempty"`
}

type reportIndexRow struct {
	ID        string          `json:"id"`
	Batch     string          `json:"batch"`
	Received  time.Time       `json:"receivedAt"`
	Report    json.RawMessage `json:"report"`
	TrashedAt *time.Time      `json:"trashedAt,omitempty"`
}

func (s server) reportDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var p storedReport
	err := s.db.QueryRow(ctx, `SELECT id,batch,received_at,body,trashed_at,CASE WHEN $2 THEN asset_id END FROM reports WHERE id=$1`,
		id, r.URL.Query().Get("include") == "asset").Scan(&p.ID, &p.Batch, &p.Received, &p.Report, &p.TrashedAt, &p.AssetID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "report_not_found")
		return
	}
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	if r.URL.Query().Get("include") == "asset" && p.TrashedAt == nil {
		evidence, err := s.getIdentityReview(ctx, id)
		if err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		if string(evidence) != "null" {
			p.IdentityReview = evidence
		}
	}
	send(w, 200, p)
}

func reportFilters(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	b := r.URL.Query().Get("batch")
	if b != "" && !batchPattern.MatchString(b) {
		fail(w, 400, "invalid_batch")
		return "", "", false
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !textValid(q, 80) {
		fail(w, 400, "invalid_query")
		return "", "", false
	}
	return b, q, true
}

const archivePredicate = `($1='' OR batch=$1) AND (CASE
 WHEN $2='' THEN true
 WHEN $2='asset:unassigned' THEN asset_id IS NULL
 WHEN left($2,6)='asset:' THEN asset_id::text=substr($2,7)
 ELSE strpos(lower(concat_ws(' ', id::text, batch, body->>'model', body->>'appVersion', body->>'network',
   body->>'androidApi', (SELECT string_agg(p->>'value', ' ') FROM jsonb_array_elements(
     coalesce(body->'parameters','[]'::jsonb)) p
     WHERE p->>'group'='system' AND p->>'key' IN ('brand','device','release','patch','romHint','buildId'))
 )), lower($2))>0 END)`

func (s server) reports(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	cursor := r.URL.Query().Get("before")
	at, id, err := parseCursor(cursor)
	if err != nil {
		fail(w, 400, "invalid_cursor")
		return
	}
	pageSize, ok := pageLimit(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT id,batch,received_at,jsonb_build_object(
	  'model',body->'model','androidApi',body->'androidApi','network',body->'network',
	  'brand',nullif(brand,'~missing'),'android',nullif(android,'~missing'),'device',nullif(device,'~missing'),'assetId',asset_id,
	  'capturedAtEpochMs',body->'capturedAtEpochMs',
	  'buildId',jsonb_path_query_first(body,'$.parameters[*] ? (@.group == "system" && @.key == "buildId" && @.status == "AVAILABLE").value'),
	  'romHint',jsonb_path_query_first(body,'$.parameters[*] ? (@.group == "system" && @.key == "romHint" && @.status == "AVAILABLE").value'),
	  'appVersion',body->'appVersion','schemaVersion',body->'schemaVersion',
	  'collectorVersion',body->'collectorVersion','fieldSetVersion',body->'fieldSetVersion',
	  -- 挑战值来源。列表里也要带：读报告的人第一眼在列表上判断「这条 ATTESTED 值不值钱」，
	  -- 只放在详情里等于让人先点开才知道。旧报告没有这个键，jsonb_build_object 会给 null。
	  'challengeBinding',body->'challengeBinding'),trashed_at
	  FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+`
	  AND (trashed_at IS NOT NULL)=$8
	  AND ($9::timestamptz IS NULL OR (received_at,id)<($9::timestamptz,$10::uuid))
	  ORDER BY received_at DESC,id DESC LIMIT $11`, append(args, trash, at, id, pageSize+1)...)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	out := make([]reportIndexRow, 0, pageSize+1)
	for rows.Next() {
		var item reportIndexRow
		if rows.Scan(&item.ID, &item.Batch, &item.Received, &item.Report, &item.TrashedAt) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		out = append(out, item)
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	next := ""
	if len(out) > pageSize {
		out = out[:pageSize]
		next = makeCursor(out[pageSize-1].Received, out[pageSize-1].ID)
	}
	// `items` answers "what is on this page"; these two answer "what else exists in the same
	// scope". They are not decoration: an empty `items` used to be the only thing a caller
	// got, and on 2026-11-27 that was indistinguishable from a library with 80 hidden rows.
	// Counting over the same facets but *without* the view filter is what makes the pair
	// meaningful — `active` and `trashed` always describe the same universe the page came from.
	//
	// A failed count is a 503 rather than a list with the numbers quietly missing: silently
	// omitting `trashed` would reproduce the original defect one layer up.
	visibility, err := s.readReportVisibility(ctx, args)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	// "第 X–Y / 共 N" needs a position, and a keyset cursor does not carry one. Counting the
	// rows the cursor already skipped is the only honest way to produce it: the alternative —
	// a page number multiplied by the page size — silently lies whenever a report arrives or
	// is trashed between two page loads, which is exactly what happens on a live collector.
	//
	// The comparison is `>=`, not `>`: the cursor *is* the last row of the previous page, so
	// the number of rows before this page is "everything at or before it". Measured on
	// 2026-11-28: with `>` the second page of a 49-row library reported 第 20–39 instead of
	// 第 21–40 — off by one, because the cursor row itself was never counted.
	offset := 0
	if at != nil {
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports `+reportDimensions+` WHERE `+
			archivePredicate+archiveFacets+`
		  AND (trashed_at IS NOT NULL)=$8
		  AND (received_at,id)>=($9::timestamptz,$10::uuid)`, append(args, trash, at, id)...).
			Scan(&offset); err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
	}
	total := visibility.Active
	if trash {
		total = visibility.Trashed
	}
	start, end := 0, 0
	if len(out) > 0 {
		start, end = offset+1, offset+len(out)
	}
	send(w, 200, map[string]any{"items": out, "nextCursor": next,
		"active": visibility.Active, "trashed": visibility.Trashed,
		"pageSize": pageSize, "offset": offset, "total": total,
		"rangeStart": start, "rangeEnd": end})
}

func (s server) summary(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var result json.RawMessage
	err := s.db.QueryRow(ctx, `WITH filtered AS (
	  SELECT body FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+` AND (trashed_at IS NOT NULL)=$8
	), metrics AS (
	  SELECT field
	  FROM filtered CROSS JOIN LATERAL jsonb_array_elements(body->'metrics') field
	  WHERE body->>'schemaVersion' = '1'
	  UNION ALL
	  SELECT jsonb_build_object('key',(p->>'group')||'.'||(p->>'key'),'status',p->>'status')
	  FROM filtered CROSS JOIN LATERAL jsonb_array_elements(body->'parameters') p
	  WHERE body->>'schemaVersion' IN ('2', '3', '4')
	),
	status AS (SELECT field->>'status' AS key, count(*) AS n FROM metrics GROUP BY 1),
	network AS (SELECT body->>'network' AS key,count(*) AS n FROM filtered GROUP BY 1),
	by_field AS (SELECT field->>'key' AS key,count(*) AS observed,count(*) FILTER (WHERE field->>'status'='RESTRICTED') AS restricted FROM metrics GROUP BY 1)
	SELECT jsonb_build_object('total',(SELECT count(*) FROM filtered),
	'status',coalesce((SELECT jsonb_object_agg(key,n) FROM status),'{}'),
	'network',coalesce((SELECT jsonb_object_agg(key,n) FROM network),'{}'),
	'fields',coalesce((SELECT jsonb_agg(to_jsonb(by_field) ORDER BY restricted DESC,key) FROM by_field),'[]'))`, append(args, trash)...).Scan(&result)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, result)
}

func (s server) reportCount(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var total int64
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+
		` AND (trashed_at IS NOT NULL)=$8`, append(args, trash)...).Scan(&total); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]int64{"total": total})
}
