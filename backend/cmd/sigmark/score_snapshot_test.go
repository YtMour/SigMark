package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 横切快照端点：一次问 N 份报告的判定。
//
// 它存在的理由写在 score_snapshot.go 顶部（admin 路由的 6 req/s 限流让逐条采集变成
// 13.8 秒）。这组测试守三件事：
//
//  1. **形状与逐条路径一致**：快照里的 band/value/deductions 必须与 device-profile
//     走同一条入口算出来，否则「快照说 A、页面说 B」只是时间问题；
//  2. **挂载位置对**：它读全库，必须是 admin（写）组 + X-SigMark-Admin；
//     少了后者就是个能被跨站表单触发的读全库面；
//  3. **空结果是明确的空**：`reports: []`，不是缺字段。

func TestScoreSnapshotMatchesThePerReportPath(t *testing.T) {
	values := honestPixel6Evidence()
	values["environment.overlayEvidence"] = "rro:oriole / vendor_dir:unknown / product_dir:unknown"
	parameters := scoreFixture(values, nil)
	doc := Report{Parameters: parameters, FieldSetVersion: 34}

	rows := scoreSnapshotOf([]scoreSnapshotInput{{ID: "11111111-1111-4111-8111-111111111111", Report: doc}})
	if len(rows) != 1 {
		t.Fatalf("行数 = %d，想要 1", len(rows))
	}
	// 走**页面那个入口**，不再手抄同一行 buildDeviceScoreForFieldSet。
	// 2026-12-08 守卫审计：旧的写法证明的是「同一行代码跑两次结果相同」，
	// 而不是「快照与 device-profile 同口径」——把接口那一侧改坏，这条测试照样绿。
	_, direct := deviceProfileOf(doc)
	row := rows[0]
	if row.Band != direct.Band {
		t.Fatalf("band = %q，逐条路径给的是 %q", row.Band, direct.Band)
	}
	if (row.Value == nil) != (direct.Value == nil) ||
		(row.Value != nil && *row.Value != *direct.Value) {
		t.Fatalf("value 与逐条路径不一致：%v vs %v", row.Value, direct.Value)
	}
	if row.Coverage != direct.Coverage {
		t.Fatalf("coverage = %v，逐条路径给的是 %v", row.Coverage, direct.Coverage)
	}
	// 这一份报告的 overlay 证据只有一条可读路径 → 快照里必须带着那条缺口，
	// 否则运维用快照核对时会看不到「这条通道没核成」。
	if !containsPrefix(row.Gaps, "declaration:"+overlayPathsUncorroborated) {
		t.Fatalf("快照丢了 overlay 缺口：%v", row.Gaps)
	}
	for _, deduction := range row.Deductions {
		if !strings.Contains(deduction, ":") {
			t.Fatalf("扣分项没有 `CODE:points` 形状：%q", deduction)
		}
	}
}

// 两次快照必须可比：扣分与缺口都排过序，不能因为 map 遍历顺序而不同。
func TestScoreSnapshotIsDeterministic(t *testing.T) {
	values, statuses := mi8Evidence()
	doc := Report{Parameters: scoreFixture(values, statuses), FieldSetVersion: 29}
	first := scoreSnapshotOf([]scoreSnapshotInput{{ID: "a", Report: doc}})
	for i := 0; i < 8; i++ {
		again := scoreSnapshotOf([]scoreSnapshotInput{{ID: "a", Report: doc}})
		if strings.Join(first[0].Gaps, "|") != strings.Join(again[0].Gaps, "|") ||
			strings.Join(first[0].Deductions, "|") != strings.Join(again[0].Deductions, "|") {
			t.Fatalf("第 %d 次快照与第一次不同：%v vs %v", i, again[0], first[0])
		}
	}
}

func containsPrefix(list []string, want string) bool {
	for _, item := range list {
		if strings.HasPrefix(item, want) {
			return true
		}
	}
	return false
}

// 挂载与鉴权：三种不带正确凭据的请求都被拒，带齐的走到 handler（无库 → 503）。
func TestScoreSnapshotRequiresAdminIntent(t *testing.T) {
	router := (server{token: "admin-secret", readerToken: "reader-token-at-least-24-chars"}).routes()

	post := func(configure func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/reports/score-snapshot",
			strings.NewReader(`{"all":true}`))
		req.Header.Set("Content-Type", "application/json")
		configure(req)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	if res := post(func(*http.Request) {}); res.Code != http.StatusUnauthorized {
		t.Fatalf("匿名 POST = %d，想要 401（这是读全库的面）", res.Code)
	}
	if res := post(func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer reader-token-at-least-24-chars")
	}); res.Code != http.StatusForbidden {
		t.Fatalf("只读令牌 = %d，想要 403", res.Code)
	}
	if res := post(func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer admin-secret")
	}); res.Code != http.StatusForbidden {
		t.Fatalf("带管理令牌但没有 X-SigMark-Admin = %d，想要 403 —— "+
			"少了这一步，跨站表单就能触发一次读全库", res.Code)
	}
	res := post(func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer admin-secret")
		r.Header.Set("X-SigMark-Admin", "1")
	})
	// 测试进程没有库：走到 handler 就会是 503，而不是 401/403/404。
	// 这正好证明「挂载位置对了、鉴权过了」。
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("带齐凭据 = %d，期望 503（无库时明确失败），body = %s", res.Code, res.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%v", err)
	}
	if body["error"] != "storage_unavailable" {
		t.Fatalf("错误码 = %v，期望 storage_unavailable", body["error"])
	}
}

// 参数校验：非法 JSON 与非法 id 都要 400，不能落到「悄悄返回空快照」。
func TestScoreSnapshotRejectsBadInput(t *testing.T) {
	router := (server{token: "admin-secret"}).routes()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/reports/score-snapshot",
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer admin-secret")
		req.Header.Set("X-SigMark-Admin", "1")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if res := post(`{"all":`); res.Code != http.StatusBadRequest {
		t.Fatalf("坏 JSON = %d，想要 400", res.Code)
	}
	// `{}` 必须被拒：一个"什么都没要"的请求拿到全库判定，是事后没人会去查的默认值。
	if res := post(`{}`); res.Code != http.StatusBadRequest {
		t.Fatalf("空请求 = %d，想要 400（既没 ids 也没 all 不许等价于全库）", res.Code)
	}
	res := post(`{"ids":["not-a-uuid"]}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("非法 id = %d，想要 400", res.Code)
	}
	if !strings.Contains(res.Body.String(), "invalid_report_id") {
		t.Fatalf("错误码不是 invalid_report_id：%s", res.Body.String())
	}
}
