package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 挂载位置的测试。这一组防的是「闭包看起来接好了，真机却永远是 self-issued」那类错：
// 代码通、编译过、单元测试全绿，唯独 App 拿不到挑战值，因为端点挂在管理端下，
// 而采集 App 手里只有报告接口的匿名额度。
//
// 三个断言：
//  1. 匿名可领（不是 401）。领不到就只能退回本地随机数，绑定强度永远上不去。
//  2. 没有数据库时回 503 而不是 200。假装发了一个「服务端下发」的挑战值最糟——
//     那个值根本不在表里，之后每次上传都会被判成 self-issued，问题被藏起来。
//  3. 管理端那条路径不存在。留着它就是留一条「有人以为挂对了」的退路。
func TestAttestationChallengeRouteIsAnonymous(t *testing.T) {
	router := (server{token: "admin-secret"}).routes()

	// 不带任何 Authorization，模拟采集 App 的真实处境。
	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/attestation/challenge", nil))
	if res.Code == http.StatusUnauthorized || res.Code == http.StatusForbidden {
		t.Fatalf("匿名领取被拒（%d）：采集 App 没有管理令牌，这样闭包永远不会生效", res.Code)
	}
	// 测试进程没有库，所以这里应当是可重试的 503，而不是成功。
	// 关键在于：失败原因是「服务端没库」，不是「你没权限」。
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d，期望 503（无库时明确失败），body = %s", res.Code, res.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%v", err)
	}
	if body["error"] != "storage_unavailable" {
		t.Fatalf("错误码 = %v，期望 storage_unavailable", body["error"])
	}
}

func TestAttestationChallengeNotMountedUnderAdmin(t *testing.T) {
	router := (server{token: "admin-secret"}).routes()

	// 用合法管理令牌请求管理端那条路径：如果它存在，会走到 handler 并因无库回 503；
	// 不存在就是 404。这个区分比「有没有权限」可靠——权限挡住的 401 两种情况都会出现。
	req := httptest.NewRequest(http.MethodGet, "/api/admin/attestation/challenge", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	if res.Code != http.StatusNotFound {
		t.Fatalf("管理端仍挂着挑战值入口（%d）：采集 App 没有管理令牌，"+
			"留着它就会有人把客户端指回去，表现为真机日志永远 self-issued", res.Code)
	}
}
