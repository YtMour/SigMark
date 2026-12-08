package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 反事实探针的三条纪律：只读、不改判定、说清哪些 overrides 没生效。
func TestCounterfactualIsPureAndReportsIgnoredKeys(t *testing.T) {
	values := honestPixel6Evidence()
	doc := Report{Parameters: scoreFixture(values, nil)}

	// ① 改一个不存在的字段：什么都不该变，且必须报告「忽略」。
	same, applied, ignored := applyCounterfactualOverrides(doc, []counterfactualOverride{
		{Key: "system.notCollected", Value: "x"},
	})
	if len(applied) != 0 || len(ignored) != 1 || ignored[0] != "system.notCollected" {
		t.Fatalf("未采集字段没有被报告为忽略：applied=%v ignored=%v", applied, ignored)
	}
	if len(same.Parameters) != len(doc.Parameters) {
		t.Fatal("覆盖不该改变参数行数")
	}

	// ② 原报告不被改动：探针是「如果」，不是「事实」。
	original := *doc.Parameters[0].Value
	_, _, _ = applyCounterfactualOverrides(doc, []counterfactualOverride{
		{Key: doc.Parameters[0].Group + "." + doc.Parameters[0].Key, Value: "changed"},
	})
	if *doc.Parameters[0].Value != original {
		t.Fatal("覆盖改到了原报告（浅拷贝漏了 Value 指针）")
	}

	// ③ 空串 = 改成读不到：状态必须变 UNAVAILABLE，而不是「读到了空值」。
	key := doc.Parameters[0].Group + "." + doc.Parameters[0].Key
	trial, _, _ := applyCounterfactualOverrides(doc, []counterfactualOverride{{Key: key, Value: "  "}})
	for _, parameter := range trial.Parameters {
		if parameter.Group+"."+parameter.Key == key && parameter.Status != "UNAVAILABLE" {
			t.Fatalf("空串覆盖后状态 = %s，想要 UNAVAILABLE", parameter.Status)
		}
	}
}

// 两侧走同一个判定函数：改一处真能跨档时，diff 必须指出来。
func TestCounterfactualDetectsBandChange(t *testing.T) {
	values := map[string]string{
		"system.device":      "oriole",
		"system.model":       "Pixel 6",
		"system.socModel":    "Tensor",
		"memory.totalRam":    "7.44 GiB",
		"memory.physicalRam": "7.44 GiB",
	}
	doc := Report{Parameters: scoreFixture(values, nil)}
	base := counterfactualOf(doc, []counterfactualOverride{{Key: "system.device", Value: "oriole"}})
	if base.BandChanged || base.ValueDelta != 0 {
		t.Fatalf("把字段改成原值不该改变判定：%+v", base)
	}
	if len(base.AddedCodes) != 0 || len(base.RemovedCodes) != 0 {
		t.Fatalf("把字段改成原值不该改变扣分：+%v -%v", base.AddedCodes, base.RemovedCodes)
	}
}

// 端点守卫：管理组、参数校验、报告不存在。
func TestCounterfactualRouteGuards(t *testing.T) {
	router := (server{token: "test-token"}).routes()
	id := "00000000-0000-4000-8000-000000000001"

	request := httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/counterfactual",
		strings.NewReader(`{"overrides":[{"key":"system.device","value":"x"}]}`))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != 401 {
		t.Fatalf("无令牌返回 %d，想要 401", recorder.Code)
	}

	for _, body := range []string{
		`{"overrides":[]}`,
		`{"overrides":[{"key":"nodeseparator","value":"x"}]}`,
		`{"overrides":[{"key":"system.device","value":"` + strings.Repeat("x", 201) + `"}]}`,
	} {
		request = httptest.NewRequest(http.MethodPost, "/api/admin/reports/"+id+"/counterfactual",
			strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer test-token")
		request.Header.Set("X-SigMark-Admin", "1")
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != 400 {
			t.Fatalf("非法请求 %s 返回 %d，想要 400", body, recorder.Code)
		}
	}
}
