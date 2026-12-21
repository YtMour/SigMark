package main

// HTTP 外壳 + 整张路由表。
//
// ## 为什么路由表必须整张在一个文件里
//
// 这一层最贵的错不是 500，是**挂错组**：把采集 App 要用的端点挂进 admin.Group，App 手里
// 只有报告接口的匿名额度，于是它永远 401、然后静默降级——代码通、单测绿、真机永远降级。
// 那种错只能靠「一眼看完这张表」和挂载位置测试（TestAttestationChallengeRouteIsAnonymous）
// 抓。表被拆散到多个文件时，「谁挂在哪一组」就需要跨文件拼，检查成本一涨，检查就没了。
//
// 所以这里放：路由表本身 + 中间件（headers / 限流 / 静态资源缓存与 gzip）+ 响应编码
// （send / fail）。它们共同构成「请求怎么进来、响应怎么出去」，与业务处理无关。
//
// 唯一没在这里注册的是两条真值路由：它们留在 main.go 的 mountGroundTruthRoutes，
// 原因写在那个函数上（按文件名的守卫豁免，不是设计偏好）。

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
)

// send / fail 放在这里而不是散在各个处理函数文件里：所有 handler 的响应只有这两种形状，
// 「错误体永远是 {"error": "<code>"}」是 App 分诊的依据，只能有一处实现。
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

// routes 是整张路由表。**路径与挂载组就是契约**：
// 匿名组（/api/v1 根下）放采集 App 要用的东西，admin 读组要读令牌，admin 写组要求
// X-SigMark-Admin。改挂载组不会让任何单测变红，只会让真机永远降级，所以：
// 动这里的任何一行，先问「谁会调它、手里有什么凭据」。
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
				// 盲测集准确率：混淆矩阵。人工标注的真值在库里单独一张表，判定实时算。
				// 判定链不读那张表（TestJudgmentPathNeverReadsGroundTruth 守着）。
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
				admin.Post("/device-assets/relabel", s.relabelDeviceAsset)
				admin.Get("/device-assets/merge-preview", s.previewAssetMerge)
				admin.Get("/device-assets/merges", s.listAssetMerges)
				admin.Post("/device-assets/merge", s.mergeDeviceAsset)
				admin.Post("/device-assets/merges/{id}/undo", s.undoAssetMerge)
				admin.Post("/reports/export", s.exportReports)
				// 横切快照：一次问 75 份报告的判定。见 score_snapshot.go 顶部为什么需要它。
				// 挂在 admin（写）组是因为它读全库，且 POST 要求 X-SigMark-Admin，
				// 不是一个能被跨站表单触发的只读面。
				admin.Post("/reports/score-snapshot", s.scoreSnapshotHandler)
				// 真值（人工标注）那两条从这里挂：为什么不在这个文件里，见
				// main.go 的 mountGroundTruthRoutes。
				s.mountGroundTruthRoutes(admin)
				admin.Get("/device-assets/codec-family", s.codecFamilyHandler)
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
