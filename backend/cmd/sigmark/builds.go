package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

type buildCenter struct {
	root, catalog string
	mu            sync.Mutex
}
type buildVersion struct {
	Name           string `json:"name"`
	Commit         string `json:"commit"`
	Profiles       bool   `json:"profiles,omitempty"`
	Version        string `json:"version,omitempty"`
	SnapshotSHA256 string `json:"snapshotSha256,omitempty"`
}
type buildProfile struct {
	Label       string `json:"label,omitempty"`
	Version     string `json:"version,omitempty"`
	VersionCode int64  `json:"versionCode,omitempty"`
	Checks      bool   `json:"checks,omitempty"`
}

func (p buildProfile) valid() bool {
	return textValid(p.Label, 60) && strings.TrimSpace(p.Label) == p.Label &&
		((p.Version == "" && p.VersionCode == 0) || (versionPattern.MatchString(p.Version) && p.VersionCode > 0 && p.VersionCode <= 2_100_000_000))
}

type buildJob struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Commit       string        `json:"commit"`
	State        string        `json:"state"`
	CreatedAt    time.Time     `json:"createdAt"`
	Message      string        `json:"message,omitempty"`
	Version      string        `json:"version,omitempty"`
	VersionCode  int64         `json:"versionCode,omitempty"`
	Origin       string        `json:"origin,omitempty"`
	SHA256       string        `json:"sha256,omitempty"`
	Size         int64         `json:"size,omitempty"`
	Profile      *buildProfile `json:"profile,omitempty"`
	SignerSHA256 string        `json:"signerSha256,omitempty"`
}

var buildID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var commitID = regexp.MustCompile(`^[a-f0-9]{40}$`)
var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

const maxAPK int64 = 128 << 20

func (c *buildCenter) open() (*os.Root, error) {
	if c == nil || c.root == "" {
		return nil, os.ErrNotExist
	}
	return os.OpenRoot(c.root)
}
func readJSON[T any](root *os.Root, path string) (out T, err error) {
	file, err := root.Open(path)
	if err != nil {
		return out, err
	}
	defer file.Close()
	err = decodeStrict(io.LimitReader(file, 128<<10), &out)
	return out, err
}

// fileRead 是一次 JSON 文件读取的三种结果。
//
// **这三态必须分开**：构建中心里 current.json / worker-heartbeat.json 读失败时，
// 旧代码把错误吞成零值，于是看板显示「没有已发布版本」/「worker 离线」——
// 两句我们并不知道的话。reader 会照着它去查发布流程/查进程，而真相可能只是文件坏了。
type fileRead int

const (
	fileReadOK fileRead = iota
	// fileReadMissing：文件不存在。这是「真的没有这一项」，不是错误。
	fileReadMissing
	// fileReadFailed：文件在，但打不开或读不懂。这是「未知」。
	fileReadFailed
)

// readJSONState 与 readJSON 的区别只有一个：它把「不存在」与「读不了」分开。
// 判据用 errors.Is(err, os.ErrNotExist)——与 release_signer.go 对 current.json 的既有口径一致。
func readJSONState[T any](root *os.Root, path string) (T, fileRead) {
	var out T
	file, err := root.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, fileReadMissing
		}
		return out, fileReadFailed
	}
	defer file.Close()
	if err := decodeStrict(io.LimitReader(file, 128<<10), &out); err != nil {
		return out, fileReadFailed
	}
	return out, fileReadOK
}
func writeJSON(root *os.Root, path string, value any) error {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmp := path + "." + hex.EncodeToString(nonce[:]) + ".tmp"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	err = json.NewEncoder(f).Encode(value)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, path)
}
func (c *buildCenter) versions() ([]buildVersion, fileRead) {
	out := []buildVersion{}
	if c == nil || c.catalog == "" {
		return out, fileReadMissing
	}
	f, err := os.Open(c.catalog)
	if errors.Is(err, os.ErrNotExist) {
		// catalog 不存在 = 还没导入过任何版本。这不是错误。
		return out, fileReadMissing
	}
	if err != nil {
		return out, fileReadFailed
	}
	defer f.Close()
	var records []buildVersion
	if decodeStrict(io.LimitReader(f, 64<<10), &records) != nil {
		// 文件在、但读不懂：这是「不知道有哪些已批准版本」，不是「一个都没有」。
		return out, fileReadFailed
	}
	seen := map[string]bool{}
	for _, v := range records {
		if v.SnapshotSHA256 != "" && (!sha256Pattern.MatchString(v.SnapshotSHA256) || !strings.HasPrefix(v.SnapshotSHA256, v.Commit)) {
			continue
		}
		if commitID.MatchString(v.Commit) && v.Name != "" && textValid(v.Name, 80) && !seen[v.Commit] {
			out = append(out, v)
			seen[v.Commit] = true
		}
	}
	return out, fileReadOK
}

// listBuilds 读出全部构建任务。
//
// 第二个返回值是「job.json 读不懂的目录数」：旧代码把这类目录悄悄跳过，
// 于是「一个构建任务读坏了」在界面上等于「这个任务从来不存在」。它不能失败整个
// 列表（一份坏文件不该放大成一次故障），但也不能无声无息地少一条。
func listBuilds(root *os.Root) ([]buildJob, int, error) {
	d, err := root.Open("jobs")
	if errors.Is(err, os.ErrNotExist) {
		return []buildJob{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, 0, err
	}
	jobs := []buildJob{}
	unreadable := 0
	for _, e := range entries {
		if !e.IsDir() || !buildID.MatchString(e.Name()) {
			continue
		}
		job, err := readJSON[buildJob](root, "jobs/"+e.Name()+"/job.json")
		if err == nil && job.ID == e.Name() {
			jobs = append(jobs, job)
			continue
		}
		unreadable++
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].CreatedAt.After(jobs[j].CreatedAt) })
	return jobs, unreadable, nil
}

// 发布状态与 worker 状态的对外取值。三态是这条修复的核心：
//
//	publishedStatus: reported（读到并指向一个构建）/ absent（真的没发布过）/ unknown（读不到）
//	workerStatus:    reported（心跳读到）/ absent（从未写过心跳）/ unknown（心跳读不到）
//
// 「读不到」不再折成 false / 空串：workerOnline 在 unknown 时发 null，publishedId 靠
// publishedStatus 与「真的没有」分开。
const (
	buildStateReported = "reported"
	buildStateAbsent   = "absent"
	buildStateUnknown  = "unknown"
)

// publishedStatusOf 把 current.json 的读取结果翻译成三态。
//
// 「文件读到了、但内容不是一个构建 id」也是 unknown：那说明这个文件坏了，
// 我们不知道当前发布的是谁——不能把它说成「没有已发布版本」。
func publishedStatusOf(id string, state fileRead) string {
	switch state {
	case fileReadOK:
		if buildID.MatchString(id) {
			return buildStateReported
		}
		return buildStateUnknown
	case fileReadMissing:
		return buildStateAbsent
	default:
		return buildStateUnknown
	}
}

// workerStateOf 把心跳的读取结果翻译成（状态, workerOnline）。
//
// workerOnline 用 *bool：unknown 时必须是 null。false 会被读成「worker 离线」——
// 而「离线」是一个需要证据的结论（心跳读到了、只是旧了）。没有心跳文件是另一件事
// （worker 从没启动过），也单独成一态。
func workerStateOf(heartbeat time.Time, state fileRead, now time.Time) (string, *bool) {
	switch state {
	case fileReadMissing:
		offline := false
		return buildStateAbsent, &offline
	case fileReadOK:
		// 下界 -5s 是给时钟偏差留的余量：心跳时间戳略晚于本机时间不算「未来」。
		age := now.Sub(heartbeat)
		online := age > -5*time.Second && age < workerOnlineWindow
		return buildStateReported, &online
	default:
		return buildStateUnknown, nil
	}
}

// workerOnlineWindow 是「心跳还热」的窗口。抽成常量而不是散在表达式里：
// 它是「在线/离线」这条断言的阈值，改它等于改结论。
const workerOnlineWindow = 15 * time.Second

// buildIndexNote 是「有哪几项没读到」时给运维的一句话。全部正常时为空。
func buildIndexNote(published, worker, versions string) string {
	var unknown []string
	if published == buildStateUnknown {
		unknown = append(unknown, "当前发布记录（current.json）")
	}
	if worker == buildStateUnknown {
		unknown = append(unknown, "worker 心跳（worker-heartbeat.json）")
	}
	if versions == buildStateUnknown {
		unknown = append(unknown, "已批准版本清单（versions.json）")
	}
	if len(unknown) == 0 {
		return ""
	}
	return "这些状态这次读不到，显示为「未知」而不是「没有」：" + strings.Join(unknown, "、") +
		"。先查构建目录的权限与文件内容，再判断有没有发布/worker 在不在线。"
}
func (s server) buildIndex(w http.ResponseWriter, r *http.Request) {
	root, err := s.builds.open()
	if errors.Is(err, os.ErrNotExist) {
		// 构建中心没配置/没建目录：那是「没有构建中心」，不是「读失败」。
		// 这里的空列表是事实，所以 publishedStatus=absent、workerStatus=absent。
		offline := false
		send(w, 200, map[string]any{
			"versions": []buildVersion{}, "jobs": []buildJob{},
			"publishedId": "", "publishedStatus": buildStateAbsent,
			"workerOnline": &offline, "workerStatus": buildStateAbsent,
			"versionsStatus": buildStateAbsent, "jobsUnreadable": 0,
			"note": "",
		})
		return
	}
	if err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	defer root.Close()
	jobs, jobsUnreadable, err := listBuilds(root)
	if err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	versions, versionsState := s.builds.versions()
	publishedID, publishedRead := readJSONState[string](root, "current.json")
	heartbeat, heartbeatRead := readJSONState[time.Time](root, "worker-heartbeat.json")

	publishedStatus := publishedStatusOf(publishedID, publishedRead)
	workerStatus, workerOnline := workerStateOf(heartbeat, heartbeatRead, time.Now())
	versionsStatus := buildStateOf(versionsState)
	// publishedId 只在真的指向一个构建时给；读不懂的 current.json 不该把垃圾当成 id 发出去。
	if publishedStatus != buildStateReported {
		publishedID = ""
	}
	send(w, 200, map[string]any{
		"versions": versions, "jobs": jobs, "jobsUnreadable": jobsUnreadable,
		"publishedId": publishedID, "publishedStatus": publishedStatus,
		"workerOnline": workerOnline, "workerStatus": workerStatus,
		"versionsStatus": versionsStatus,
		"note":           buildIndexNote(publishedStatus, workerStatus, versionsStatus),
	})
}

// buildStateOf 把 fileRead 翻成对外状态。fileReadOK → reported，其余一一对应。
func buildStateOf(state fileRead) string {
	switch state {
	case fileReadOK:
		return buildStateReported
	case fileReadMissing:
		return buildStateAbsent
	default:
		return buildStateUnknown
	}
}
func (s server) requestBuild(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Commit  string        `json:"commit"`
		Profile *buildProfile `json:"profile"`
	}
	if decodeStrict(http.MaxBytesReader(w, r.Body, 1024), &req) != nil || !commitID.MatchString(req.Commit) {
		fail(w, 400, "invalid_version")
		return
	}
	var chosen buildVersion
	approved, versionsState := s.builds.versions()
	if versionsState == fileReadFailed {
		// 「清单读不到」不是「这个提交没被审批」。旧写法在这里回 403 version_not_approved，
		// 运维会去查审批流程，永远查不到毛病——真正坏的是文件。
		fail(w, 503, "build_store_unavailable")
		return
	}
	for _, v := range approved {
		if v.Commit == req.Commit {
			chosen = v
			break
		}
	}
	if chosen.Commit == "" {
		fail(w, 403, "version_not_approved")
		return
	}
	if req.Profile != nil && (!req.Profile.valid() || (req.Profile.Version != "" && !chosen.Profiles)) {
		fail(w, 400, "invalid_build_profile")
		return
	}
	root, err := s.builds.open()
	if err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	defer root.Close()
	s.builds.mu.Lock()
	defer s.builds.mu.Unlock()
	jobs, _, err := listBuilds(root)
	if err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	for _, job := range jobs {
		if job.State == "queued" || job.State == "running" {
			fail(w, 409, "build_already_queued")
			return
		}
	}
	var rid [16]byte
	if _, err := rand.Read(rid[:]); err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	job := buildJob{ID: hex.EncodeToString(rid[:]), Commit: chosen.Commit, Name: chosen.Name, State: "queued", CreatedAt: time.Now().UTC(), Profile: req.Profile}
	dir := "jobs/" + job.ID
	if root.MkdirAll(dir, 0755) != nil || writeJSON(root, dir+"/job.json", job) != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	send(w, 202, job)
}
func openAPK(root *os.Root, id string) (*os.File, buildJob, error) {
	if !buildID.MatchString(id) {
		return nil, buildJob{}, os.ErrNotExist
	}
	dir := "jobs/" + id
	job, err := readJSON[buildJob](root, dir+"/job.json")
	if err != nil || job.ID != id || job.State != "succeeded" || job.Size < 1 || job.Size > maxAPK || len(job.SHA256) != 64 {
		return nil, job, os.ErrNotExist
	}
	f, err := root.Open(dir + "/sigmark.apk")
	if err != nil {
		return nil, job, err
	}
	file, err := f.Stat()
	if err != nil || !file.Mode().IsRegular() || file.Size() != job.Size {
		f.Close()
		return nil, job, os.ErrNotExist
	}
	return f, job, nil
}
func (s server) publishBuild(w http.ResponseWriter, r *http.Request) {
	root, err := s.builds.open()
	if err != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	defer root.Close()
	s.builds.mu.Lock()
	defer s.builds.mu.Unlock()
	id := chi.URLParam(r, "id")
	f, job, err := openAPK(root, id)
	if err != nil {
		fail(w, 404, "artifact_not_found")
		return
	}
	defer f.Close()
	// 发布前的两道闸门（版本必须更新、签名不许换）都依赖「当前发布的是谁」。
	// 读不到它时不能当作「没有发布过」继续——那样闸门会被整段跳过，
	// 一次文件损坏就变成一次可以降级/换签名的发布。
	currentID, currentState := readJSONState[string](root, "current.json")
	if currentState == fileReadOK && !buildID.MatchString(currentID) {
		// current.json 在，但内容不是一个构建 id：这是「读不懂」，不是「没有发布过」。
		currentState = fileReadFailed
	}
	switch currentState {
	case fileReadFailed:
		log.Printf("publish refused: current.json unreadable")
		fail(w, 503, "build_store_unavailable")
		return
	case fileReadMissing:
		// 第一次发布：没有前一个版本，闸门本来就不适用。
	default:
		if currentID != id {
			old, oldState := readJSONState[buildJob](root, "jobs/"+currentID+"/job.json")
			if oldState == fileReadFailed || (oldState == fileReadOK && old.ID != currentID) {
				log.Printf("publish refused: current job %s unreadable", currentID)
				fail(w, 503, "build_store_unavailable")
				return
			}
			if oldState == fileReadMissing {
				// current.json 指向一个不存在的任务：仓库已经不一致。这里放行（否则永远无法用
				// 一次新发布把状态修回来），但把「版本闸门这次没跑」留在日志里。
				log.Printf("publish warning: current job %s missing, version gate skipped", currentID)
			}
			if oldState == fileReadOK {
				if old.VersionCode > 0 && job.VersionCode <= old.VersionCode {
					fail(w, 409, "publish_version_not_newer")
					return
				}
				if old.SignerSHA256 != "" && old.SignerSHA256 != job.SignerSHA256 {
					fail(w, 409, "publish_signer_changed")
					return
				}
				if retainPublished(root, old) != nil {
					fail(w, 503, "build_store_unavailable")
					return
				}
			}
		}
	}
	sum := sha256.New()
	if _, e := io.Copy(sum, io.LimitReader(f, maxAPK+1)); e != nil || hex.EncodeToString(sum.Sum(nil)) != job.SHA256 {
		fail(w, 409, "artifact_checksum_mismatch")
		return
	}
	if writeJSON(root, "current.json", id) != nil {
		fail(w, 503, "build_store_unavailable")
		return
	}
	send(w, 200, job)
}
func (s server) currentAPK() (*os.File, buildJob, error) {
	root, err := s.builds.open()
	if err != nil {
		return nil, buildJob{}, err
	}
	defer root.Close()
	id, err := readJSON[string](root, "current.json")
	if err != nil {
		return nil, buildJob{}, err
	}
	return openAPK(root, id)
}

// failDownloadUnavailable 让「没有已发布 APK」（404）与「读不到发布记录」（503）分开。
//
// 旧写法把所有失败都回 404 no_published_apk：App 的「检查更新」会把一次存储故障
// 读成「你已是最新」，而且没有任何可重试的信号。这和看板上的「没有已发布版本」
// 是同一个错误的两张脸。
func failDownloadUnavailable(w http.ResponseWriter, err error) {
	if errors.Is(err, os.ErrNotExist) {
		fail(w, 404, "no_published_apk")
		return
	}
	fail(w, 503, "build_store_unavailable")
}

func (s server) downloadInfo(w http.ResponseWriter, r *http.Request) {
	f, job, err := s.currentAPK()
	if err != nil {
		failDownloadUnavailable(w, err)
		return
	}
	f.Close()
	send(w, 200, map[string]any{"version": job.Version, "versionCode": job.VersionCode, "size": job.Size, "sha256": job.SHA256, "origin": job.Origin, "signerSha256": job.SignerSHA256})
}
func (s server) downloadAPK(w http.ResponseWriter, r *http.Request) {
	f, job, err := s.currentAPK()
	if err != nil {
		failDownloadUnavailable(w, err)
		return
	}
	defer f.Close()
	if expected := r.URL.Query().Get("sha256"); expected != "" && expected != job.SHA256 {
		fail(w, 409, "release_changed")
		return
	}
	serveAPK(w, r, f, job)
}

func (s server) downloadBuild(w http.ResponseWriter, r *http.Request) {
	root, err := s.builds.open()
	if err != nil {
		fail(w, 404, "artifact_not_found")
		return
	}
	defer root.Close()
	f, job, err := openAPK(root, chi.URLParam(r, "id"))
	if err != nil {
		fail(w, 404, "artifact_not_found")
		return
	}
	defer f.Close()
	serveAPK(w, r, f, job)
}

func serveAPK(w http.ResponseWriter, r *http.Request, f *os.File, job buildJob) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="SigMark-LAN.apk"`)
	w.Header().Set("ETag", `"`+job.SHA256+`"`)
	http.ServeContent(w, r, "SigMark-LAN.apk", job.CreatedAt, f)
}
