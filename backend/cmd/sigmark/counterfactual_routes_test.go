package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 三个探针端点共用一份取数与错误处理：ID 校验、无库、报告不存在。
// 各写一遍就会有一份漏掉 uuidShaped —— 那时拼错的 ID 会变成数据库的 22P02，而不是说得清的 400。
func TestCounterfactualProbeRoutesShareGuards(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	for _, path := range []string{
		"/api/admin/reports/not-a-uuid/counterfactual/rank",
		"/api/admin/reports/not-a-uuid/blindspot",
	} {
		request := httptest.NewRequest(http.MethodPost, path, nil)
		request.Header.Set("Authorization", "Bearer test-token")
		request.Header.Set("X-SigMark-Admin", "1")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != 400 {
			t.Errorf("%s 返回 %d，想要 400", path, recorder.Code)
		}

		// 无令牌：两个端点都必须在管理组里。
		request = httptest.NewRequest(http.MethodPost, path, nil)
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != 401 {
			t.Errorf("%s 无令牌返回 %d，想要 401", path, recorder.Code)
		}
	}
}
