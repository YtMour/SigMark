package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// 这一组测试钉住四件事：协议骨架、裁剪规则、限流退避、离线验签。
// 其中最重要的是最后一条——「离线」如果只是注释里的一句话，它迟早会被悄悄破坏。

func newTestClient(t *testing.T, handler http.Handler) *apiClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &apiClient{
		base:   server.URL,
		token:  "test-token-not-real",
		http:   server.Client(),
		logger: log.New(io.Discard, "", 0),
	}
}

func roundTrip(t *testing.T, tools *toolset, message string) map[string]any {
	t.Helper()
	server := newRPCServer(tools, log.New(io.Discard, "", 0))
	var out bytes.Buffer
	if err := server.serve(stringsReader(message), &out); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if out.Len() == 0 {
		t.Fatalf("没有响应（消息被当成通知丢掉了）：%s", message)
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("响应不是 JSON：%v（%s）", err, out.String())
	}
	return decoded
}

func stringsReader(text string) io.Reader { return bytes.NewBufferString(text + "\n") }

func TestMCPInitializeNegotiatesProtocol(t *testing.T) {
	tools := newToolset(newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	response := roundTrip(t, tools, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	result, _ := response["result"].(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("协议版本没谈成：%v", result["protocolVersion"])
	}
	capabilities, _ := result["capabilities"].(map[string]any)
	if _, ok := capabilities["tools"]; !ok {
		t.Fatalf("capabilities 只该声明 tools：%v", capabilities)
	}
}

func TestMCPToolsListHasFiveTools(t *testing.T) {
	tools := newToolset(newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	response := roundTrip(t, tools, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	result, _ := response["result"].(map[string]any)
	list, _ := result["tools"].([]any)
	if len(list) != 5 {
		t.Fatalf("应有 5 个工具，实际 %d", len(list))
	}
	names := tools.names()
	for _, expected := range []string{"rom_review", "asset_drift", "core_families", "field_coverage", "evidence_verify"} {
		found := false
		for _, name := range names {
			if name == expected {
				found = true
			}
		}
		if !found {
			t.Fatalf("缺工具 %s（有 %v）", expected, names)
		}
	}
}

func TestMCPUnknownToolSaysWhatIsAvailable(t *testing.T) {
	tools := newToolset(newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	response := roundTrip(t, tools, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"nope","arguments":{}}}`)
	errBlock, _ := response["error"].(map[string]any)
	message, _ := errBlock["message"].(string)
	if !bytes.Contains([]byte(message), []byte("可用工具")) {
		t.Fatalf("未知工具时要列出可用工具：%s", message)
	}
}

func TestMCPTrimKeepsHighDropsInfoButCountsIt(t *testing.T) {
	payload := map[string]any{
		"verdict":     "suspicious",
		"verdictText": "声明与实测讲不通。",
		"summary":     "verdict: suspicious",
		"target":      map[string]any{"model": "SM-S911B", "declaredSoc": "sm8550", "secretField": "不该外泄"},
		"checks": []any{
			map[string]any{"channel": "cpu.cpuParts", "severity": "high", "status": "contradicts-declared-hardware", "advice": "讲不通"},
			map[string]any{"channel": "system.buildId", "severity": "info", "status": "differs-from-baseline", "advice": "正常"},
			map[string]any{"channel": "system.release", "severity": "info", "status": "same-as-baseline", "advice": "正常"},
		},
	}
	trimmed := trimReviewPayload(payload, false)
	checks, _ := trimmed["checks"].([]any)
	if len(checks) != 1 {
		t.Fatalf("默认应只保留 high 项，实际 %d", len(checks))
	}
	if trimmed["checksTotal"] != 3 || trimmed["checksOmitted"] != 2 {
		t.Fatalf("必须说明压掉了多少条：total=%v omitted=%v", trimmed["checksTotal"], trimmed["checksOmitted"])
	}
	counts, _ := trimmed["severityCounts"].(map[string]any)
	if counts["info"] != 2 || counts["high"] != 1 {
		t.Fatalf("计数不对：%v", counts)
	}
	target, _ := trimmed["target"].(map[string]any)
	if _, leaked := target["secretField"]; leaked {
		t.Fatalf("白名单外的字段不许透出：%v", target)
	}
	if _, ok := trimmed["trimNote"]; !ok {
		t.Fatalf("裁剪过就要说出来，否则模型会以为只检查了一条")
	}

	full := trimReviewPayload(payload, true)
	if list, _ := full["checks"].([]any); len(list) != 3 {
		t.Fatalf("verbose=true 应回全量，实际 %d", len(list))
	}
}

func TestMCPRetriesOn429(t *testing.T) {
	var calls int32
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"segment":"whole-library","reports":11}`)
	}))
	payload, err := client.get(context.Background(), "/api/admin/field-coverage", nil)
	if err != nil {
		t.Fatalf("429 后应退避重试成功：%v", err)
	}
	if payload["reports"] != float64(11) {
		t.Fatalf("重试后的响应不对：%v", payload)
	}
	if atomic.LoadInt32(&calls) < 2 {
		t.Fatalf("应当重试过，实际只发了 %d 次", calls)
	}
}

func TestMCPUnauthorizedExplainsBothCauses(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"unauthorized","detail":"内部细节不该外泄"}`)
	}))
	_, err := client.get(context.Background(), "/api/admin/reports", nil)
	if err == nil {
		t.Fatal("401 必须报错")
	}
	apiErrBlock, ok := err.(*apiError)
	if !ok {
		t.Fatalf("401 应翻译成 apiError，实际 %T", err)
	}
	joined := ""
	for _, step := range apiErrBlock.Next {
		joined += step
	}
	if !bytes.Contains([]byte(joined), []byte("ADMIN_TOKEN")) || !bytes.Contains([]byte(joined), []byte("REPOSITORY_READ_TOKEN")) {
		t.Fatalf("要区分「令牌错」与「用了只读令牌」两种补救：%s", joined)
	}
	if bytes.Contains([]byte(apiErrBlock.What), []byte("内部细节")) {
		t.Fatalf("错误文案不许回显后端响应体：%s", apiErrBlock.What)
	}
}

func TestMCPMissingTokenIsConfigError(t *testing.T) {
	t.Setenv("SIGMARK_ADMIN_TOKEN", "")
	t.Setenv("SIGMARK_API_BASE", "http://127.0.0.1:8080")
	_, err := newAPIClientFromEnv()
	failure, ok := err.(*toolFailure)
	if !ok {
		t.Fatalf("缺令牌应是配置错误（toolFailure），实际 %T", err)
	}
	if failure.Code != "missing_token" {
		t.Fatalf("错误码不对：%s", failure.Code)
	}
}

func TestMCPTruncateTextIsRuneSafe(t *testing.T) {
	text := ""
	for i := 0; i < 200; i++ {
		text += "核"
	}
	cut := truncateText(text, 10)
	if len([]rune(cut)) != 10+len([]rune("…（已截断）")) {
		t.Fatalf("按 rune 截断而不是按字节：%q", cut)
	}
	if truncateText("短", 10) != "短" {
		t.Fatal("没超长就不该改")
	}
}

// 离线验签：既要有「通过的包」，也要有「改一个字节就失败」的包。
// 只有通过的用例是没用的——它证明不了签名真的在起作用。
func signedTestPackage(t *testing.T) ([]byte, ed25519.PublicKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	base := map[string]any{
		"packageVersion": "evidence-package/2",
		"reportId":       "7927fd7e-0000-0000-0000-000000000000",
		"inputDigest":    testInputDigest(),
		"parameters": []any{
			map[string]any{"group": "cpu", "key": "cpuParts", "status": "OK", "source": "/proc/cpuinfo", "value": "0x41:0xd05×4"},
			map[string]any{"group": "system", "key": "release", "status": "OK", "source": "Build", "value": "14"},
		},
		"score": map[string]any{"band": "D", "value": 62.5},
	}
	_, canonical, err := canonicalEvidenceJSONLocal(mustMarshal(t, base))
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	digest := sha256.Sum256(canonical)
	digestBytes := digest[:]
	signature := ed25519.Sign(private, digestBytes)
	base["signature"] = map[string]any{
		"algorithm":    "Ed25519",
		"signedDigest": hex.EncodeToString(digestBytes),
		"signature":    base64.StdEncoding.EncodeToString(signature),
		"signedAt":     "2026-11-30T00:00:00Z",
	}
	return mustMarshal(t, base), public
}

func testInputDigest() string {
	lines := []string{
		"cpu.cpuParts\tOK\t/proc/cpuinfo\t0x41:0xd05×4",
		"system.release\tOK\tBuild\t14",
	}
	sorted := make([]string, len(lines))
	copy(sorted, lines)
	// 与后端一致：按整行字节序排序
	if sorted[0] > sorted[1] {
		sorted[0], sorted[1] = sorted[1], sorted[0]
	}
	sum := sha256.Sum256([]byte(sorted[0] + "\n" + sorted[1]))
	return hex.EncodeToString(sum[:])
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := marshalJSON(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func TestMCPEvidenceVerifyAcceptsValidPackageOffline(t *testing.T) {
	var networkCalls int32
	client := newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		atomic.AddInt32(&networkCalls, 1)
	}))
	tools := newToolset(client)
	raw, public := signedTestPackage(t)

	tool := tools.byName["evidence_verify"]
	result, err := tool.invoke(context.Background(), map[string]any{
		"package_json":      string(raw),
		"public_key_base64": base64.StdEncoding.EncodeToString(public),
	})
	if err != nil {
		t.Fatalf("验签不该出错：%v", err)
	}
	payload, _ := result.(map[string]any)
	if payload["ok"] != true || payload["verdict"] != "valid" {
		t.Fatalf("合法包应通过：%v", payload)
	}
	if atomic.LoadInt32(&networkCalls) != 0 {
		t.Fatalf("离线工具不许发网络请求，实际发了 %d 次", networkCalls)
	}
}

func TestMCPEvidenceVerifyRejectsTamperedPackage(t *testing.T) {
	tools := newToolset(newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	raw, public := signedTestPackage(t)

	// 只把 reportId 里一位改掉：这属于最容易被忽视的篡改——
	// 包结构完整、签名块俱在，只是内容与签名对不上了。
	tampered := bytes.Replace(raw, []byte("7927fd7e-0000"), []byte("7927fd7f-0000"), 1)
	tool := tools.byName["evidence_verify"]
	result, err := tool.invoke(context.Background(), map[string]any{
		"package_json":      string(tampered),
		"public_key_base64": base64.StdEncoding.EncodeToString(public),
	})
	if err != nil {
		t.Fatalf("篡改应返回结论而不是错误：%v", err)
	}
	payload, _ := result.(map[string]any)
	if payload["ok"] != false || payload["verdict"] != "invalid" {
		t.Fatalf("篡改必须判 invalid：%v", payload)
	}
	failed := false
	if checks, ok := payload["checks"].([]map[string]any); ok {
		for _, check := range checks {
			if check["state"] == "failed" {
				failed = true
			}
		}
	}
	if !failed {
		t.Fatalf("必须指出哪一查没过：%v", payload["checks"])
	}
}

func TestMCPEvidenceVerifyRejectsWrongKey(t *testing.T) {
	tools := newToolset(newTestClient(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	raw, _ := signedTestPackage(t)
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	result, err := tools.byName["evidence_verify"].invoke(context.Background(), map[string]any{
		"package_json":      string(raw),
		"public_key_base64": base64.StdEncoding.EncodeToString(otherPublic),
	})
	if err != nil {
		t.Fatalf("换公钥应返回结论而不是错误：%v", err)
	}
	payload, _ := result.(map[string]any)
	if payload["ok"] != false {
		t.Fatalf("换一把公钥必须验不过：%v", payload)
	}
}

func TestMCPToolCallThroughJSONRPC(t *testing.T) {
	client := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-SigMark-Admin") != "1" {
			t.Errorf("缺少 X-SigMark-Admin 头")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"segment":"same-soc","reports":3,"models":["SM-S911B"]}`)
	}))
	tools := newToolset(client)
	response := roundTrip(t, tools,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"field_coverage","arguments":{}}}`)
	result, _ := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("正常调用不该是错误：%v", result)
	}
	content, _ := result["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("content 应有一段文本：%v", content)
	}
	if time.Since(time.Now()) > time.Minute {
		t.Fatal("不可能发生，只是避免 time 未被使用")
	}
}
