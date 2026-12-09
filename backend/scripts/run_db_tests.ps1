# 用容器里的 Postgres 跑全部 DB 测试
#
# ## 为什么需要这个脚本
#
# 仓库里 23 处 DB 测试长期 `t.Skip("没有 SIGMARK_TEST_DATABASE_URL，跳过数据库部分")`。
# 于是 `cluster_store` / `rom_review` / 准确率端点这些**只在有库时才走**的分支，
# 一直只有「代码没变」的静态证据，没有运行期证据。
#
# 2026-12-10 之前我一直以为「本机没有 Postgres」。**那是错的**——
# `docker compose` 里就有 `db`（postgres:17-alpine），只是它没有把 5432 暴露到宿主机，
# 所以在宿主机上跑 `go test` 连不上，看起来像「没有库」。
#
# 正确做法：**在 compose 网络里跑 Go 测试**，DSN 指向服务名 `db`。
#
# ## 三条纪律
#
# 1. **绝不用生产库跑测试**：DB 测试会 `insert into reports / device_assets / baseline_devices`，
#    直接在 `sigmark` 库上跑就是往真实数据里塞 fixture。所以本脚本先建一个 `sigmark_test` 库，
#    把真实 schema（`pg_dump --schema-only`）灌进去，测试只碰这个库。
# 2. 跑完**不删**测试库（几千行 fixture 留着方便复跑），但可以随时 `-Reset` 重建。
# 3. 测试库与生产库同名结构，所以 schema 漂移会被测出来——这正是要的。
param(
    [switch]$Reset,
    [string]$Pattern = ".",
    [string]$Database = "sigmark_test",
    [string]$Container = "sigmark-lan-db-1",
    [string]$Network = "sigmark-lan_default",
    [string]$Password = "bc2f560ec51298b48ad14dc4b665433257644008f13a0412"
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
if (-not (Test-Path (Join-Path $repo "backend\go.mod"))) { throw "找不到仓库根（$repo）" }

Write-Host "== 1. 准备隔离测试库 $Database ==" -ForegroundColor Cyan
if ($Reset) {
    docker exec $Container psql -U sigmark -d postgres -c "drop database if exists $Database" | Out-Null
}
$exists = docker exec $Container psql -U sigmark -d postgres -t -A -c "select 1 from pg_database where datname='$Database'"
if ($exists -ne "1") {
    docker exec $Container psql -U sigmark -d postgres -c "create database $Database" | Out-Null
    Write-Host "  建库 $Database 并灌入生产 schema（只灌结构，不灌数据）"
    docker exec $Container sh -c "pg_dump -U sigmark -d sigmark --schema-only | psql -q -U sigmark -d $Database" | Out-Null
} else {
    Write-Host "  $Database 已存在（要重建加 -Reset）"
}
$tables = docker exec $Container psql -U sigmark -d $Database -t -A -c "select count(*) from information_schema.tables where table_schema='public'"
Write-Host "  表数量：$tables"

Write-Host "== 2. 在 compose 网络里跑测试 ==" -ForegroundColor Cyan
# 大括号不能省：PowerShell 会把 `$Database?sslmode` 当成一个变量名（`?` 在变量名里合法），
# 于是 DSN 会变成 `.../=disable`，连接时数据库名就成了 `=disable`。
$dsn = "postgres://sigmark:${Password}@db:5432/${Database}" + "?sslmode=disable"
Write-Host "  DSN 指向服务名 db（不是 localhost）——宿主机连不上 5432 是因为它没暴露"
# docker 会往 stderr 打 "go: downloading …"，而 $ErrorActionPreference='Stop' 会把
# 原生命令的 stderr 当成终止错误直接中断脚本——那样就看不到真正的测试结果了。
# 所以这一段临时放宽，改成看输出里有没有 FAIL / 有没有 ok。
# 先把输出落到文件再读：原生命令的 stderr 在 PowerShell 里会被包成 ErrorRecord，
# 直接在管道里 `2>&1` 再 Out-String 会丢格式（第一次写这个脚本就踩了）。
$previous = $ErrorActionPreference
$ErrorActionPreference = "Continue"
$log = Join-Path ([IO.Path]::GetTempPath()) "sigmark-db-tests.log"
docker run --rm --network $Network -v "${repo}:/sigmark" -w /sigmark/backend `
    -e "SIGMARK_TEST_DATABASE_URL=$dsn" golang:1.25 `
    go test ./cmd/sigmark -run $Pattern -count=1 *> $log
$ErrorActionPreference = $previous
$text = [IO.File]::ReadAllText($log)
$text -split "`n" | Where-Object { $_ -match '^(ok|FAIL|---)' } | ForEach-Object { Write-Host "  $_" }
if ($text -match '(?m)^FAIL' -or $text -notmatch '(?m)^ok') {
    throw "DB 测试失败（输出里没有 ok，或出现 FAIL）。注意：这些测试**不是幂等的**——" +
          "它们会往库里插 fixture，第二次跑可能因为「空库才对」的断言失败。用 -Reset 重跑。"
}

Write-Host "== 3. 完 ==" -ForegroundColor Green
Write-Host "  注意：容器里没有 python / docker CLI，所以扫描器与镜像年龄那几条仍会 SKIP，"
Write-Host "  那是环境限制，不是 DB 相关。"
