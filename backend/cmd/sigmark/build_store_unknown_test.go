package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 构建中心的三态：unknown / absent / 正常。
//
// ## 修的是什么
//
// `buildIndex` 里两行 `readJSON(...)` 把错误全吞了：
//
//	publishedID, _ := readJSON[string](root, "current.json")
//	heartbeat, _ := readJSON[time.Time](root, "worker-heartbeat.json")
//
// 于是「current.json 坏了」显示成「没有已发布版本」，「心跳读不了」显示成「worker 离线」。
// 这两句话都会让运维去查错误的东西：前者去查发布流程，后者去查 worker 进程，
// 而真正坏的是文件本身。`versions()` 也一样：catalog 读不懂时回空列表 = 「没有已批准版本」。
//
// ## 改法
//
// 文件读分成三态（读到 / 不存在 / 读不了），响应里加 `publishedStatus` / `workerStatus` /
// `versionsStatus`；`workerOnline` 在未知时发 null（字段名不变，只是允许 null）。
// 前端字段名一个没改，只加字段。

func buildStoreHandler(t *testing.T, base string) http.Handler {
	t.Helper()
	return (server{token: "test-token", builds: &buildCenter{
		root: base, catalog: filepath.Join(base, "versions.json"),
	}}).routes()
}

func getBuildIndex(t *testing.T, handler http.Handler) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/builds", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("GET /api/admin/builds = %d，想要 200（body=%s）", res.Code, res.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON：%v (%s)", err, res.Body.String())
	}
	return body
}

// 写坏 current.json / worker-heartbeat.json / versions.json：看板必须说「未知」。
func TestBuildIndexSaysUnknownWhenStoreFilesAreUnreadable(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"current.json", "worker-heartbeat.json", "versions.json"} {
		if err := root.WriteFile(name, []byte("{ this is not json"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	body := getBuildIndex(t, buildStoreHandler(t, base))
	if body["publishedStatus"] != buildStateUnknown {
		t.Fatalf("current.json 读坏时 publishedStatus = %v，想要 %q", body["publishedStatus"], buildStateUnknown)
	}
	if body["workerStatus"] != buildStateUnknown {
		t.Fatalf("心跳读坏时 workerStatus = %v，想要 %q", body["workerStatus"], buildStateUnknown)
	}
	if body["versionsStatus"] != buildStateUnknown {
		t.Fatalf("catalog 读坏时 versionsStatus = %v，想要 %q", body["versionsStatus"], buildStateUnknown)
	}
	// 关键断言：workerOnline 必须是 null，不能是 false（false = 「离线」，一次我们并不知道的断言）。
	if value, present := body["workerOnline"]; !present || value != nil {
		t.Fatalf("workerOnline = %v（present=%v），读失败时必须是 null；false 会被读成「worker 离线」", value, present)
	}
	if _, ok := body["workerOnline"].(bool); ok {
		t.Fatal("workerOnline 仍然是布尔：读失败与「真的离线」又同形了")
	}
	// publishedId 不许把坏文件里的垃圾当 id 发出去。
	if id, _ := body["publishedId"].(string); id != "" {
		t.Fatalf("读坏时 publishedId = %q，想要空串（由 publishedStatus 说明是未知）", id)
	}
	note, _ := body["note"].(string)
	if !strings.Contains(note, "未知") {
		t.Fatalf("note 没有说「未知」：%q", note)
	}
	for _, want := range []string{"current.json", "worker-heartbeat.json", "versions.json"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note 没有点名 %s：%q", want, note)
		}
	}
}

// 文件不存在：这是真的事实，不是未知。三态里 absent 必须与 unknown 分得开。
func TestBuildIndexSaysAbsentWhenStoreFilesAreMissing(t *testing.T) {
	base := t.TempDir()
	body := getBuildIndex(t, buildStoreHandler(t, base))
	for _, field := range []string{"publishedStatus", "workerStatus", "versionsStatus"} {
		if body[field] != buildStateAbsent {
			t.Fatalf("%s = %v，想要 %q", field, body[field], buildStateAbsent)
		}
	}
	// 没有心跳文件 = worker 从没启动过：这是「离线」的合理证据，可以是 false。
	if online, ok := body["workerOnline"].(bool); !ok || online {
		t.Fatalf("workerOnline = %v，想要 false（从未写过心跳）", body["workerOnline"])
	}
	if note, _ := body["note"].(string); note != "" {
		t.Fatalf("三个文件都只是不存在，却附了一句警示：%q", note)
	}
	if versions, ok := body["versions"].([]any); !ok || len(versions) != 0 {
		t.Fatalf("versions = %v，想要空数组（不是 null/缺字段）", body["versions"])
	}
}

// 正常路径不许被这次改动带偏：状态是 reported，online 是真布尔。
func TestBuildIndexNormalPathReportsLive(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	revision := strings.Repeat("1", 40)
	if err := writeJSON(root, "versions.json", []buildVersion{{Name: "Approved", Commit: revision}}); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	if err := writeJSON(root, "current.json", id); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(root, "worker-heartbeat.json", time.Now()); err != nil {
		t.Fatal(err)
	}
	body := getBuildIndex(t, buildStoreHandler(t, base))
	if body["publishedStatus"] != buildStateReported || body["publishedId"] != id {
		t.Fatalf("发布状态 = %v / %v，想要 reported / %s", body["publishedStatus"], body["publishedId"], id)
	}
	if body["workerStatus"] != buildStateReported {
		t.Fatalf("workerStatus = %v，想要 %q", body["workerStatus"], buildStateReported)
	}
	if online, ok := body["workerOnline"].(bool); !ok || !online {
		t.Fatalf("workerOnline = %v，想要 true", body["workerOnline"])
	}
	if body["versionsStatus"] != buildStateReported {
		t.Fatalf("versionsStatus = %v，想要 %q", body["versionsStatus"], buildStateReported)
	}
	if note, _ := body["note"].(string); note != "" {
		t.Fatalf("全部正常却附了警示：%q", note)
	}
}

// current.json 坏掉时，App 的「检查更新」不许收到 404 no_published_apk——
// 那会被读成「你已是最新」，而真相应是「读不到发布记录」。
func TestDownloadInfoSaysUnavailableWhenCurrentIsUnreadable(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("current.json", []byte("not json"), 0644); err != nil {
		t.Fatal(err)
	}
	handler := buildStoreHandler(t, base)

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/downloads/current", nil))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("current.json 读坏时 = %d，想要 503（不是 404「没有已发布 APK」）：%s", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "build_store_unavailable") {
		t.Fatalf("错误码不对：%s", res.Body.String())
	}

	// 对照组：文件真的不存在 → 404 no_published_apk（这是正确形状，必须保住）。
	empty := buildStoreHandler(t, t.TempDir())
	res = httptest.NewRecorder()
	empty.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/downloads/current", nil))
	if res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), "no_published_apk") {
		t.Fatalf("没有发布过时 = %d %s，想要 404 no_published_apk", res.Code, res.Body.String())
	}
}

// 发布闸门依赖 current.json。读不到它时不许当成「没有发布过」继续：
// 那样「版本必须更新 / 签名不许换」两道检查会被整段跳过。
func TestPublishRefusesWhenCurrentReleaseIsUnreadable(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	payload := []byte("apk payload")
	sum := sha256.Sum256(payload)
	job := buildJob{
		ID: strings.Repeat("c", 32), Name: "Test", Commit: strings.Repeat("1", 40),
		State: "succeeded", CreatedAt: time.Now().UTC(),
		Size: int64(len(payload)), SHA256: hex.EncodeToString(sum[:]),
		Version: "0.13.0", VersionCode: 13,
	}
	dir := "jobs/" + job.ID
	if err := root.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(dir+"/sigmark.apk", payload, 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(root, dir+"/job.json", job); err != nil {
		t.Fatal(err)
	}

	publish := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/builds/"+job.ID+"/publish", nil)
		req.Header.Set("Authorization", "Bearer test-token")
		req.Header.Set("X-SigMark-Admin", "1")
		res := httptest.NewRecorder()
		buildStoreHandler(t, base).ServeHTTP(res, req)
		return res
	}

	// 坏掉的 current.json：不许静默跳过闸门。
	if err := root.WriteFile("current.json", []byte("{ bad"), 0644); err != nil {
		t.Fatal(err)
	}
	if res := publish(); res.Code != http.StatusServiceUnavailable {
		t.Fatalf("current.json 读坏时发布 = %d，想要 503（闸门无法执行）：%s", res.Code, res.Body.String())
	}

	// 对照组：真的没有发布过 → 第一次发布，允许。
	if err := root.Remove("current.json"); err != nil {
		t.Fatal(err)
	}
	if res := publish(); res.Code != http.StatusOK {
		t.Fatalf("首次发布 = %d，想要 200：%s", res.Code, res.Body.String())
	}
}

// job.json 读不懂的目录必须被计数，而不是悄悄从列表里消失。
func TestListBuildsCountsUnreadableJobs(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	id := strings.Repeat("b", 32)
	if err := root.MkdirAll("jobs/"+id, 0755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("jobs/"+id+"/job.json", []byte("{ broken"), 0644); err != nil {
		t.Fatal(err)
	}
	jobs, unreadable, err := listBuilds(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 || unreadable != 1 {
		t.Fatalf("jobs=%d unreadable=%d，想要 0/1（读坏的任务必须被数出来）", len(jobs), unreadable)
	}
}

// 发布状态与 worker 状态的纯函数：三态两两可区分。
func TestBuildStateTriStatesAreDistinct(t *testing.T) {
	if publishedStatusOf(strings.Repeat("a", 32), fileReadOK) != buildStateReported {
		t.Fatal("合法 id 没有被认成 reported")
	}
	if publishedStatusOf("garbage", fileReadOK) != buildStateUnknown {
		t.Fatal("文件在但内容不是构建 id，不能当成「没有发布」")
	}
	if publishedStatusOf("", fileReadMissing) != buildStateAbsent {
		t.Fatal("文件不存在却不是 absent")
	}
	if publishedStatusOf("", fileReadFailed) != buildStateUnknown {
		t.Fatal("读失败却不是 unknown")
	}

	now := time.Now()
	if status, online := workerStateOf(now, fileReadOK, now); status != buildStateReported || online == nil || !*online {
		t.Fatalf("新鲜心跳 = (%q, %v)，想要 reported/true", status, online)
	}
	if status, online := workerStateOf(now.Add(-time.Hour), fileReadOK, now); status != buildStateReported || online == nil || *online {
		t.Fatalf("过期心跳 = (%q, %v)，想要 reported/false（真的离线）", status, online)
	}
	if status, online := workerStateOf(time.Time{}, fileReadFailed, now); status != buildStateUnknown || online != nil {
		t.Fatalf("心跳读失败 = (%q, %v)，想要 unknown/nil", status, online)
	}
}
