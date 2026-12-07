param(
    [string]$Port = "48273",
    [string]$Baseline = "",
    [string]$Out = "",
    [switch]$Down,
    [switch]$Quiet
)

# 本地迭代回路：改一行判定 → 3 秒后有一个连着**真库**的服务在跑，并已和基线对过账。
#
# ## 为什么不用 docker compose 重建
#
# `docker compose up -d --build api` 在改了一个 Go 文件后实测 14.2s（web 层有缓存），
# 再等容器重建到 ready 约 2s，之后逐条采集判定 13.8s —— 一次完整回路 **≈30 秒**。
# 这个脚本把它压到 **≈2.4 秒**（同一台机器、同一个库、同一批报告，实测 2026-12-08）。
#
# 省下的是三处：
#   1. 构建：`GOOS=linux go build` 热构建 0.5–1.0s；
#   2. 启动：一次性容器 1.9s；
#   3. 采集：`POST /api/admin/reports/score-snapshot` 一次拿 75 份 0.2s
#      （逐条 `/device-profile` 是 13.8s，而且并发一开就撞 admin 的 6 req/s 限流）。
#
# ## 它不替代什么
#
# 这不是部署：它跑的是 host 上临时起来的容器，只绑 127.0.0.1，用完即删（-Down）。
# 线上镜像仍然只能由 docker compose 构建（web 资源要打进 embed），这一条不能省。
# 它只负责回答「这段判定改对了吗」。
#
# ## 为什么容器而不是直接跑 host 二进制
#
# DB 只在内网可达：容器 IP 从 Windows 宿主机直连会在握手阶段拿到 unexpected EOF
# （实测，sslmode=disable/prefer/require 三种都试过）。放进同一个 docker network
# 后用服务名 `db` 就通了。

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

$container = 'sigmark-dev-api'
$exe = Join-Path $root 'backend\var\sigmark-linux'

# 原生命令的 stderr 在 Windows PowerShell 5.1 里会变成 ErrorRecord，而本脚本的
# $ErrorActionPreference 是 Stop —— 一句 "No such container" 就能把整个回路打断。
# 所以 docker 调用统一走这个包装：退出码自己判，输出自己收。
# （函数必须定义在第一次调用之前；-Down 分支提前 return，别把定义留在后面。）
function Invoke-Docker([string[]]$DockerArgs) {
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'SilentlyContinue'
    try {
        $output = & docker @DockerArgs 2>&1
        return @{ Code = $LASTEXITCODE; Output = (($output | Out-String).Trim()) }
    } finally { $ErrorActionPreference = $previous }
}

if ($Down) {
    Invoke-Docker @('rm', '-f', $container) | Out-Null
    Write-Host "stopped $container"
    exit 0
}

# ── 1. 环境（从 backend/.env 读，不写死密码）─────────────────────────────────
$env = @{}
$envFile = Join-Path $root 'backend\.env'
if (-not (Test-Path $envFile)) { throw '没有 backend\.env' }
foreach ($line in Get-Content $envFile) {
    $line = $line.Trim()
    if (-not $line -or $line.StartsWith('#') -or -not $line.Contains('=')) { continue }
    $k, $v = $line.Split('=', 2)
    $env[$k.Trim()] = $v.Trim()
}
foreach ($key in 'DB_PASSWORD', 'ADMIN_TOKEN') {
    if (-not $env[$key]) { throw "backend\.env 缺 $key" }
}
$batch = if ($env['LAN_BATCH']) { $env['LAN_BATCH'] } else { 'lan-direct' }
$dsn = "postgres://sigmark:$($env['DB_PASSWORD'])@db:5432/sigmark?sslmode=disable"

# ── 2. 构建（交叉编译到 linux，CGO 关掉才能进 alpine）─────────────────────────
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$build = [Diagnostics.Stopwatch]::StartNew()
Push-Location (Join-Path $root 'backend')
try {
    & go build -o $exe ./cmd/sigmark
    if ($LASTEXITCODE -ne 0) { throw 'go build 失败' }
} finally { Pop-Location; $env:GOOS = ''; $env:GOARCH = ''; $env:CGO_ENABLED = '' }
$build.Stop()

# ── 3. 起容器（上一次的先删掉，不留同名容器）────────────────────────────────
Invoke-Docker @('rm', '-f', $container) | Out-Null
$started = Invoke-Docker @('run', '-d', '--name', $container, '--network', 'sigmark-lan_default',
    '-p', "127.0.0.1:${Port}:8080",
    '-e', "DATABASE_URL=$dsn", '-e', "ADMIN_TOKEN=$($env['ADMIN_TOKEN'])", '-e', "LAN_BATCH=$batch",
    '-v', "${exe}:/sigmark:ro", 'alpine:3.22', '/sigmark')
if ($started.Code -ne 0) { throw "容器起不来：$($started.Output)" }

# ── 4. 等 ready（不是等端口开——端口开了但库没连上一样不能判）────────────────
$base = "http://127.0.0.1:$Port"
$ready = $null
for ($i = 0; $i -lt 120; $i++) {
    try {
        $ready = Invoke-RestMethod -Uri "$base/readyz" -Headers @{ Authorization = "Bearer $($env['ADMIN_TOKEN'])" } -TimeoutSec 2
        if ($ready.status -eq 'ready') { break }
    } catch { }
    Start-Sleep -Milliseconds 100
}
if (-not $ready -or $ready.status -ne 'ready') {
    (Invoke-Docker @('logs', $container, '--tail', '20')).Output -split "`n" | ForEach-Object { Write-Host "  $_" }
    throw "dev server 没 ready（$base）"
}

if (-not $Quiet) {
    Write-Host ("dev server ready on {0}  (build {1:n1}s)  fieldSet={2} dictionary={3}" -f
        $base, $build.Elapsed.TotalSeconds, $ready.fieldSet, $ready.dictionaryVersion)
}

# ── 5. 可选：立刻采一份快照并与基线比对 ─────────────────────────────────────
if ($Baseline) {
    if (-not $Out) { $Out = Join-Path $root 'backend\var\score-dev.json' }
    # 直接调用脚本（同一个 powershell 进程内的子作用域），不另起进程：
    # 起一个进程本身就要 0.5–0.6 秒，而这个回路的全部价值就在于「快」。
    & (Join-Path $root 'backend\scripts\capture_scores.ps1') -Base $base -Out $Out
    if (-not $?) { throw '采集失败' }

    $before = Get-Content $Baseline -Raw | ConvertFrom-Json
    $after = Get-Content $Out -Raw | ConvertFrom-Json
    $index = @{}
    foreach ($row in $before.reports) { $index[$row.id] = $row }
    $changed = @()
    foreach ($row in $after.reports) {
        $old = $index[$row.id]
        if ($null -eq $old) { $changed += "NEW $($row.id)"; continue }
        $fields = @()
        foreach ($field in 'value', 'band', 'coverage', 'decisive', 'deductions') {
            $a = if ($old.$field -is [array]) { ($old.$field -join ',') } else { [string]$old.$field }
            $b = if ($row.$field -is [array]) { ($row.$field -join ',') } else { [string]$row.$field }
            if ($a -ne $b) { $fields += "$field $a->$b" }
        }
        $ga = (@($old.gaps) -join '|'); $gb = (@($row.gaps) -join '|')
        if ($ga -ne $gb) {
            $added = @($row.gaps | Where-Object { $ga -notlike "*$_*" })
            $removed = @($old.gaps | Where-Object { $gb -notlike "*$_*" })
            $fields += "+$($added.Count) gap / -$($removed.Count) gap"
        }
        if ($fields.Count -gt 0) {
            $changed += ("{0} [{1}] {2}" -f $row.id.Substring(0, 8), $row.band, ($fields -join '; '))
        }
    }
    Write-Host ("baseline diff: {0} of {1} changed" -f $changed.Count, @($after.reports).Count)
    $changed | Select-Object -First 20 | ForEach-Object { Write-Host "  $_" }
}