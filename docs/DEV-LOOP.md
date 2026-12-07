# 判定口径改动的验证回路（三种速度）

> 2026-12-08 实测。同一台机器、同一个库（75 份活跃报告）、同一批数据。
> 数字都是 `Measure-Command` 跑出来的，不是估计。

## 一张表

| 做法 | 一次闭环 | 验证的是什么 | 什么时候用 |
| --- | --- | --- | --- |
| 离线重放 `go test -run TestScoreReplayOffline` | **0.2s** | **判定链**（不碰服务、不碰网络） | 改判定规则时的第一道门 |
| 本地 dev 回路 `backend/scripts/dev-loop.ps1` | **2.4s** | 判定链 + 一个**真的连着库的服务** | 要证明「部署出去的样子就是这样」 |
| `docker compose up -d --build` + 逐条采集 | ~30s | 线上镜像本身 | 发版前最后一次 |

改造前那个 ~30s 是这么组成的（实测）：改一个 Go 文件后 compose 重建 **14.2s**、容器重建到 ready **~2s**、逐条取 75 份 `device-profile` **13.8s**。也就是说**每改一行判定等半分钟**——这个成本乘以改动次数，才是它真正贵的地方。

## 省下来的三处

1. **构建**：`GOOS=linux go build` 热构建 0.5–1.0s。compose 那一层每次都要重跑 `go mod download` 与 web 拷贝。
2. **启动**：一次性容器 1.9s。compose 要 recreate + healthcheck。
3. **采集**：`POST /api/admin/reports/score-snapshot` **0.18s** 拿 75 份。

## 第 3 条为什么必须是一条新端点

admin 路由自带 `rate.NewLimiter(6, 20)`（`main.go` 的 `admin.Use`）。逐条取 75 份是 13.8s；
**并发开 16 时 55 份直接 429**（实测）。所以「把并发调大」不是优化，是更快地撞上限。
瓶颈是**往返次数**，不是每条请求的耗时。判定本来就在服务端实时算（不落库），一次查询
读完 body 就能把整批算出来——这条端点只是把「N 次往返」变成「1 次」。

两条路径**逐字段等价**（75 份、value/band/coverage/decisive/deductions/gaps 全部 0 处不同，
实测 2026-12-08），由 `TestScoreSnapshotMatchesThePerReportPath` 与
`TestScoreSnapshotRequiresAdminIntent` 守着形状与挂载位置。

## 用法

```powershell
# 1) 离线重放：改判定后第一件事（不需要服务、不需要库）
cd backend
$env:SIGMARK_REPLAY_IN = 'D:\SigMark\backend\var\report-bodies.json'
$env:SIGMARK_REPLAY_OUT = 'D:\SigMark\backend\var\replay-now.json'
go test ./cmd/sigmark -run TestScoreReplayOffline
# 与上一份 replay-*.json 逐字段 diff

# 2) dev 回路：起一个连着真库的临时服务，并立刻与基线对账
powershell -NoProfile -ExecutionPolicy Bypass -File backend\scripts\dev-loop.ps1 `
    -Baseline backend\var\score-snap.json

# 3) 收工：删掉临时容器
powershell -NoProfile -ExecutionPolicy Bypass -File backend\scripts\dev-loop.ps1 -Down
```

## 两条纪律（吃过亏的）

- **采集之前先证明服务 ready，并记下指纹**。2026-12-07 重建镜像后第 4 秒开跑，读到 5 份
  「100/A、cov 0.81」的假结论——那一刻旧进程还在应答。`capture_scores.ps1` 现在先打
  `/readyz` 并把 `dictionaryVersion / profileVersion` 写进快照。
- **快照里 `band` 为空要记 `null`，不能记成看起来像「干净」的值**。`<no-band>` 那一栏就是
  给这个用的；出现它时脚本退出码是 2。

## dev 回路不替代部署

它跑的是 host 上临时起来的容器，只绑 `127.0.0.1`，用完即删；web 资源没有打进它的 embed
（用的是 `cmd/sigmark/web/index.html` 那个占位）。**线上镜像仍然只能由 docker compose 构建**，
这一条不能省。dev 回路只负责回答一个问题：这段判定改对了吗。
