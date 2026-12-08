package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 标注端点的三件必须：挂在管理组、参数校验说得清、写不进库时回 503 而不是静默。
//
// 没有这个端点，`byCode`（逐条判据的误报账）就永远等不到数据——标注只能手写 SQL。
func TestReportTruthRouteIsAdminOnly(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	id := "00000000-0000-4000-8000-000000000001"
	body := `{"groundTruth":"honest","note":"自购原版机"}`

	// 只读令牌 + 无令牌都不许写。
	for _, probe := range []struct {
		name   string
		header map[string]string
	}{
		{"无令牌", nil},
		{"只读令牌", map[string]string{"Authorization": "Bearer test-token"}},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/truth", strings.NewReader(body))
		for key, value := range probe.header {
			request.Header.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		// 无令牌 401、只读令牌 403：两者都表示「不许写」，但不是同一件事。
		want := 401
		if probe.header != nil {
			want = 403
		}
		if recorder.Code != want {
			t.Errorf("%s 写标注返回 %d，想要 %d", probe.name, recorder.Code, want)
		}
	}

	// 管理令牌能进到参数校验：非法 groundTruth 必须 400，而不是 401/500。
	request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/truth",
		strings.NewReader(`{"groundTruth":"maybe","note":"x"}`))
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-SigMark-Admin", "1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 400 {
		t.Fatalf("非法真值返回 %d，想要 400", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "invalid_ground_truth") {
		t.Fatalf("错误码没说清是哪个字段：%s", recorder.Body.String())
	}
}

// 空白 note 等于没标：必须挡住。半年后没人知道当初凭什么这么判。
func TestReportTruthRequiresANote(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost,
		"/api/admin/reports/00000000-0000-4000-8000-000000000001/truth",
		strings.NewReader(`{"groundTruth":"honest","note":"  "}`))
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-SigMark-Admin", "1")
	recorder := httptest.NewRecorder()
	(server{token: "test-token"}).routes().ServeHTTP(recorder, request)
	if recorder.Code != 400 || !strings.Contains(recorder.Body.String(), "truth_note_required") {
		t.Fatalf("空白标注没有被挡住：%d %s", recorder.Code, recorder.Body.String())
	}
}

// 形状校验：拼错的 ID 得到 400，而不是数据库抛 22P02。
func TestUUIDShapedRejectsGarbage(t *testing.T) {
	good := "00000000-0000-4000-8000-000000000001"
	if !uuidShaped(good) {
		t.Fatal("合法 UUID 被拒")
	}
	for _, bad := range []string{"", "abc", good + "0", "00000000_0000-4000-8000-000000000001",
		"zzzzzzzz-0000-4000-8000-000000000001"} {
		if uuidShaped(bad) {
			t.Errorf("%q 被当成合法 UUID", bad)
		}
	}
}
