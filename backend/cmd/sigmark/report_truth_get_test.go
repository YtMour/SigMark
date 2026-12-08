package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// GET 真值：挂在管理组（写库的同组），拼错 ID 400，没标过返回 labelled=false 而不是 404。
//
// 为什么不用 404：没标过是正常状态，页面要据此显示「未标注」并给按钮；
// 用 404 会让前端把「还没标」和「报告不存在」混成一件。
func TestReportTruthGetGuards(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	id := "00000000-0000-4000-8000-000000000001"

	request := httptest.NewRequest(http.MethodGet, "/api/admin/reports/"+id+"/truth", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 401 {
		t.Fatalf("无令牌读真值返回 %d，想要 401", recorder.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/admin/reports/not-a-uuid/truth", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-SigMark-Admin", "1")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 400 || !strings.Contains(recorder.Body.String(), "invalid_report_id") {
		t.Fatalf("拼错 ID 返回 %d %s", recorder.Code, recorder.Body.String())
	}
}
