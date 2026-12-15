// 端上判定（verdict_wasm.go）用 js/wasm 编同一个包：js 构建里 main 由桥入口提供，
// server_main.go 里起 server 的 main 挂 `!js` 标签让位。标签只挂那两处——
// server 类型、路由、判定链两边都编得过，所以都不带标签。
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
//	main.go            server 结构 + 被豁免的那两条真值路由（main() 在 server_main.go）
//	main_routes.go     整张路由表 + HTTP 外壳（headers / 限流 / 静态缓存 / gzip）+ send/fail
//	main_submit.go     上传路径：submit 及其五个阶段函数
//	main_handlers.go   其余 HTTP 处理函数：健康检查与报告读取
//
// 不按长度切的好处：路由表整张在一个文件里，「这条挂在 /api/v1 还是 /api/admin」
// 可以一眼看完（挂错组的代价见 TestAttestationChallengeRouteIsAnonymous）。

import (
	"embed"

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
