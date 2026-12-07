param(
    [string]$Base = "http://192.168.1.114:48272",
    [string]$Out = "",
    [string]$Token = "",
    [string[]]$Ids = @(),
    [int]$Concurrency = 16,
    [switch]$PerReport
)

# 采集全部活跃报告的判定，写成一份可比对的快照。
#
# ## 快路径：一条请求
#
# 服务端有 `POST /api/admin/reports/score-snapshot`（一次给 N 份报告的判定）。75 份
# 报告走它是 **0.2 秒**量级——判定本来就在服务端实时算，一次查询就能全算出来。
#
# ## 为什么以前是 13.8 秒（慢路径留着，别删）
#
# 逐条 `/device-profile` 是 13.8 秒，而 admin 路由自带 `rate.NewLimiter(6, 20)` 限流：
# 并发开 16 时 75 份里有 55 份直接 429（实测 2026-12-08）。所以**不要**把并发调大，
# 那不会更快，只会更快地拿到 429。慢路径只在服务端还是旧版本（没有快照端点）时用，
# 它按 6 req/s 的节奏跑，恰好不会撞上限。
#
# ## 为什么不干脆用离线重放
#
# 离线重放（go test -run TestScoreReplayOffline）从归档 body 直接算，0.2 秒，但它验证的
# 是**判定链**，不是**线上服务**。要证明「部署出去的那一份真的这样判」，只能问服务本身。

$ErrorActionPreference = 'Stop'

if (-not $Token) {
    $envFile = Join-Path (Split-Path -Parent $PSScriptRoot) '.env'
    if (Test-Path $envFile) {
        foreach ($line in Get-Content $envFile) {
            $line = $line.Trim()
            if ($line -match '^ADMIN_TOKEN=(.+)$') { $Token = $matches[1].Trim() }
        }
    }
}
if (-not $Token) { throw '没有 ADMIN_TOKEN：传 -Token，或在 backend/.env 里填' }
if (-not $Out) { $Out = Join-Path (Split-Path -Parent $PSScriptRoot) 'var\score-capture.json' }

$headers = @{ Authorization = "Bearer $Token" }

# `powershell -File script.ps1 -Ids a,b` 在 -File 模式下不会把逗号拆成数组，`$Ids` 会变成
# 一个元素 "a,b"，然后被服务端当作非法 id 拒掉。这里自己拆一次，两种传法都对。
$Ids = @($Ids | ForEach-Object { $_ -split ',' } | ForEach-Object { $_.Trim() } | Where-Object { $_ })

# ── 0. 先确认服务真的 ready，并记下指纹 ─────────────────────────────────────
# 教训（2026-12-07）：容器刚重建时旧进程还在应答，采到的是一份"看起来干净"的旧结论。
# 任何 A/B 对照都必须先证明"读的是哪一版 + 服务确实 ready"。
$ready = $null
for ($i = 0; $i -lt 30; $i++) {
    try {
        $ready = Invoke-RestMethod -Uri "$Base/readyz" -Headers $headers -TimeoutSec 3
        if ($ready.status -eq 'ready') { break }
    } catch { }
    Start-Sleep -Milliseconds 500
}
if (-not $ready -or $ready.status -ne 'ready') { throw "服务没有 ready：$Base" }
Write-Host ("ready: fieldSet={0} dictionary={1} profile={2}" -f $ready.fieldSet, $ready.dictionaryVersion, $ready.profileVersion)

$clock = [Diagnostics.Stopwatch]::StartNew()
$rows = $null
$mode = ''

# ── 1. 快路径：一次请求拿全部 ────────────────────────────────────────────────
if (-not $PerReport) {
    $body = if ($Ids.Count -gt 0) { @{ ids = @($Ids) } | ConvertTo-Json -Compress } else { '{"all":true}' }
    try {
        $snapshot = Invoke-RestMethod -Method Post -Uri "$Base/api/admin/reports/score-snapshot" `
            -Headers ($headers + @{ 'X-SigMark-Admin' = '1' }) -ContentType 'application/json' `
            -Body $body -TimeoutSec 60
        $rows = @($snapshot.reports)
        $mode = 'snapshot'
    } catch {
        $code = 0
        try { $code = [int]$_.Exception.Response.StatusCode } catch { }
        if ($code -ne 404 -and $code -ne 405) { throw }
        Write-Host '服务端没有 score-snapshot 端点（旧版本）→ 退回逐条采集（会慢 60 倍）'
    }
}

# ── 2. 慢路径：逐条（按 6 req/s 的限流节奏，不并发）──────────────────────────
if ($null -eq $rows) {
    $ids = $Ids
    if ($ids.Count -eq 0) {
        $cursor = ''
        while ($true) {
            $url = "$Base/api/admin/reports?limit=100"
            if ($cursor) { $url += "&cursor=$cursor" }
            $page = Invoke-RestMethod -Uri $url -Headers $headers -TimeoutSec 10
            if (-not $page.items -or $page.items.Count -eq 0) { break }
            foreach ($item in $page.items) { $ids += $item.id }
            if (-not $page.nextCursor) { break }
            $cursor = $page.nextCursor
        }
    }
    $ids = $ids | Select-Object -Unique
    $rows = @()
    foreach ($id in $ids) {
        $profile = Invoke-RestMethod -Uri "$Base/api/admin/reports/$id/device-profile" -Headers $headers -TimeoutSec 10
        $s = $profile.score
        $deductions = @(); foreach ($axis in $s.axes) { foreach ($d in $axis.deductions) { $deductions += "$($d.code):$($d.points)" } }
        $gaps = @(); foreach ($gap in $s.undetermined) { $gaps += "$($gap.axis):$($gap.reason):$((($gap.keys) -join ','))" }
        $rows += [pscustomobject]@{
            id = $id; value = $s.value; band = $s.band; coverage = $s.coverage; decisive = $s.decisive
            deductions = (($deductions | Sort-Object) -join ','); gaps = @($gaps | Sort-Object)
        }
        Start-Sleep -Milliseconds 170   # 6 req/s
    }
    $mode = 'per-report'
}
$clock.Stop()

# ── 3. 折成快照 ──────────────────────────────────────────────────────────────
$noband = 0
$normalized = foreach ($row in $rows) {
    if ($null -eq $row.band -or [string]::IsNullOrEmpty([string]$row.band)) {
        # band 为空说明这份报告没有被真正判过。记 null，而不是记一个看起来像"干净"的值。
        $noband++
        [pscustomobject]@{ id = $row.id; value = $null; band = $null; coverage = $null
            decisive = $null; deductions = '<no-band>'; gaps = @() }
        continue
    }
    [pscustomobject]@{
        id         = $row.id
        value      = $row.value
        band       = $row.band
        coverage   = $row.coverage
        decisive   = $row.decisive
        deductions = if ($row.deductions -is [array]) { (($row.deductions | Sort-Object) -join ',') } else { [string]$row.deductions }
        gaps       = @($row.gaps | Sort-Object)
    }
}

$payload = [pscustomobject]@{
    capturedAt        = (Get-Date).ToString('o')
    base              = $Base
    mode              = $mode
    fieldSet          = $ready.fieldSet
    dictionaryVersion = $ready.dictionaryVersion
    profileVersion    = $ready.profileVersion
    fetchSeconds      = [Math]::Round($clock.Elapsed.TotalSeconds, 2)
    reports           = @($normalized)
}
$payload | ConvertTo-Json -Depth 5 | Set-Content -Path $Out -Encoding UTF8
Write-Host ("captured {0} reports via {1} in {2:n1}s (no-band: {3}) -> {4}" -f
    @($normalized).Count, $mode, $clock.Elapsed.TotalSeconds, $noband, $Out)
if ($noband -gt 0) { exit 2 }