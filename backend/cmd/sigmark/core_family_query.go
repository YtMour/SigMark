package main

// 核集家族的读库与出口：一条 SQL、一个 handler、一个展示用的核集写法。
//
// 拆分（file 拆分说明）：这里需要数据库和 HTTP，离线复现不了；判定与聚合全在
// core_family.go / core_family_verdict.go 的纯函数里。把两者放进同一个文件时，
// 读判定的人会被 SQL 计划说明挡住——所以按「能不能离线跑」这一刀切开。

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

// coreFamilySQL 一条查询拿到每份报告的核集与五个声明通道。
//
// 先把参数对象单独物化、再对它展开一次，是因为 jsonb_array_elements 在 FROM 里是按行返回的
// SRF：每输出一个元素都会重新求值一次实参表达式。直接写 coalesce(r.body->'parameters', ...)
// 时，那句表达式每份报告要被求值约 217 次，而 body 早已压进 TOAST——于是同一份 body 被反复
// detoast（实测 53 份 × 217 个参数 = 11 510 次，约 5.8 万次 buffer hits，918 ms）。
// 挪进 CTE 之后 body->'parameters' 每份报告只算一次，展开落在内存里的那份数组上（28.9 ms）。
//
// MATERIALIZED 是这件事的关键而不是修饰：PostgreSQL 12 起非递归 CTE 默认被内联，
// 一内联，函数实参又会变回 r.body->'parameters'，计划立刻退回旧形状。
//
// 后面仍用 jsonb_object_agg 在库里把参数折成 key→value，再取五个键：
// 这样 Go 侧不必读整份 body，也不必在 SQL 里写五个重复的子查询。
// jsonb_object_agg 遇到重复键保留最后一个，与判定链「后写覆盖」的读法一致。
const coreFamilySQL = `WITH src AS MATERIALIZED (
    SELECT r.asset_id, r.id, r.received_at, r.body->>'model' AS model,
           coalesce(r.body->'parameters','[]'::jsonb) AS params
      FROM reports r
     WHERE r.trashed_at IS NULL AND r.asset_id IS NOT NULL
), folded AS (
    SELECT src.asset_id, src.id, src.received_at, src.model,
           jsonb_object_agg(p->>'group'||'.'||(p->>'key'), p->>'value')
             FILTER (WHERE p->>'group' IN ('system','cpu')) AS params
      FROM src, LATERAL jsonb_array_elements(src.params) p
     GROUP BY src.asset_id, src.id, src.received_at, src.model
  )
  SELECT asset_id, id, coalesce(model,''),
         coalesce(params->>'cpu.cpuParts',''),
         coalesce(params->>'system.socModel',''),
         coalesce(params->>'system.boardPlatform',''),
         coalesce(params->>'cpu.hardware',''),
         coalesce(params->>'system.board','')
    FROM folded
   ORDER BY received_at DESC, id DESC LIMIT 2000`

// coreFamilies 是这一层的 HTTP 入口。
func (s server) coreFamilies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, err := s.db.Query(ctx, coreFamilySQL)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	observations := make([]coreFamilyObservation, 0, 64)
	for rows.Next() {
		var assetID, reportID, model, parts, socModel, boardPlatform, hardware, board string
		if rows.Scan(&assetID, &reportID, &model, &parts, &socModel, &boardPlatform, &hardware, &board) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		// 声明侧用判定链同一个解析器，顺序也一致（socModel → boardPlatform → hardware → board）。
		declared := map[string]string{
			"system.socModel":      socModel,
			"system.boardPlatform": boardPlatform,
			"cpu.hardware":         hardware,
			"system.board":         board,
		}
		id, _, _ := declaredSoc(func(key string) string { return declared[key] })
		observations = append(observations, coreFamilyObservation{
			AssetID:     assetID,
			ReportID:    reportID,
			Model:       model,
			Fingerprint: driftFingerprint(parts),
			CoreSet:     strings.Join(sortedDriftTokens(parts), "+"),
			DeclaredSoc: id,
		})
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, buildCoreFamilies(observations))
}

// sortedDriftTokens 给家族展示一个可读的核集写法（与指纹同源，排序稳定）。
func sortedDriftTokens(value string) []string {
	parts := make([]string, 0, 8)
	for part := range driftCoreTokens(value) {
		parts = append(parts, part)
	}
	sort.Strings(parts)
	return parts
}
