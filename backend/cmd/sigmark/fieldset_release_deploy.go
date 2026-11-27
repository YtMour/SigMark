package main

// Release gate for the seventh item on the field-set checklist: rebuilding the image.
//
// Field-set upgrades already fail loudly when six places disagree — latestFieldSet,
// dictionaryVersion, profileVersion, scoreVersion, maxFieldsFor and the app-side
// LanFieldSetVersion plus its projection fixture. The seventh item is the deployed
// container, and until now nothing checked it. On 2026-11-27 an APK at field set 29 was
// rejected with a plain 400 because the api container still carried field set 28: the
// container was Up and /readyz answered ready, so the operator saw a healthy deployment.
//
// The distinction that matters is "the running binary was compiled before the field set
// moved". A container can only be trusted to report that if the value is compiled into
// it, so /readyz now carries the field set the binary was built from (see ready() in
// main.go). This file holds the comparison, shared by `go run ./cmd/sigmark deploycheck`
// and by the release test in fieldset_release_deploy_test.go.
//
// Two honest limits, both handled rather than hidden:
//   - A binary built before this gate existed has no `releaseContract` key at all. That
//     is the 2026-11-27 shape, so it is reported as "image predates the gate", not as
//     "unknown, assuming fine".
//   - When /readyz is unreachable the check reports that and fails; it never treats an
//     absent answer as a pass.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// releaseContractVersion is bumped when the /readyz release block changes shape. A
// deployed binary that does not report this key is older than the gate itself.
const releaseContractVersion = 1

// buildStamp is injected at link time when someone wants the deployed revision next to
// the field set: -ldflags "-X main.buildStamp=$(git rev-parse --short HEAD)". Empty is
// fine; it is reported, never required.
var buildStamp string

// fieldSetExpectation is what the current checkout compiles to.
type fieldSetExpectation struct {
	FieldSet   int
	Dictionary string
}

func sourceFieldSetExpectation() fieldSetExpectation {
	return fieldSetExpectation{FieldSet: latestFieldSet, Dictionary: dictionaryVersion}
}

// deployedRelease is the subset of /readyz this check reads.
type deployedRelease struct {
	URL         string
	StatusCode  int
	Status      string
	Contract    int
	HasContract bool
	FieldSet    int
	HasFieldSet bool
	Dictionary  string
	Build       string
	Body        string
	// The archive block is read here for the same reason as the field set: a container can be
	// Up, answer ready, and have every report hidden behind trashed_at. On 2026-11-27 that
	// state outlived four minutes of "everything looks fine".
	HasArchive     bool
	ArchiveState   string
	ArchiveActive  int64
	ArchiveTrashed int64
}

// deployTarget is where the running server was found and how.
type deployTarget struct {
	URL     string
	How     string
	Skipped string
}

// resolveDeployTarget prefers an explicit URL, then the compose settings in backend/.env,
// then docker. The .env step matters: it is a local file read, so the check still finds the
// running server when the docker CLI is unavailable, slow or blocked; docker is only the
// third option. Every miss degrades to Skipped, never to a pass.
func resolveDeployTarget(ctx context.Context) deployTarget {
	if url := strings.TrimRight(strings.TrimSpace(os.Getenv("SIGMARK_DEPLOY_URL")), "/"); url != "" {
		return deployTarget{URL: url, How: "SIGMARK_DEPLOY_URL"}
	}
	if target := targetFromComposeEnv(); target.URL != "" {
		return target
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return deployTarget{Skipped: "没有 SIGMARK_DEPLOY_URL、backend/.env 里也没有 LAN_BIND/LAN_PORT，且找不到 docker 命令；无法定位运行中的后台"}
	}
	container := strings.TrimSpace(os.Getenv("SIGMARK_DEPLOY_CONTAINER"))
	if container == "" {
		container = "sigmark-lan-api-1"
	}
	out, err := exec.CommandContext(ctx, "docker", "inspect", container, "--format", "{{json .NetworkSettings.Ports}}").CombinedOutput()
	if err != nil {
		return deployTarget{Skipped: fmt.Sprintf("docker inspect %s 失败（%s）；用 SIGMARK_DEPLOY_URL 指定地址",
			container, firstLine(string(out), err))}
	}
	var ports map[string][]struct {
		HostIP   string `json:"HostIp"`
		HostPort string `json:"HostPort"`
	}
	if err := json.Unmarshal(out, &ports); err != nil {
		return deployTarget{Skipped: fmt.Sprintf("解析 docker inspect 端口失败：%v", err)}
	}
	for _, binding := range ports["8080/tcp"] {
		if binding.HostPort == "" {
			continue
		}
		host := binding.HostIP
		if host == "" || host == "0.0.0.0" {
			host = "127.0.0.1"
		}
		return deployTarget{URL: "http://" + host + ":" + binding.HostPort, How: "docker inspect " + container}
	}
	return deployTarget{Skipped: fmt.Sprintf("容器 %s 没有把 8080/tcp 发布到主机；用 SIGMARK_DEPLOY_URL 指定地址", container)}
}

// targetFromComposeEnv reads the same LAN_BIND/LAN_PORT that compose.yaml interpolates, so
// the check points at exactly the address the deployment was started with. A missing or
// unreadable .env is not an error here; it just moves on to docker.
func targetFromComposeEnv() deployTarget {
	path := ""
	for _, candidate := range []string{"backend" + string(os.PathSeparator) + ".env",
		".." + string(os.PathSeparator) + "backend" + string(os.PathSeparator) + ".env",
		".env"} {
		if _, err := os.Stat(candidate); err == nil {
			path = candidate
			break
		}
	}
	if path == "" {
		return deployTarget{}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return deployTarget{}
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"'`)
	}
	host, port := values["LAN_BIND"], values["LAN_PORT"]
	if host == "" {
		return deployTarget{}
	}
	if port == "" {
		port = "48272"
	}
	return deployTarget{URL: "http://" + host + ":" + port, How: path + " 的 LAN_BIND/LAN_PORT"}
}

func firstLine(output string, err error) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return err.Error()
	}
	if index := strings.IndexByte(output, '\n'); index >= 0 {
		output = output[:index]
	}
	return output
}

// probeDeployedRelease reads /readyz. The endpoint is the existing health probe, so the
// gate adds no new surface: the field set it now reports is the same number the 400
// `field_set_ahead` response already hands to any client that sends the app marker.
func probeDeployedRelease(ctx context.Context, url string) deployedRelease {
	release := deployedRelease{URL: url}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url+"/readyz", nil)
	if err != nil {
		release.Status = "请求构造失败：" + err.Error()
		return release
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		release.Status = "连接失败：" + err.Error()
		return release
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	release.StatusCode, release.Body = resp.StatusCode, strings.TrimSpace(string(body))
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		release.Status = "响应不是 JSON：" + release.Body
		return release
	}
	if status, ok := payload["status"].(string); ok {
		release.Status = status
	}
	if contract, ok := payload["releaseContract"].(float64); ok {
		release.Contract, release.HasContract = int(contract), true
	}
	if fieldSet, ok := payload["fieldSet"].(float64); ok {
		release.FieldSet, release.HasFieldSet = int(fieldSet), true
	}
	if dictionary, ok := payload["dictionaryVersion"].(string); ok {
		release.Dictionary = dictionary
	}
	if build, ok := payload["build"].(string); ok {
		release.Build = build
	}
	if archive, ok := payload["archive"].(map[string]any); ok {
		release.HasArchive = true
		if state, ok := archive["state"].(string); ok {
			release.ArchiveState = state
		}
		if n, ok := archive["active"].(float64); ok {
			release.ArchiveActive = int64(n)
		}
		if n, ok := archive["trashed"].(float64); ok {
			release.ArchiveTrashed = int64(n)
		}
	}
	return release
}

// releaseVerdict is the whole answer: pass/fail plus the two lines an operator acts on.
type releaseVerdict struct {
	Passed   bool
	Headline string
	Detail   []string
	Actions  []string
}

const rebuildCommand = "cd backend && docker compose up -d --build api"

func (v releaseVerdict) String() string {
	var out strings.Builder
	if v.Passed {
		out.WriteString("字段集发布检查：通过\n")
	} else {
		out.WriteString("字段集发布检查：失败\n")
	}
	out.WriteString("  结论：" + v.Headline + "\n")
	for _, line := range v.Detail {
		out.WriteString("  " + line + "\n")
	}
	if len(v.Actions) > 0 {
		out.WriteString("  动作：\n")
		for _, action := range v.Actions {
			out.WriteString("    " + action + "\n")
		}
	}
	return out.String()
}

// evaluateDeployedRelease compares what the running binary was compiled with against
// what this checkout compiles to, and names the side that is behind.
func evaluateDeployedRelease(release deployedRelease, local fieldSetExpectation) releaseVerdict {
	detail := []string{
		"部署地址：" + release.URL,
		"/readyz：" + fmt.Sprintf("%d", release.StatusCode) + " " + oneLine(release.Body),
		fmt.Sprintf("本地源码：fieldSet=%d，dictionaryVersion=%s", local.FieldSet, local.Dictionary),
	}
	if release.StatusCode == 0 {
		return releaseVerdict{
			Headline: "连不上正在跑的后台，无法判断部署新旧：" + release.Status,
			Detail:   detail,
			Actions: []string{
				"确认 compose 已启动：docker compose ps",
				"若后台在别处：设置 SIGMARK_DEPLOY_URL 再跑一次",
			},
		}
	}
	if release.StatusCode != http.StatusOK {
		return releaseVerdict{
			Headline: fmt.Sprintf("/readyz 返回 %d，后台不健康，先修健康状态再谈字段集", release.StatusCode),
			Detail:   detail,
			Actions:  []string{"docker compose logs api --tail 50"},
		}
	}
	// An archive whose rows are all hidden outranks every field-set question: a mismatched
	// field set means the report is described wrongly, while an all-trashed archive means the
	// reports cannot be read at all. Checking it before the contract also means an older image
	// that happens to report the archive block still gets the more serious verdict.
	if release.HasArchive && release.ArchiveState == archiveAllTrashed {
		return releaseVerdict{
			Headline: fmt.Sprintf("归档里 %d 份报告全部在回收站，接口会返回空列表：这是数据看不见，不是没有数据",
				release.ArchiveTrashed),
			Detail: append(detail, "这正是 2026-11-27 事故的形态：数据库有数据，接口说没有。此时字段集是否一致不重要。"),
			Actions: []string{
				"先查是谁动的：curl -s -H 'Authorization: Bearer <ADMIN_TOKEN>' -H 'X-SigMark-Admin: 1' " +
					release.URL + "/api/admin/report-mutations",
				"确认是误操作后再恢复：POST " + release.URL + "/api/admin/reports/manage " +
					`{"action":"restore","ids":[…]}（一次最多 30 个 id）`,
				"恢复后复跑：go run ./cmd/sigmark deploycheck",
			},
		}
	}
	if !release.HasContract || release.Contract != releaseContractVersion {
		return releaseVerdict{
			Headline: "运行中的镜像早于字段集发布契约：/readyz 没有 releaseContract 块，说明它编译自还没有这项报告的代码",
			Detail:   append(detail, "这正是 2026-11-27 事故的形态：容器 Up、/readyz 返回 ready，但它编译进的是旧字段集。"),
			Actions: []string{
				"重建镜像：" + rebuildCommand,
				"（docker compose up -d 不会重建镜像，必须带 --build）",
				"重建后复跑：go run ./cmd/sigmark deploycheck",
			},
		}
	}
	if !release.HasFieldSet {
		return releaseVerdict{
			Headline: "运行中的镜像报告了契约版本却没有 fieldSet，报告本身有问题",
			Detail:   detail,
			Actions:  []string{"重建镜像：" + rebuildCommand},
		}
	}
	detail = append(detail,
		fmt.Sprintf("运行中镜像：fieldSet=%d，dictionaryVersion=%s", release.FieldSet, release.Dictionary))
	if release.Build != "" {
		detail = append(detail, "运行中镜像注入的构建标识："+release.Build)
	}
	if !release.HasArchive {
		// Older images cannot answer this, and pretending they are healthy would recreate the
		// original blindness. It is reported as a gap, not as a failure, because a stale image
		// is already failed or warned about on the field-set axis.
		detail = append(detail, "运行中的镜像不报告归档计数（早于本检查）：归档是否健康无法判断")
	} else {
		detail = append(detail, fmt.Sprintf("运行中镜像的归档：active=%d trashed=%d state=%s",
			release.ArchiveActive, release.ArchiveTrashed, release.ArchiveState))
	}
	switch {
	case release.FieldSet < local.FieldSet:
		return releaseVerdict{
			Headline: fmt.Sprintf("后台旧：镜像里编译进的是字段集 %d，本地源码已经是 %d", release.FieldSet, local.FieldSet),
			Detail:   detail,
			Actions: []string{
				"重建并重启镜像：" + rebuildCommand,
				"（docker compose up -d 不会重建镜像，必须带 --build）",
				"重建后复跑：go run ./cmd/sigmark deploycheck",
			},
		}
	case release.FieldSet > local.FieldSet:
		return releaseVerdict{
			Headline: fmt.Sprintf("本地旧：部署的字段集 %d 高于本地源码 %d，这个工作区没跟上已发布的后台", release.FieldSet, local.FieldSet),
			Detail:   detail,
			Actions: []string{
				"先同步源码：git pull（不要用镜像降级去迁就旧源码）",
				"同步后复跑：go run ./cmd/sigmark deploycheck",
			},
		}
	}
	if release.Dictionary != local.Dictionary {
		return releaseVerdict{
			Headline: fmt.Sprintf("字段集相同但字典版本不一致：运行中 %s，本地 %s", release.Dictionary, local.Dictionary),
			Detail:   detail,
			Actions:  []string{"重建镜像：" + rebuildCommand},
		}
	}
	return releaseVerdict{
		Passed:   true,
		Headline: fmt.Sprintf("运行中的后台就是本地源码：字段集 %d，字典 %s", local.FieldSet, local.Dictionary),
		Detail:   detail,
	}
}

// readyzReleasePayload is the body /readyz adds on top of the health status. It is a
// function rather than an inline literal so the release test can pin the exact numbers
// without a database: the point of the block is that these values are compiled in, so
// they must not depend on anything the server reads at runtime.
func readyzReleasePayload() map[string]any {
	return map[string]any{
		"status":            "ready",
		"releaseContract":   releaseContractVersion,
		"fieldSet":          latestFieldSet,
		"dictionaryVersion": dictionaryVersion,
		"profileVersion":    profileVersion,
		"build":             buildStamp,
	}
}

func oneLine(text string) string {
	text = strings.ReplaceAll(text, "\n", " ")
	if len(text) > 240 {
		text = text[:240] + "…"
	}
	return text
}

// runDeployCheck is the `deploycheck` entry point. Exit code 0 only on a pass, so it can
// be dropped into a release script unchanged.
func runDeployCheck(ctx context.Context, out io.Writer) int {
	target := resolveDeployTarget(ctx)
	if target.URL == "" {
		fmt.Fprintln(out, "字段集发布检查：跳过")
		fmt.Fprintln(out, "  原因："+target.Skipped)
		fmt.Fprintln(out, "  要检查某个地址：设置 SIGMARK_DEPLOY_URL=http://host:port 再跑一次")
		return 2
	}
	fmt.Fprintln(out, "  目标来源："+target.How)
	verdict := evaluateDeployedRelease(probeDeployedRelease(ctx, target.URL), sourceFieldSetExpectation())
	// The image timestamp is supporting evidence, not a second verdict: when the binary
	// predates the release block its compiled field set cannot be read, and the image age is
	// the only thing left to show that the deployment is older than the source.
	image := strings.TrimSpace(os.Getenv("SIGMARK_DEPLOY_IMAGE"))
	if image == "" {
		image = "sigmark-lan-api:latest"
	}
	if age := inspectImageAge(ctx, image); age.Skipped == "" {
		ageVerdict := evaluateImageAge(age)
		verdict.Detail = append(verdict.Detail, "附加证据（镜像时间）："+ageVerdict.Headline)
	} else {
		verdict.Detail = append(verdict.Detail, "附加证据（镜像时间）：跳过（"+age.Skipped+"）")
	}
	fmt.Fprint(out, verdict.String())
	if verdict.Passed {
		return 0
	}
	return 1
}
