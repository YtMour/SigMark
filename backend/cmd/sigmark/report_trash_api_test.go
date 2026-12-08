package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 清理必须是一等操作：挂在管理组、ID 说得清、带真值的报告不许被静默清掉。
func TestReportTrashRouteGuards(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	id := "00000000-0000-4000-8000-000000000001"

	// 无令牌 401、只读令牌 403。
	for _, probe := range []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"无令牌", nil, 401},
		{"只读令牌", map[string]string{"Authorization": "Bearer test-token"}, 403},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/trash", nil)
		for key, value := range probe.header {
			request.Header.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != probe.want {
			t.Errorf("%s 清理返回 %d，想要 %d", probe.name, recorder.Code, probe.want)
		}
	}

	// 管理令牌 + 拼错的 ID：400，而不是数据库报错。
	request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/not-a-uuid/trash", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-SigMark-Admin", "1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 400 || !strings.Contains(recorder.Body.String(), "invalid_report_id") {
		t.Fatalf("拼错的 ID 返回 %d %s", recorder.Code, recorder.Body.String())
	}

	// 恢复端点同样挂在管理组。
	restore := httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/restore", nil)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, restore)
	if recorder.Code != 401 {
		t.Fatalf("无令牌恢复返回 %d，想要 401", recorder.Code)
	}
}

// 有真值的报告必须显式 force 才能清：它是准确率的分母，清掉不会报错，只会让数字悄悄变小。
// 这里用无数据库的 server 直接验证「参数校验先于数据库」——没有库时也先挡 ID。
func TestReportTrashValidatesBeforeStorage(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/bad/trash", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-SigMark-Admin", "1")
	recorder := httptest.NewRecorder()
	(server{token: "test-token"}).routes().ServeHTTP(recorder, request)
	if recorder.Code != 400 {
		t.Fatalf("没有数据库时也应先报 ID 问题，实际 %d %s", recorder.Code, recorder.Body.String())
	}
}
