package main

// rom-review 的处理器与数据访问。
//
// 这一个文件只做「进出」：把 HTTP 请求变成 target + 请求的基线段，把库里的真机报告
// 变成 reviewFacts，再把组装好的 romReview 送出去。判定链一条都不在这里——
// 这样改判据时不必翻 HTTP 代码，改传输时也不会碰到判据。
//
// 两个入口共用同一段查询（loadReviewLibrary）、同一个纯函数（buildROMReview），
// 唯一差别是「目标从哪来」与「有没有资产上下文」：
//   · GET  /api/admin/reports/{id}/rom-review —— 已入库报告，能答「上一版改了什么」；
//   · POST /api/admin/rom-review              —— 未入库的报告文件，能立刻答、没有时间线。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// romReviewMaxBody 是 POST 的请求体上限。字段集 29 的报告约 60–120 KB，
// 512 KB 留足余量，同时挡住误传的 APK 或镜像。
const romReviewMaxBody = 512 << 10

// reviewDB 让处理器与测试跑同一段查询。
type reviewDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// reviewLibrarySQL 取真机基线。字段提取交给 Go：与判定链共用同一个提取器，
// 避免 SQL 里长出第二套读法。
const reviewLibrarySQL = `SELECT r.id, coalesce(r.asset_id::text,''), r.received_at, r.body
    FROM reports r
    JOIN device_cluster_reports cr ON cr.report_id = r.id AND cr.origin = 'real'
   WHERE r.trashed_at IS NULL
   ORDER BY r.received_at DESC
   LIMIT 400`

func loadReviewLibrary(ctx context.Context, db reviewDB) ([]reviewFacts, error) {
	rows, err := db.Query(ctx, reviewLibrarySQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]reviewFacts, 0, 32)
	seen := make(map[string]bool, 32)
	for rows.Next() {
		var id, assetID string
		var receivedAt time.Time
		var body Report
		if err := rows.Scan(&id, &assetID, &receivedAt, &body); err != nil {
			return nil, err
		}
		// 一份报告可能同时落在多个簇里（同一块主板、不同画像），按 id 去重：
		// 重复计数会让「3 份真机都这么说」变成「5 份」，权重被悄悄放大。
		if seen[id] {
			continue
		}
		seen[id] = true
		facts := reviewFactsOf(body)
		facts.ReportID, facts.AssetID = id, assetID
		out = append(out, facts)
	}
	return out, rows.Err()
}

// previousSubmission 找同一资产上更早的一份报告，用于「这一版改了什么」。
// 优先取采集时间早于目标的最近一份；没有更早的就退回时间最新的另一份。
func previousSubmission(ctx context.Context, db reviewDB, assetID, reportID string, capturedAt int64) (*reviewFacts, error) {
	if assetID == "" {
		return nil, nil
	}
	var id string
	var body Report
	err := db.QueryRow(ctx,
		`SELECT id, body FROM reports
		  WHERE asset_id=$1::uuid AND id<>$2::uuid AND trashed_at IS NULL
		  ORDER BY (coalesce((body->>'capturedAtEpochMs')::bigint,0) < $3) DESC,
		           coalesce((body->>'capturedAtEpochMs')::bigint,0) DESC
		  LIMIT 1`, assetID, reportID, capturedAt).Scan(&id, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	facts := reviewFactsOf(body)
	facts.ReportID, facts.AssetID = id, assetID
	return &facts, nil
}

// reviewDriftSignal 把「资产漂移读到了没有」翻译成 signals。
//
// ## 它修的是什么
//
// 旧代码是 `if drift, err := loadAssetDrift(...); err == nil { 写三个字段 }`。
// 失败时**什么都不写**，而那三个字段都是 omitempty —— 于是响应里既没有 driftVerdict
// 也没有任何痕迹，与「这台机器一直一致」的形状逐字节相同。这两句话对复核方的作用相反：
// 一句是结论，一句是「我们不知道」。
//
// ## 为什么不是只加一个 bool
//
// 布尔表达不了第三态：「这份报告没关联资产」既不是「读到了」也不是「读失败」。
// 所以状态用枚举（DriftStatus），布尔（DriftUnavailable）是它的派生视图，
// 两处由这一个函数同时写出，不会各自漂移。
func reviewDriftSignal(drift assetDriftReport, err error) romReviewSignals {
	if err != nil {
		return romReviewSignals{
			DriftStatus:      reviewContextUnavailable,
			DriftUnavailable: true,
			// 把「未知」也写进 driftText：只读这一条文字的界面（以及复制走的那段）
			// 同样看得见，不必先理解 DriftStatus 的取值。
			DriftText: reviewDriftUnavailableCaveat,
			DriftNote: reviewDriftUnavailableCaveat,
		}
	}
	return romReviewSignals{
		DriftStatus:  reviewContextReported,
		DriftVerdict: drift.Verdict,
		DriftText:    drift.VerdictText,
		DeclaredSocs: drift.DeclaredSocs,
	}
}

// reviewPreviousSignal 把「上一版」的读取结果翻译成 (字段, 状态)。
//
// previous == nil && err == nil 是**真的没有**（该资产的第一份），
// err != nil 是**不知道**。旧写法把两者都落成「字段缺席」，于是 nextSteps 里那句
// 「这份没有 previousSubmission（该资产的第一份…）」在查询失败时也会出现——
// 那是一次把故障说成事实的断言。
func reviewPreviousSignal(previous *reviewFacts, target reviewFacts, err error) (*romReviewPrevious, string) {
	switch {
	case err != nil:
		return nil, reviewContextUnavailable
	case previous == nil:
		return nil, reviewContextAbsent
	default:
		return reviewPreviousOf(*previous, target), reviewContextReported
	}
}

// applyReviewAssetContext 读资产上下文并落进 review。
//
// 单独成函数是为了让两个失败分支与它们的 caveat 在同一处可见：
// 分散在 handler 里时，最容易发生的就是「补了状态字段、忘了补那句话」。
func applyReviewAssetContext(ctx context.Context, db reviewDB, review *romReview, target reviewFacts) {
	if target.AssetID == "" {
		return
	}
	drift, driftErr := loadAssetDrift(ctx, db, target.AssetID)
	review.Signals = reviewDriftSignal(drift, driftErr)
	previous, previousErr := previousSubmission(ctx, db, target.AssetID, target.ReportID, target.CapturedAt)
	review.Previous, review.PreviousStatus = reviewPreviousSignal(previous, target, previousErr)
	review.PreviousUnavailable = review.PreviousStatus == reviewContextUnavailable
}

func ptrText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// reviewPreviousOf 把两份报告的比对清单变成「改了什么」。
func reviewPreviousOf(previous reviewFacts, target reviewFacts) *romReviewPrevious {
	out := &romReviewPrevious{
		ReportID:   previous.ReportID,
		CapturedAt: romCapturedAt(previous.CapturedAt),
		Changed:    make([]romReviewChange, 0, 4),
		Note:       "同一份资产上更早的一份提交。它答「这一版改了什么」，不答「这台机器诚不诚实」——后者看 baseline 部分。",
	}
	for _, channel := range romReviewChannels {
		from := ptrText(previous.Values[channel.Key])
		to := ptrText(target.Values[channel.Key])
		switch {
		case from == "" && to == "":
			continue
		case from == "":
			out.OnlyTarget = append(out.OnlyTarget, channel.Key)
		case to == "":
			out.OnlyPrevious = append(out.OnlyPrevious, channel.Key)
		case from == to:
			out.SameCount++
		default:
			out.Changed = append(out.Changed, romReviewChange{Channel: channel.Key, From: from, To: to})
		}
	}
	return out
}

// reportROMReview 是 GET /api/admin/reports/{id}/rom-review?baseline=auto|soc|model|all
func (s server) reportROMReview(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	requested, ok := reviewBaselineSegment(r.URL.Query().Get("baseline"))
	if !ok {
		fail(w, 400, "invalid_baseline")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var assetID *string
	var body Report
	err := s.db.QueryRow(ctx, `SELECT asset_id::text, body FROM reports WHERE id=$1 AND trashed_at IS NULL`, id).
		Scan(&assetID, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "report_not_found")
		return
	}
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	library, err := loadReviewLibrary(ctx, s.db)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	target := reviewFactsOf(body)
	target.ReportID = id
	if assetID != nil {
		target.AssetID = *assetID
	}
	send(w, 200, libraryReview(ctx, s.db, target, library, requested))
}

// libraryReview 组装「已入库报告」的完整 review —— 判定 + 资产上下文 + 派生文本。
//
// 抽成函数只为一件事：让「两次资产查询都失败」的路径能被一个真 reviewDB 直接驱动。
// 留在 handler 里的话，这条路径只有连上 Postgres 才走得到，而它正是要修的那条。
func libraryReview(ctx context.Context, db reviewDB, target reviewFacts, library []reviewFacts, requested string) romReview {
	review := buildROMReview(target, library, requested)
	review.Target.Source = "library"
	review.Target.ReportID = target.ReportID
	review.Target.AssetID = target.AssetID

	// 资产上下文与漂移接口保持同一份话：同一个问题不该有两个答案。
	// 读失败时不再「少写几个字段」了事——状态与 caveat 一起落（见 reviewDriftSignal）。
	applyReviewAssetContext(ctx, db, &review, target)
	review.Caveats = append(review.Caveats, reviewContextCaveats(review)...)
	review.NextSteps = reviewNextSteps(review)
	review.Summary = reviewSummary(review)
	return review
}

// postROMReview 是 POST /api/admin/rom-review?baseline=...
//
// 支持「还没入库的提交」直接比对：ROM 团队拿到报告文件就能问，不必先上传。
// 请求体既可以是裸报告 JSON，也可以是 {"report": {...}}（与 romcheck 输入一致）。
func (s server) postROMReview(w http.ResponseWriter, r *http.Request) {
	requested, ok := reviewBaselineSegment(r.URL.Query().Get("baseline"))
	if !ok {
		fail(w, 400, "invalid_baseline")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, romReviewMaxBody))
	if err != nil {
		fail(w, 413, "body_too_large")
		return
	}
	report, shape, err := decodeROMCheckInput(raw)
	if err != nil || len(report.Parameters) == 0 {
		fail(w, 400, "invalid_report")
		return
	}
	if strings.TrimSpace(report.Model) == "" {
		if value, ok := availableParameter(report.Parameters, "system.model"); ok {
			report.Model = strings.TrimSpace(value)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	library, err := loadReviewLibrary(ctx, s.db)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	target := reviewFactsOf(report)
	review := buildROMReview(target, library, requested)
	review.Target.Source = "posted"
	review.Caveats = append(review.Caveats,
		"这份报告是本次请求提交的（未入库），所以没有 previousSubmission、也没有资产时间线；要看迭代差异请先入库再按报告 id 复核。")
	review.NextSteps = reviewNextSteps(review)
	review.Summary = reviewSummary(review)
	send(w, 200, map[string]any{
		"schema":     romReviewSchema,
		"inputShape": shape,
		"review":     review,
	})
}

func reviewBaselineSegment(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto", true
	case "soc":
		return "soc", true
	case "model":
		return "model", true
	case "all":
		return "all", true
	default:
		return "", false
	}
}
