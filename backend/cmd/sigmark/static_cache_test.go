package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 静态资源策略的守卫：缓存与压缩都改在中间件里，坏掉时页面还能开，只是慢——
// 这种退化没人会立刻发现，所以钉成测试。
func TestStaticCacheHeaders(t *testing.T) {
	cases := []struct{ path, want string }{
		{"/assets/index-abc123.js", "public, max-age=31536000, immutable"},
		{"/assets/index-abc123.css", "public, max-age=31536000, immutable"},
		{"/", "no-cache"},
		{"/index.html", "no-cache"},
	}
	for _, item := range cases {
		recorder := httptest.NewRecorder()
		staticCache(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, item.path, nil))
		if got := recorder.Header().Get("Cache-Control"); got != item.want {
			t.Errorf("%s 的 Cache-Control = %q，应为 %q", item.path, got, item.want)
		}
	}
}

func TestCompressStaticOnlyTouchesTextAssets(t *testing.T) {
	cases := []struct {
		path     string
		encoding string
		want     bool
	}{
		{"/assets/index-abc.js", "gzip, deflate, br", true},
		{"/assets/index-abc.css", "gzip", true},
		{"/", "gzip", true},
		{"/index.html", "gzip", true},
		{"/assets/icon.png", "gzip", false}, // 图片已经压过，再压是白烧 CPU
		{"/api/admin/reports", "gzip", false},
		{"/assets/index-abc.js", "identity", false}, // 客户端不要压缩就不该给
	}
	for _, item := range cases {
		compressed := false
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, item.path, nil)
		request.Header.Set("Accept-Encoding", item.encoding)
		handler := compressStatic(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("x", 64)))
		}))
		handler.ServeHTTP(recorder, request)
		compressed = recorder.Header().Get("Content-Encoding") == "gzip"
		if compressed != item.want {
			t.Errorf("%s（Accept-Encoding: %s）压缩 = %v，应为 %v", item.path, item.encoding, compressed, item.want)
		}
	}
}

func TestGzipResponseDropsContentLengthAndSkipsNon200(t *testing.T) {
	// 200：必须删掉未压缩的 Content-Length，否则浏览器会按旧长度截断。
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Content-Length", "12345")
	writer := gzip.NewWriter(io.Discard)
	response := &gzipResponse{ResponseWriter: recorder, writer: writer}
	response.WriteHeader(http.StatusOK)
	if _, err := response.Write([]byte("hello")); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	_ = writer.Close()
	if got := recorder.Header().Get("Content-Length"); got != "" {
		t.Errorf("200 响应仍带着 Content-Length=%q", got)
	}
	if got := recorder.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding = %q，应为 gzip", got)
	}
	if !strings.Contains(recorder.Header().Get("Vary"), "Accept-Encoding") {
		t.Error("缺少 Vary: Accept-Encoding，中间缓存会把压缩版发给不支持的客户端")
	}

	// 304：不该声称自己压缩过。
	recorder = httptest.NewRecorder()
	writer = gzip.NewWriter(io.Discard)
	response = &gzipResponse{ResponseWriter: recorder, writer: writer}
	response.WriteHeader(http.StatusNotModified)
	_ = writer.Close()
	if got := recorder.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("304 响应被标成了 %q", got)
	}
}
