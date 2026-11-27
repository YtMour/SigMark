package main

// Direction A of the field-set release gate: does the running image carry this
// checkout's field set? Both directions are pinned here — a deployment built from the
// current source must pass, and every stale shape must fail with the side named and a
// command to run. The 2026-11-27 incident is the last test in this file, replaying the
// exact shape that produced an unexplained 400.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestDeployedBackendIsBuiltFromThisCheckout is the gate itself. It talks to the running
// compose service, so it is opt-in: the unit suite must stay green on a machine where the
// container is mid-rebuild, and a check that reddens everyone's `go test ./...` would be
// deleted rather than fixed. Release runs it with SIGMARK_DEPLOY_CHECK=1.
//
// When enabled it never passes by accident: no docker and no SIGMARK_DEPLOY_URL is a
// reported skip, and an unreachable or older backend is a failure.
func TestDeployedBackendIsBuiltFromThisCheckout(t *testing.T) {
	if os.Getenv("SIGMARK_DEPLOY_CHECK") != "1" {
		t.Skip("跳过部署比对：设置 SIGMARK_DEPLOY_CHECK=1 开启（发布前必跑），或直接跑 go run ./cmd/sigmark deploycheck")
	}
	ctx := context.Background()
	target := resolveDeployTarget(ctx)
	if target.URL == "" {
		t.Skipf("跳过字段集部署比对：%s", target.Skipped)
	}
	release := probeDeployedRelease(ctx, target.URL)
	verdict := evaluateDeployedRelease(release, sourceFieldSetExpectation())
	if !verdict.Passed {
		t.Fatalf("运行中的后台与本地源码字段集不一致。\n%s", verdict.String())
	}
	t.Logf("部署来自本地源码（%s）：%s", target.How, verdict.Headline)
}

func readyzFixture(t *testing.T, payload map[string]any) *httptest.Server {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("fixture marshal: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func readyzPayload(fieldSet int, contract int, dictionary string) map[string]any {
	payload := map[string]any{
		"status":            "ready",
		"fieldSet":          fieldSet,
		"dictionaryVersion": dictionary,
	}
	if contract > 0 {
		payload["releaseContract"] = contract
	}
	return payload
}

// TestStaleDeployedFieldSetFails is the direction that actually happened: the image is
// one field set behind. The failure must say the backend is old and hand over the
// command, because "版本不一致" left the operator guessing for hours.
func TestStaleDeployedFieldSetFails(t *testing.T) {
	local := sourceFieldSetExpectation()
	server := readyzFixture(t, readyzPayload(local.FieldSet-1, releaseContractVersion, local.Dictionary))
	verdict := evaluateDeployedRelease(probeDeployedRelease(context.Background(), server.URL), local)
	if verdict.Passed {
		t.Fatal("镜像比源码旧一个字段集却通过了检查，这正是 2026-11-27 的漏洞")
	}
	message := verdict.String()
	if !strings.Contains(message, "后台旧") {
		t.Errorf("失败信息没有指出是后台旧：\n%s", message)
	}
	if !strings.Contains(message, rebuildCommand) {
		t.Errorf("失败信息没有给出重建命令：\n%s", message)
	}
	if !strings.Contains(message, "--build") {
		t.Errorf("失败信息没有提醒 up -d 不会重建镜像：\n%s", message)
	}
}

// TestAheadDeployedFieldSetBlamesLocalCheckout is the mirror image: the deployment is
// newer, so the workspace is the stale side and rebuilding would make it worse.
func TestAheadDeployedFieldSetBlamesLocalCheckout(t *testing.T) {
	local := sourceFieldSetExpectation()
	server := readyzFixture(t, readyzPayload(local.FieldSet+1, releaseContractVersion, local.Dictionary))
	verdict := evaluateDeployedRelease(probeDeployedRelease(context.Background(), server.URL), local)
	if verdict.Passed {
		t.Fatal("部署比源码新却通过检查，会让人用旧源码覆盖已发布的后台")
	}
	message := verdict.String()
	if !strings.Contains(message, "本地旧") {
		t.Errorf("失败信息没有指出是本地源码旧：\n%s", message)
	}
	if strings.Contains(message, rebuildCommand) {
		t.Errorf("部署更新时不该让人重建镜像：\n%s", message)
	}
}

// TestPreContractImageFailsInsteadOfPassing covers the binary that predates the gate:
// it answers ready but carries no release block at all. Treating that as "unknown, fine"
// is how a stale container stays invisible, so it must fail and say why.
func TestPreContractImageFailsInsteadOfPassing(t *testing.T) {
	server := readyzFixture(t, map[string]any{"status": "ready"})
	verdict := evaluateDeployedRelease(probeDeployedRelease(context.Background(), server.URL), sourceFieldSetExpectation())
	if verdict.Passed {
		t.Fatal("没有 releaseContract 的镜像（早于本检查）被当成通过")
	}
	message := verdict.String()
	if !strings.Contains(message, "releaseContract") {
		t.Errorf("失败信息没有解释缺失的是 releaseContract：\n%s", message)
	}
	if !strings.Contains(message, rebuildCommand) {
		t.Errorf("失败信息没有给出重建命令：\n%s", message)
	}
}

// TestArchiveCollapseOutranksFieldSet is the 2026-11-27 shape arriving through the release gate:
// the image is current, the field set matches, and the archive is entirely hidden. The gate must
// fail on the archive and hand over the two commands that end the incident, because on the day
// itself /readyz answered `ready` for four minutes while every report was invisible.
func TestArchiveCollapseOutranksFieldSet(t *testing.T) {
	local := sourceFieldSetExpectation()
	payload := readyzPayload(local.FieldSet, releaseContractVersion, local.Dictionary)
	payload["profileVersion"] = profileVersion
	payload["archive"] = map[string]any{"active": 0, "trashed": 80, "total": 80, "state": archiveAllTrashed}
	server := readyzFixture(t, payload)
	t.Setenv("SIGMARK_DEPLOY_URL", server.URL)
	var out strings.Builder
	if code := runDeployCheck(context.Background(), &out); code != 1 {
		t.Fatalf("exit = %d, want 1（归档全被软删必须报错）\n%s", code, out.String())
	}
	message := out.String()
	for _, want := range []string{"回收站", "80", "/api/admin/report-mutations", "restore"} {
		if !strings.Contains(message, want) {
			t.Errorf("失败输出没有提到 %q：\n%s", want, message)
		}
	}
}

// TestOlderImageWithoutArchiveCountsIsReportedAsAGap: an image that predates the archive block
// cannot answer the question. Saying nothing would be the original blindness, and failing on it
// would duplicate the field-set verdict, so it is named as a gap in the detail.
func TestOlderImageWithoutArchiveCountsIsReportedAsAGap(t *testing.T) {
	local := sourceFieldSetExpectation()
	verdict := evaluateDeployedRelease(deployedRelease{
		URL: "http://fixture", StatusCode: http.StatusOK, Body: "{}",
		Status: "ready", Contract: releaseContractVersion, HasContract: true,
		FieldSet: local.FieldSet, HasFieldSet: true, Dictionary: local.Dictionary,
	}, local)
	if !verdict.Passed {
		t.Fatalf("字段集一致的镜像不该因为缺归档块而失败：\n%s", verdict.String())
	}
	if !strings.Contains(verdict.String(), "不报告归档计数") {
		t.Errorf("缺归档块没有被写明是缺口：\n%s", verdict.String())
	}
}

// TestHealthyArchivePublishesItsCounts: when the archive is healthy the gate still prints the
// numbers, so the reader sees "41 active" instead of having to trust a green line.
func TestHealthyArchivePublishesItsCounts(t *testing.T) {
	local := sourceFieldSetExpectation()
	verdict := evaluateDeployedRelease(deployedRelease{
		URL: "http://fixture", StatusCode: http.StatusOK, Body: "{}",
		Status: "ready", Contract: releaseContractVersion, HasContract: true,
		FieldSet: local.FieldSet, HasFieldSet: true, Dictionary: local.Dictionary,
		HasArchive: true, ArchiveState: archiveOK, ArchiveActive: 41, ArchiveTrashed: 19,
	}, local)
	if !verdict.Passed {
		t.Fatalf("归档健康却判定失败：\n%s", verdict.String())
	}
	if !strings.Contains(verdict.String(), "active=41") || !strings.Contains(verdict.String(), "trashed=19") {
		t.Errorf("通过的输出没有给出归档计数：\n%s", verdict.String())
	}
}

// TestUnreachableBackendFailsInsteadOfSkipping keeps "no answer" from reading as "fine".
func TestUnreachableBackendFailsInsteadOfSkipping(t *testing.T) {
	verdict := evaluateDeployedRelease(deployedRelease{URL: "http://127.0.0.1:1", Status: "连接失败：connection refused"},
		sourceFieldSetExpectation())
	if verdict.Passed {
		t.Fatal("连不上后台却判定通过")
	}
	if !strings.Contains(verdict.Headline, "连不上") {
		t.Errorf("标题没有说明连不上：%q", verdict.Headline)
	}
}

// TestDictionaryDriftFails catches a field-set number that stayed put while the
// dictionary moved — the shape where someone bumps dictionaryVersion only.
func TestDictionaryDriftFails(t *testing.T) {
	local := sourceFieldSetExpectation()
	server := readyzFixture(t, readyzPayload(local.FieldSet, releaseContractVersion, local.Dictionary+"/stale"))
	verdict := evaluateDeployedRelease(probeDeployedRelease(context.Background(), server.URL), local)
	if verdict.Passed {
		t.Fatal("字典版本不一致却通过检查")
	}
	if !strings.Contains(verdict.Headline, "字典版本") {
		t.Errorf("失败信息没有指出字典版本：%q", verdict.Headline)
	}
}

// TestDeployCheckPassesAgainstMatchingDeployment drives the CLI entry point end to end:
// resolve target from the environment, probe over HTTP, exit 0.
func TestDeployCheckPassesAgainstMatchingDeployment(t *testing.T) {
	local := sourceFieldSetExpectation()
	payload := readyzPayload(local.FieldSet, releaseContractVersion, local.Dictionary)
	payload["profileVersion"] = profileVersion
	server := readyzFixture(t, payload)
	t.Setenv("SIGMARK_DEPLOY_URL", server.URL)
	var out strings.Builder
	code := runDeployCheck(context.Background(), &out)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "通过") {
		t.Errorf("通过的输出没有说通过：\n%s", out.String())
	}
	if !strings.Contains(out.String(), "SIGMARK_DEPLOY_URL") {
		t.Errorf("输出没有写明目标来源：\n%s", out.String())
	}
}

// TestDeployCheckExitsNonZeroOnStaleDeployment is the reverse direction through the real
// CLI path, not just the verdict struct.
func TestDeployCheckExitsNonZeroOnStaleDeployment(t *testing.T) {
	local := sourceFieldSetExpectation()
	server := readyzFixture(t, readyzPayload(local.FieldSet-1, releaseContractVersion, local.Dictionary))
	t.Setenv("SIGMARK_DEPLOY_URL", server.URL)
	var out strings.Builder
	if code := runDeployCheck(context.Background(), &out); code != 1 {
		t.Fatalf("exit = %d, want 1\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), rebuildCommand) {
		t.Errorf("失败输出没有重建命令：\n%s", out.String())
	}
}

// TestDeployCheckSkipsWithoutDockerOrTarget pins the graceful path: no docker on PATH and
// no URL means "skipped, here is why", exit 2 — never exit 0, which would let a release
// script sail past an unchecked deployment.
func TestDeployCheckSkipsWithoutDockerOrTarget(t *testing.T) {
	t.Setenv("SIGMARK_DEPLOY_URL", "")
	t.Setenv("SIGMARK_DEPLOY_CONTAINER", "")
	t.Setenv("PATH", t.TempDir())
	var out strings.Builder
	if code := runDeployCheck(context.Background(), &out); code != 2 {
		t.Fatalf("exit = %d, want 2\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "跳过") || !strings.Contains(out.String(), "docker") {
		t.Errorf("跳过原因没有提到 docker：\n%s", out.String())
	}
}

// TestFieldSetAheadGuardSurvivesReleaseGate is the guard for the branch the operator
// reads first. It is next to the gate because a release that loses it puts the 2026-11-27
// confusion back: a 400 that does not say which side is behind.
func TestFieldSetAheadGuardSurvivesReleaseGate(t *testing.T) {
	code, body := submitProbe(t, reportWithFieldSet(latestFieldSet+1))
	if code != 400 || body["error"] != "field_set_ahead" {
		t.Fatalf("status=%d error=%v, want 400 field_set_ahead", code, body["error"])
	}
	if got, want := body["serverFieldSet"], float64(latestFieldSet); got != want {
		t.Errorf("serverFieldSet = %v, want %v", got, want)
	}
	if got, want := body["reportFieldSet"], float64(latestFieldSet+1); got != want {
		t.Errorf("reportFieldSet = %v, want %v", got, want)
	}
}

// TestReadyzReportsCompiledInFieldSet pins the server half of direction A at the handler
// level, so the gate keeps working even when no container is running: the value in the
// payload must be the constant this binary was compiled with, not something derived from
// the database or the request.
func TestReadyzReportsCompiledInFieldSet(t *testing.T) {
	payload := readyzReleasePayload()
	if payload["fieldSet"] != latestFieldSet {
		t.Errorf("readyz fieldSet = %v, want %d", payload["fieldSet"], latestFieldSet)
	}
	if payload["dictionaryVersion"] != dictionaryVersion {
		t.Errorf("readyz dictionaryVersion = %v, want %s", payload["dictionaryVersion"], dictionaryVersion)
	}
	if payload["profileVersion"] != profileVersion {
		t.Errorf("readyz profileVersion = %v, want %s", payload["profileVersion"], profileVersion)
	}
	if payload["releaseContract"] != releaseContractVersion {
		t.Errorf("readyz releaseContract = %v, want %d", payload["releaseContract"], releaseContractVersion)
	}
	if _, ok := payload["build"]; !ok {
		t.Error("readyz 没有 build 字段，注入的构建标识无处可报")
	}
}
