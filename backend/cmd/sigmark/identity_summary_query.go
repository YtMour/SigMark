package main

// 身份视图的读库与出口：一条 SQL、一个行扫描器、一个 handler。
//
// 拆分（file 拆分说明）：这里需要数据库，离线复现不了；上面两个文件是纯函数，
// 可以用合成行直接跑。分界线就是「能不能离线证明」——这也是本视图拆分后
// 仍能用 A/B 逐字节比对的原因（纯函数那半边覆盖了全部取值与顺序）。

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// One row per active report; duplicate keys are collapsed before aggregation.
const identitySummarySQL = `SELECT r.id, r.asset_id,
	COALESCE((r.body->>'capturedAtEpochMs')::bigint, 0),
	COALESCE((
		SELECT jsonb_object_agg(k, v) FROM (
			SELECT DISTINCT ON (p->>'group', p->>'key')
				(p->>'group')||'.'||(p->>'key') AS k, p->>'value' AS v
			FROM jsonb_array_elements(COALESCE(r.body->'parameters','[]'::jsonb)) p
			WHERE p->>'status'='AVAILABLE' AND p->>'value' IS NOT NULL AND p->>'value' <> ''
				AND lower(p->>'value') <> 'unknown'
			ORDER BY p->>'group', p->>'key'
		) x
	), '{}'::jsonb)
FROM reports r
WHERE r.trashed_at IS NULL`

type identityQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// collectIdentityRows keeps the handler thin and lets integration tests point the
// same scanner at a temporary table.
func collectIdentityRows(ctx context.Context, q identityQuerier) ([]identityRow, error) {
	rows, err := q.Query(ctx, identitySummarySQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	collected := make([]identityRow, 0, 64)
	for rows.Next() {
		var id string
		var asset *string
		var capturedAt int64
		var raw []byte
		if err := rows.Scan(&id, &asset, &capturedAt, &raw); err != nil {
			return nil, err
		}
		values := map[string]string{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &values); err != nil {
				return nil, err
			}
		}
		collected = append(collected, identityRow{ReportID: id, AssetID: asset, CapturedAt: capturedAt,
			Values: identityValuesFrom(values), Pairs: identityConflicts(values)})
	}
	if rows.Err() != nil {
		return nil, rows.Err()
	}
	return collected, nil
}

func (s server) identitySummary(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	collected, err := collectIdentityRows(ctx, s.db)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, buildIdentitySummary(collected, time.Now().UnixMilli()))
}
