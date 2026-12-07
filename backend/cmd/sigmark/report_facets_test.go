package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// 参数顺序是**位置契约**：SQL 用 $3..$7 按名绑定，顺序错一位就是「每个筛选都错列」，
// 而且不会报错。2026-12-08 之前这条测试只钉住 args[5]（api）——把 readFacets 的键序
// 改成 {brand,model,device,api,android} 仍然绿，而 $5 会拿到 device 的值、$7 拿到 android。
// 现在把 7 个位置逐个钉住，键序一动就红。
func TestFacetParameters(t *testing.T) {
	query := "?brand=Brand&model=Model&android=14&api=29&device=Device&q=hello&batch=lan"
	r := httptest.NewRequest("GET", "/"+query, nil)
	args, ok := reportScope(httptest.NewRecorder(), r)
	if !ok {
		t.Fatal("合法筛选被拒")
	}
	if len(args) != 7 {
		t.Fatalf("参数个数 = %d，想要 7（batch, query, brand, model, android, api, device）", len(args))
	}
	want := []any{"lan", "hello", "Brand", "Model", "14", "29", "Device"}
	for i, expected := range want {
		if args[i] != expected {
			t.Fatalf("args[%d] = %v，想要 %v —— 位置契约被改了（SQL 是按 $n 绑的，错位不会报错，只会错列）",
				i, args[i], expected)
		}
	}
	for _, suffix := range []string{"", "?api=29", "?api=~missing", "?brand=Example&model=Example+One&device=example"} {
		r := httptest.NewRequest("GET", "/"+suffix, nil)
		if _, ok := reportScope(httptest.NewRecorder(), r); !ok {
			t.Fatalf("scope %q 被拒", suffix)
		}
	}
	for _, suffix := range []string{"api=-1", "api=01", "api=NaN", "api=1000", "device=%00", "brand=" + strings.Repeat("x", 513)} {
		w := httptest.NewRecorder()
		_, ok := reportScope(w, httptest.NewRequest("GET", "/?"+suffix, nil))
		if ok || w.Code != 400 {
			t.Fatalf("invalid filter accepted: %q", suffix)
		}
	}
}

func TestExportGuards(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	if !(exportSelection{Mode: "selected", IDs: []string{id}}).valid() || !(exportSelection{Mode: "filtered"}).valid() {
		t.Fatal("invalid validation for supported modes")
	}
	for _, input := range []exportSelection{
		{Mode: "selected", IDs: []string{id, id}}, {Mode: "selected"}, {Mode: "selected", IDs: make([]string, 31)},
		{Mode: "filtered", IDs: []string{id}}, {Mode: "all"}, {Mode: "selected", IDs: []string{"../manifest.json"}},
	} {
		if input.valid() {
			t.Fatalf("accepted invalid export request: %#v", input)
		}
	}
	router := (server{token: "test-token"}).routes()
	for _, probe := range []struct {
		path, auth, intent, body string
		want                     int
	}{
		{"/api/admin/report-facets", "", "", "", 401},
		{"/api/admin/reports/export", "", "", "{}", 401},
		{"/api/admin/reports/export", "Bearer test-token", "", "{}", 403},
		{"/api/admin/reports/export", "Bearer test-token", "1", `{"mode":"filtered","other":1}`, 400},
		{"/api/admin/reports/export", "Bearer test-token", "1", `{"mode":"filtered"}` + strings.Repeat(" ", 4096), 400},
	} {
		method := "POST"
		if probe.path == "/api/admin/report-facets" {
			method = "GET"
		}
		r := httptest.NewRequest(method, probe.path, strings.NewReader(probe.body))
		r.Header.Set("Authorization", probe.auth)
		r.Header.Set("X-SigMark-Admin", probe.intent)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != probe.want {
			t.Fatalf("%s %s: got %d, want %d", method, probe.path, w.Code, probe.want)
		}
	}
}
