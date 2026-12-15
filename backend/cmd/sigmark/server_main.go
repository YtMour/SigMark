//go:build !js

// 起 server 的那个 main，从 main.go 搬过来并挂构建标签。
//
// ## 为什么单独一个文件
//
// 端上判定（verdict_wasm.go）用 js/wasm 编**同一个包**：js 构建里 main 由桥入口提供，
// 这个文件里起 server 的 main 必须让位——一个包只能有一个 main，而构建标签是唯一
// 不碰任何函数体的分法。标签只挂这一处与桥入口那一处；server 类型、路由、判定链
// 两边都编得过，所以都不带标签。
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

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