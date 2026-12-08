package main

import (
	"compress/gzip"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"
)

//go:embed web schema.sql
var assets embed.FS

type server struct {
	db            *pgxpool.Pool
	token         string
	readerToken   string
	batch         string
	secureCookies bool
	builds        *buildCenter
}

func main() {
	// `sigmark romcheck` reads one local report and needs neither a database nor a token,
	// so it is dispatched before the environment is validated. See rom_diagnose.go.
	if len(os.Args) > 1 && os.Args[1] == "romdiff" {
		os.Exit(runROMDiff(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	// `sigmark evidence-verify` 离线校验证据包：不连库、不需要令牌。
	if len(os.Args) > 1 && os.Args[1] == "evidence-verify" {
		os.Exit(runEvidenceVerify(os.Args[2:], os.Stdout, os.Stderr))
	}
	// `sigmark evidence-log-verify` 离线校验收录证明 + 树头签名：同样不连库、不需要令牌。
	if len(os.Args) > 1 && os.Args[1] == "evidence-log-verify" {
		os.Exit(runEvidenceLogVerify(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "romcheck" {
		os.Exit(runROMCheck(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	// `sigmark deploycheck` answers "is the running image built from this checkout?" and
	// must work without a database or an admin token, so it is dispatched before the
	// environment is validated. See fieldset_release_deploy.go.
	if len(os.Args) > 1 && os.Args[1] == "deploycheck" {
		os.Exit(runDeployCheck(context.Background(), os.Stdout))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	token, batch := os.Getenv("ADMIN_TOKEN"), os.Getenv("LAN_BATCH")
	readerToken := os.Getenv("REPOSITORY_READ_TOKEN")
	if strings.TrimSpace(token) != token || token == "" || strings.ContainsAny(token, "\r\n\t ") || !batchPattern.MatchString(batch) {
		log.Fatal("configure ADMIN_TOKEN and a valid LAN_BATCH")
	}
	if readerToken != "" && (len(readerToken) < 24 || readerToken == token || strings.TrimSpace(readerToken) != readerToken || strings.ContainsAny(readerToken, "\r\n\t ")) {
		log.Fatal("REPOSITORY_READ_TOKEN must be a distinct token of at least 24 characters")
	}
	db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	schema, _ := assets.ReadFile("schema.sql")
	_, err = db.Exec(startup, string(schema))
	cancel()
	if err != nil {
		log.Fatal("database schema initialization failed")
	}
	s := server{db: db, token: token, readerToken: readerToken, batch: batch, secureCookies: os.Getenv("COOKIE_SECURE") == "true",
		builds: &buildCenter{root: os.Getenv("BUILD_DATA"), catalog: os.Getenv("BUILD_CATALOG")}}
	// 兜底扫一次「簇表有没有落后于库」，覆盖上传之外的入口（恢复回收站、撤销合并、改归属）。
	s.startClusterGuard()
	// 监听地址默认 :8080（生产镜像不设这个变量，行为与以前完全一致）。
	//
	// 它存在的唯一理由是本地迭代：改一行判定要验证时，重建镜像要两三分钟（web 那一层
	// 要 npm ci + vite），而 `go build` + 直接连库跑只要几秒。本机上 8080 常被别的服务
	// 占着，所以给一个可换的端口。见 backend/scripts/dev-loop.ps1。
	addr := strings.TrimSpace(os.Getenv("LISTEN_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	srv := listener(addr, s.routes())
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Print("LAN listener stopped")
			stop()
		}
	}()
	log.Print("SigMark LAN pilot ready")
	<-ctx.Done()
	shutdown, finish := context.WithTimeout(context.Background(), 5*time.Second)
	defer finish()
	_ = srv.Shutdown(shutdown)
}

func listener(addr string, h http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
}

func send(w http.ResponseWriter, code int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, code int, key string) {
	send(w, code, map[string]string{"error": key})
}

// staticCache 给前端产物加缓存策略。
//
// 之前所有响应（包括静态资源）都被 headers 中间件设成 no-store：于是每次刷新页面都要
// 重新下载 vendor(222 KB) + index(190 KB) + 各页 chunk，这些文件名里本来就带内容哈希，
// 却一次都不许缓存。这是首屏最贵的一笔开销，而且和第二轮分包的目标正好相反。
//
//   - /assets/* ：文件名带哈希，可以 immutable 缓存一年；
//   - 其它（index.html、图标等）：每次校验（no-cache），否则升级后用户拿不到新外壳。
func staticCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

// compressStatic 给静态文本资源加 gzip。
//
// 之前所有产物都是裸传：vendor 222 KB、index 190 KB，加起来 412 KB 一个字节不减。
// Vite 报的 gzip 数字（69 KB + 68 KB）只是「压缩后会多大」，服务端根本没那么做。
// LAN 上 412 KB 也就几十毫秒，但在手机上、弱网、或远程接入时，它就是「切页慢」的主因之一。
//
// 只压 JS / CSS / HTML：图片已经是压缩格式，再压是白烧 CPU。
// 不压 304 / 非 200：空响应体套一层 gzip 会变成 20 字节的垃圾，反而让浏览器困惑。
var gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

type gzipResponse struct {
	http.ResponseWriter
	writer *gzip.Writer
}

func (g *gzipResponse) WriteHeader(code int) {
	if code == http.StatusOK {
		header := g.Header()
		// Content-Length 是**未压缩**长度，留着会让浏览器截断或挂起。
		header.Del("Content-Length")
		header.Set("Content-Encoding", "gzip")
		header.Add("Vary", "Accept-Encoding")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponse) Write(p []byte) (int, error) { return g.writer.Write(p) }

func compressStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		path := r.URL.Path
		asset := strings.HasPrefix(path, "/assets/") &&
			(strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".css"))
		if !asset && path != "/" && !strings.HasSuffix(path, ".html") {
			next.ServeHTTP(w, r)
			return
		}
		writer := gzipWriters.Get().(*gzip.Writer)
		writer.Reset(w)
		defer func() {
			_ = writer.Close()
			writer.Reset(io.Discard)
			gzipWriters.Put(writer)
		}()
		next.ServeHTTP(&gzipResponse{ResponseWriter: w, writer: writer}, r)
	})
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func limit(l *rate.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.Allow() {
				w.Header().Set("Retry-After", "2")
				fail(w, 429, "rate_limited")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s server) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(headers)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { send(w, 200, map[string]string{"status": "ok"}) })
	r.Get("/readyz", s.ready)
	r.Get("/downloads/sigmark.apk", s.downloadAPK)
	r.Head("/downloads/sigmark.apk", s.downloadAPK)
	r.Get("/api/downloads/current", s.downloadInfo)
	r.Route("/api", func(api chi.Router) {
		api.Post("/v1/reports", limit(rate.NewLimiter(2, 8))(http.HandlerFunc(s.submit)).ServeHTTP)
		// 证明挑战值：服务端下发、一次性、10 分钟寿命。
		// 挂在 /api/v1 根下而不是 /api/admin 下——领它的是采集 App，手里只有报告接口的匿名额度。
		// 挂在管理端会让 App 永远 401、退回本地随机数，于是「闭包接好了但真机永远 self-issued」。
		s.mountAttestationChallengeRoutes(api)
		api.Route("/admin", func(admin chi.Router) {
			admin.Use(limit(rate.NewLimiter(6, 20)))
			admin.With(limit(rate.NewLimiter(1, 5))).Post("/login", s.login)
			admin.Group(func(read chi.Router) {
				read.Use(s.requireRepositoryRead)
				read.Get("/reports", s.reports)
				read.Get("/report-count", s.reportCount)
				read.Get("/report-facets", s.reportFacets)
				read.Get("/field-dictionary", s.fieldDictionary)
				read.Get("/repository-stats", s.repositoryStats)
				read.Get("/identity-summary", s.identitySummary)
				read.Get("/regression-baselines", s.listBaselines)
				read.Get("/device-assets", s.deviceAssets)
				read.Get("/device-assets/{id}/dossier", s.deviceDossier)
				read.Get("/device-clusters", s.listDeviceClusters)
				read.Get("/model-expectations", s.listModelExpectations)
				read.Get("/field-coverage", s.fieldCoverage)
				read.Get("/reports/{id}", s.reportDetail)
				read.Get("/reports/{id}/device-profile", s.deviceProfile)
				read.Get("/reports/{id}/evidence-package", s.reportEvidencePackage)
				read.Get("/assets/{id}/drift", s.assetDrift)
				read.Get("/core-families", s.coreFamilies)
				read.Get("/reports/{id}/compare", s.compareReports)
				// ROM 复核：给智能体读的比对结论（结论 + 逐通道证据 + 上一版差异）。
				// GET 用已入库报告，POST 用请求体里的报告（不必先上传）。
				read.Get("/reports/{id}/rom-review", s.reportROMReview)
				read.Post("/rom-review", s.postROMReview)
				read.Get("/evidence-key", s.evidenceKey)
				// 资产身份：一把安装键底下到底是一台机器还是几台。
				// 只读、不改归属——换主板同样会让核集变，自动强拆会把「同一台机器的漂移」误判成「两台机器」。
				s.mountAssetIdentityRoutes(read)
				// 透明日志：只追加、seq 不复用、叶子加盐；checkpoint 用同一把 Ed25519 签。
				// local 档不对外发布任何东西，公开只需把 checkpoint 打到只读端点。
				s.mountEvidenceLogRoutes(read)
				// ROM 产物哈希绑定：按声明的产物聚合报告，抓「同一产物不同 build 身份」的矛盾。
				s.mountRomArtifactRoutes(read)
				// 对抗看板 + 台账 + 盲测集：红蓝双向攻坚共用的一块记分板。
				s.mountAdversaryRoutes(read)
				// 诚实基准：误报率的**分母**。没有它，「把诚实机器判成可疑」的概率
				// 无法估计，也无法发现回归。只读；基准表的写入走单独录入路径。
				read.Get("/baseline/accuracy", s.baselineAccuracyHandler)
				// 盲测集准确率：混淆矩阵。真值在 report_truth，判定实时算。
				// 判定链不读这张表（TestJudgmentPathNeverReadsGroundTruth 守着）。
				read.Get("/adversary/accuracy", s.accuracyHandler)
				read.Get("/reports/{id}/lab", s.labReport)
				read.Get("/summary", s.summary)
			})
			admin.Group(func(admin chi.Router) {
				admin.Use(s.requireAdmin)
				admin.Get("/session", func(w http.ResponseWriter, _ *http.Request) { send(w, 200, map[string]bool{"ok": true}) })
				admin.Post("/logout", s.logout)
				admin.Get("/settings", s.getSettings)
				admin.Put("/settings", s.putSettings)
				admin.Get("/builds", s.buildIndex)
				admin.Get("/release-signer", s.releaseSigner)
				admin.Get("/builds/{id}/apk", s.downloadBuild)
				admin.Post("/builds", s.requestBuild)
				admin.Post("/builds/{id}/publish", s.publishBuild)
				admin.Post("/regression-baselines", s.createBaseline)
				admin.Delete("/regression-baselines/{id}", s.deleteBaseline)
				admin.Post("/device-assets/assign", s.assignDeviceAsset)
				admin.Get("/device-assets/merge-preview", s.previewAssetMerge)
				admin.Get("/device-assets/merges", s.listAssetMerges)
				admin.Post("/device-assets/merge", s.mergeDeviceAsset)
				admin.Post("/device-assets/merges/{id}/undo", s.undoAssetMerge)
				admin.Post("/reports/export", s.exportReports)
				// 横切快照：一次问 75 份报告的判定。见 score_snapshot.go 顶部为什么需要它。
				// 挂在 admin（写）组是因为它读全库，且 POST 要求 X-SigMark-Admin，
				// 不是一个能被跨站表单触发的只读面。
				admin.Post("/reports/score-snapshot", s.scoreSnapshotHandler)
				admin.Get("/reports/{id}/truth", s.reportTruthGetHandler)
				admin.Get("/device-assets/codec-family", s.codecFamilyHandler)
				admin.Post("/reports/{id}/truth", s.reportTruthHandler)
				admin.Post("/reports/{id}/counterfactual", s.counterfactualHandler)
				admin.Post("/reports/{id}/counterfactual/rank", s.counterfactualRankHandler)
				admin.Post("/reports/{id}/blindspot", s.blindspotHandler)
				admin.Post("/reports/{id}/trash", s.reportTrashHandler)
				admin.Post("/reports/{id}/restore", s.reportRestoreHandler)
				admin.Post("/reports/manage", s.manageReports)
				admin.Get("/report-mutations", s.listReportMutations)
				admin.Post("/device-clusters/rebuild", s.rebuildDeviceClusters)
				admin.Put("/reports/{id}/identity-review", s.saveIdentityReview)
			})
		})
	})
	web, _ := fs.Sub(assets, "web")
	r.Handle("/*", staticCache(compressStatic(http.FileServer(http.FS(web)))))
	return r
}

func (s server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		fail(w, 503, "not_ready")
		return
	}
	// The release block is what makes a stale image visible. A container can be Up while
	// its binary was compiled before the field set moved; only a value baked into the
	// binary can tell that apart, so the field set this build was compiled with is
	// reported here rather than derived at runtime. This is the existing health probe —
	// no new endpoint — and the numbers are the same ones the 400 `field_set_ahead`
	// reply already returns to a client that sends the app marker.
	//
	// The archive block answers a different question the same probe was silently answering
	// "yes" to: does this deployment still have data? On 2026-11-27 the library went from 61
	// active reports to 0 in one statement and /readyz kept saying `ready`, because readiness
	// only ever asked whether the database answered. The counts make that collapse visible
	// without turning an empty archive into an unhealthy container — a fresh deployment is
	// legitimately empty, and failing readiness there would block the first capture.
	payload := readyzReleasePayload()
	payload["archive"] = s.archiveBlock(ctx)
	send(w, 200, payload)
}

// archiveBlock is the archive's shape for /readyz, with its own timeout so a slow count cannot
// make the health probe hang. A failure is reported as `unknown` rather than omitted: an absent
// key reads as "this build predates the check", which is a different fact.
func (s server) archiveBlock(ctx context.Context) archiveHealth {
	countCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	health, err := s.readArchiveHealth(countCtx)
	if err != nil {
		log.Print("archive health unavailable")
		return archiveHealth{State: archiveUnknown}
	}
	return health
}

func (s server) submit(w http.ResponseWriter, r *http.Request) {
	// This is a protocol marker, not authentication. No admin secrets are used by the APK.
	if r.Header.Get("X-SigMark-Client") != "android-lan" || r.Header.Get("Origin") != "" {
		fail(w, 403, "lan_app_required")
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(w, 415, "json_required")
		return
	}
	var report Report
	if err := decodeStrict(http.MaxBytesReader(w, r.Body, 128<<10), &report); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			fail(w, 413, "report_too_large")
		} else {
			// 解码失败的原因要写日志：invalid_report 这个码把「未知字段」「类型不符」
			// 「尾部多余数据」压成同一个词，不给线索等于让排查靠猜。
			log.Printf("submit decode rejected: %v", err)
			fail(w, 400, "invalid_report")
		}
		return
	}
	// A report written by a newer app than this server is the one 400 the operator can fix
	// without touching the phone. Saying so explicitly costs one branch and saves the
	// misleading "please update the app and capture again" advice, which sends the operator
	// to redo a capture that will fail identically until the server is rebuilt.
	if report.SchemaVersion == 4 && report.FieldSetVersion > latestFieldSet {
		send(w, 400, map[string]any{
			"error":          "field_set_ahead",
			"serverFieldSet": latestFieldSet,
			"reportFieldSet": report.FieldSetVersion,
		})
		return
	}
	if !report.valid() {
		// 摘要一行 + **第一个不合法的字段名**。只打字段名（group.key）与状态，不打值：
		// 值可能含用户数据，而定位问题根本不需要它。
		//
		// 为什么加这一个名字：没有它的时候，一条 `invalid_report` 只给出计数，
		// 排查只能靠猜字段集、猜锚点、猜 key 冲突，猜了十几轮都不是原因——
		// 加一个新字段后上传被拒，第一件事永远是「是哪一条不合法」。
		log.Printf("submit report rejected: schema=%d fieldSet=%d params=%d metrics=%d firstInvalid=%s",
			report.SchemaVersion, report.FieldSetVersion, len(report.Parameters), len(report.Metrics),
			firstInvalidParameter(report))
		fail(w, 400, "invalid_report")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	// 客户端无权声明绑定强度，先把上传里的这一项清掉。
	//
	// 不清会怎样：客户端不发 attestationChallenge，却带上
	// `"challengeBinding":"server-issued"`，就凭空把一条自生成链标成服务端下发——
	// 那正是这个字段要防的事，而 DisallowUnknownFields 拦不住它（它是结构体里的已知字段）。
	// 服务端唯一有权写这个值，所以解码后无条件重置，只认下面判定的结果。
	report.ChallengeBinding = ""
	config, err := s.readSettings(ctx)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	if !config.UploadsEnabled {
		fail(w, 503, "uploads_paused")
		return
	}
	key := r.Header.Get("X-SigMark-Asset-Key")
	if key != "" && (report.SchemaVersion != 4 || !requestPattern.MatchString(key)) {
		fail(w, 400, "invalid_asset_key")
		return
	}
	// 挑战值：只有一种情况需要拒——**同一个挑战值被用来提交另一份报告**。
	//
	// 判据的演变，两步都是被真实上传打回来的：
	//
	//  1. 第一版把「服务端没发过」也判成 400，结果所有真实上传全部失败——
	//     App 的挑战值是 UUID.randomUUID() 自己生成的。绑定强度不足不是合法性不足。
	//  2. 第二版只拒「重放」和「过期」，结果**离线采集全废**：挑战值 10 分钟寿命，
	//     采完先存在本机、过一会儿再上传，就必然过期；而一次网络抖动后的重试，
	//     挑战值已经被第一次请求消费掉了，重试同样被判重放。
	//     这两个都不是攻击，是产品本来就承诺的行为（本地采集、上传可选）。
	//
	// 现在的判据：
	//
	//   - 过期   → 收，绑定强度记 expired。链里的挑战值仍然等于我们发过的那个，
	//             所以「这条链是我们发的挑战值签的」依然成立；失去的只是「在 10 分钟内」。
	//   - 重放   → 先查这份报告是不是已经在库里。
	//             在 → 这是客户端重试，交给 storeReport 做幂等（内容相同返回原 id，
	//                  内容不同返回 409），不能因为「重试」而丢掉一次真实采集。
	//             不在 → 同一个挑战值去签了另一份报告，这才是真重放，拒。
	//   - 自生成  → 收，绑定强度记 self-issued。
	if challenge, present := attestationChallengeOf(report.Parameters); present {
		source, reason := s.classifyAttestationChallenge(ctx, challenge)
		switch source {
		case challengeReplayed:
			// 先分清「客户端重试」与「真重放」。
			//
			// 关键：重试必须在这里就返回原回执，**不能**继续走到 storeReport。
			// 因为 challengeBinding 已经从第一次的 server-issued 变成 replayed，
			// 正文跟着变了，storeReport 的幂等比较会判成「同 id 不同内容」并回 409。
			// 现场就是「网络抖一下 → 重试 → 409，但报告其实早就在库里了」。
			if id, linked, found := s.existingReceipt(ctx, config.Batch, report.RequestID); found {
				log.Printf("attestation challenge already consumed by this report, returning its receipt: %s", report.RequestID)
				send(w, 201, map[string]any{"reportId": id, "batch": config.Batch, "assetLinked": linked})
				return
			}
			log.Printf("attestation challenge rejected (%s): %s", source, reason)
			send(w, 400, map[string]any{
				"error":  "attestation_challenge_invalid",
				"reason": reason,
				"next":   "同一个挑战值只能签一份报告。重新领取 GET /api/v1/attestation/challenge 后重采。",
			})
			return
		case challengeExpired:
			// 离线采集的正常结果，不是攻击。降级标注，不拒收。
			log.Printf("attestation challenge expired, accepting with reduced binding: %s", reason)
		case challengeSelfIssued:
			log.Printf("attestation challenge is self-issued: %s", reason)
		}
		// 绑定强度随报告一起落库，而不是只写日志：
		// 读报告的人应该能直接看到「这条证据是自生成、过期还是服务端下发」，
		// 而不是翻服务器日志才知道 ATTESTED 打了个折。
		report.ChallengeBinding = source
	}

	id, linked, err := s.storeReport(ctx, config.Batch, report, key)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 409, "request_id_conflict")
		return
	}
	if err != nil {
		log.Print("report write failed")
		fail(w, 503, "storage_unavailable")
		return
	}
	// 新报告进库 → 让派生数据跟上。这一步不阻塞响应，失败只记日志（见 cluster_auto.go）。
	s.nudgeClusters("ingest")
	send(w, 201, map[string]any{"reportId": id, "batch": config.Batch, "assetLinked": linked})
}

type storedReport struct {
	ID             string          `json:"id"`
	Batch          string          `json:"batch"`
	Received       time.Time       `json:"receivedAt"`
	Report         Report          `json:"report"`
	TrashedAt      *time.Time      `json:"trashedAt,omitempty"`
	AssetID        *string         `json:"assetId,omitempty"`
	IdentityReview json.RawMessage `json:"identityReview,omitempty"`
}

type reportIndexRow struct {
	ID        string          `json:"id"`
	Batch     string          `json:"batch"`
	Received  time.Time       `json:"receivedAt"`
	Report    json.RawMessage `json:"report"`
	TrashedAt *time.Time      `json:"trashedAt,omitempty"`
}

func (s server) reportDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !requestPattern.MatchString(id) {
		fail(w, 400, "invalid_report_id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var p storedReport
	err := s.db.QueryRow(ctx, `SELECT id,batch,received_at,body,trashed_at,CASE WHEN $2 THEN asset_id END FROM reports WHERE id=$1`,
		id, r.URL.Query().Get("include") == "asset").Scan(&p.ID, &p.Batch, &p.Received, &p.Report, &p.TrashedAt, &p.AssetID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "report_not_found")
		return
	}
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	if r.URL.Query().Get("include") == "asset" && p.TrashedAt == nil {
		evidence, err := s.getIdentityReview(ctx, id)
		if err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		if string(evidence) != "null" {
			p.IdentityReview = evidence
		}
	}
	send(w, 200, p)
}

func reportFilters(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	b := r.URL.Query().Get("batch")
	if b != "" && !batchPattern.MatchString(b) {
		fail(w, 400, "invalid_batch")
		return "", "", false
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !textValid(q, 80) {
		fail(w, 400, "invalid_query")
		return "", "", false
	}
	return b, q, true
}

const archivePredicate = `($1='' OR batch=$1) AND (CASE
 WHEN $2='' THEN true
 WHEN $2='asset:unassigned' THEN asset_id IS NULL
 WHEN left($2,6)='asset:' THEN asset_id::text=substr($2,7)
 ELSE strpos(lower(concat_ws(' ', id::text, batch, body->>'model', body->>'appVersion', body->>'network',
   body->>'androidApi', (SELECT string_agg(p->>'value', ' ') FROM jsonb_array_elements(
     coalesce(body->'parameters','[]'::jsonb)) p
     WHERE p->>'group'='system' AND p->>'key' IN ('brand','device','release','patch','romHint','buildId'))
 )), lower($2))>0 END)`

func (s server) reports(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	cursor := r.URL.Query().Get("before")
	at, id, err := parseCursor(cursor)
	if err != nil {
		fail(w, 400, "invalid_cursor")
		return
	}
	pageSize, ok := pageLimit(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(ctx, `SELECT id,batch,received_at,jsonb_build_object(
	  'model',body->'model','androidApi',body->'androidApi','network',body->'network',
	  'brand',nullif(brand,'~missing'),'android',nullif(android,'~missing'),'device',nullif(device,'~missing'),'assetId',asset_id,
	  'capturedAtEpochMs',body->'capturedAtEpochMs',
	  'buildId',jsonb_path_query_first(body,'$.parameters[*] ? (@.group == "system" && @.key == "buildId" && @.status == "AVAILABLE").value'),
	  'romHint',jsonb_path_query_first(body,'$.parameters[*] ? (@.group == "system" && @.key == "romHint" && @.status == "AVAILABLE").value'),
	  'appVersion',body->'appVersion','schemaVersion',body->'schemaVersion',
	  'collectorVersion',body->'collectorVersion','fieldSetVersion',body->'fieldSetVersion',
	  -- 挑战值来源。列表里也要带：读报告的人第一眼在列表上判断「这条 ATTESTED 值不值钱」，
	  -- 只放在详情里等于让人先点开才知道。旧报告没有这个键，jsonb_build_object 会给 null。
	  'challengeBinding',body->'challengeBinding'),trashed_at
	  FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+`
	  AND (trashed_at IS NOT NULL)=$8
	  AND ($9::timestamptz IS NULL OR (received_at,id)<($9::timestamptz,$10::uuid))
	  ORDER BY received_at DESC,id DESC LIMIT $11`, append(args, trash, at, id, pageSize+1)...)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	defer rows.Close()
	out := make([]reportIndexRow, 0, pageSize+1)
	for rows.Next() {
		var item reportIndexRow
		if rows.Scan(&item.ID, &item.Batch, &item.Received, &item.Report, &item.TrashedAt) != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
		out = append(out, item)
	}
	if rows.Err() != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	next := ""
	if len(out) > pageSize {
		out = out[:pageSize]
		next = makeCursor(out[pageSize-1].Received, out[pageSize-1].ID)
	}
	// `items` answers "what is on this page"; these two answer "what else exists in the same
	// scope". They are not decoration: an empty `items` used to be the only thing a caller
	// got, and on 2026-11-27 that was indistinguishable from a library with 80 hidden rows.
	// Counting over the same facets but *without* the view filter is what makes the pair
	// meaningful — `active` and `trashed` always describe the same universe the page came from.
	//
	// A failed count is a 503 rather than a list with the numbers quietly missing: silently
	// omitting `trashed` would reproduce the original defect one layer up.
	visibility, err := s.readReportVisibility(ctx, args)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	// "第 X–Y / 共 N" needs a position, and a keyset cursor does not carry one. Counting the
	// rows the cursor already skipped is the only honest way to produce it: the alternative —
	// a page number multiplied by the page size — silently lies whenever a report arrives or
	// is trashed between two page loads, which is exactly what happens on a live collector.
	//
	// The comparison is `>=`, not `>`: the cursor *is* the last row of the previous page, so
	// the number of rows before this page is "everything at or before it". Measured on
	// 2026-11-28: with `>` the second page of a 49-row library reported 第 20–39 instead of
	// 第 21–40 — off by one, because the cursor row itself was never counted.
	offset := 0
	if at != nil {
		if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports `+reportDimensions+` WHERE `+
			archivePredicate+archiveFacets+`
		  AND (trashed_at IS NOT NULL)=$8
		  AND (received_at,id)>=($9::timestamptz,$10::uuid)`, append(args, trash, at, id)...).
			Scan(&offset); err != nil {
			fail(w, 503, "storage_unavailable")
			return
		}
	}
	total := visibility.Active
	if trash {
		total = visibility.Trashed
	}
	start, end := 0, 0
	if len(out) > 0 {
		start, end = offset+1, offset+len(out)
	}
	send(w, 200, map[string]any{"items": out, "nextCursor": next,
		"active": visibility.Active, "trashed": visibility.Trashed,
		"pageSize": pageSize, "offset": offset, "total": total,
		"rangeStart": start, "rangeEnd": end})
}

func (s server) summary(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var result json.RawMessage
	err := s.db.QueryRow(ctx, `WITH filtered AS (
	  SELECT body FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+` AND (trashed_at IS NOT NULL)=$8
	), metrics AS (
	  SELECT field
	  FROM filtered CROSS JOIN LATERAL jsonb_array_elements(body->'metrics') field
	  WHERE body->>'schemaVersion' = '1'
	  UNION ALL
	  SELECT jsonb_build_object('key',(p->>'group')||'.'||(p->>'key'),'status',p->>'status')
	  FROM filtered CROSS JOIN LATERAL jsonb_array_elements(body->'parameters') p
	  WHERE body->>'schemaVersion' IN ('2', '3', '4')
	),
	status AS (SELECT field->>'status' AS key, count(*) AS n FROM metrics GROUP BY 1),
	network AS (SELECT body->>'network' AS key,count(*) AS n FROM filtered GROUP BY 1),
	by_field AS (SELECT field->>'key' AS key,count(*) AS observed,count(*) FILTER (WHERE field->>'status'='RESTRICTED') AS restricted FROM metrics GROUP BY 1)
	SELECT jsonb_build_object('total',(SELECT count(*) FROM filtered),
	'status',coalesce((SELECT jsonb_object_agg(key,n) FROM status),'{}'),
	'network',coalesce((SELECT jsonb_object_agg(key,n) FROM network),'{}'),
	'fields',coalesce((SELECT jsonb_agg(to_jsonb(by_field) ORDER BY restricted DESC,key) FROM by_field),'[]'))`, append(args, trash)...).Scan(&result)
	if err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, result)
}

func (s server) reportCount(w http.ResponseWriter, r *http.Request) {
	args, ok := reportScope(w, r)
	if !ok {
		return
	}
	trash, ok := trashFilter(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var total int64
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports `+reportDimensions+` WHERE `+archivePredicate+archiveFacets+
		` AND (trashed_at IS NOT NULL)=$8`, append(args, trash)...).Scan(&total); err != nil {
		fail(w, 503, "storage_unavailable")
		return
	}
	send(w, 200, map[string]int64{"total": total})
}
