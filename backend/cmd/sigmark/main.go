package main

// 进程生命周期：这个文件只回答「怎么起来、怎么停、server 这个载体里有什么」。
//
// ## 为什么把它切成四个文件
//
// 这个包的主文件曾经是 740 行 / 19 个函数，其中 submit 一个函数就占 159 行，
// 而它同时装着五件不相关的事：路由表、上传路径、若干读接口、HTTP 外壳（headers /
// 限流 / 静态资源缓存与 gzip）、启动与关闭。后果不是「文件长」，是**读不出顺序**——
// 挑战值的客户端声明必须在判定之前被清掉（challenge_binding_test.go 的顺序守卫），
// 这件事原本要靠翻 159 行才看得见。
//
// 所以按「改它的人会是谁」切，不以行数为目标：
//
//	main.go            进程生命周期：main()、server 结构、listener、被豁免的那两条真值路由
//	main_routes.go     整张路由表 + HTTP 外壳（headers / 限流 / 静态缓存 / gzip）+ send/fail
//	main_submit.go     上传路径：submit 及其五个阶段函数
//	main_handlers.go   其余 HTTP 处理函数：健康检查与报告读取
//
// 不按长度切的好处：路由表整张在一个文件里，「这条挂在 /api/v1 还是 /api/admin」
// 可以一眼看完（挂错组的代价见 TestAttestationChallengeRouteIsAnonymous）。

import (
	"context"
	"embed"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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

// mountGroundTruthRoutes 挂「人工标注（真值）」那两条路由。
//
// ## 为什么这两行没有跟其它路由一起去 main_routes.go
//
// 判定链守卫 TestJudgmentPathNeverReadsGroundTruth（baseline_accuracy_test.go）用的是
// **按文件名的豁免表**：豁免键 `"main.go"`，理由写的是「路由注册：只出现表名字符串，
// 不读内容」。它认的是历史文件名，不是职责。把这两行搬进 main_routes.go 会让新文件名
// 不在豁免表里，于是「登记一条路径」被读成「判定链读了真值表」——假警报。
//
// 假警报的正确处置是修豁免表（把 key 从 "main.go" 改成 "main_routes.go"，或改成
// main*.go 一类），而豁免表在测试文件里，不在本次重构的写作用域内（只许动 main*.go）。
// 所以先让这两行从被豁免的那个文件名出发，把理由留在这里：
// **不要因为「main.go 应该只剩启动」再把它们搬走**——那会直接把这条守卫打红。
// 实测（2026-12-09，拆分当天）：把这两行放进 main_routes.go，守卫报
// `main_routes.go 里出现 "reportTruth"：判定链读到了基准表`；搬回 main.go 即绿。
func (s server) mountGroundTruthRoutes(admin chi.Router) {
	admin.Get("/reports/{id}/truth", s.reportTruthGetHandler)
	admin.Post("/reports/{id}/truth", s.reportTruthHandler)
}
