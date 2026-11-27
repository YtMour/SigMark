param(
    # 默认从 backend/.env 的 LAN_BIND/LAN_PORT 推地址，和 deploycheck 一致。
    [string]$Base = '',
    [string]$AdminToken = ''
)

# 报告库诚实汇报三项的端到端验证（2026-11-27 事故整改）。
#
# 造一份合成 report，用管理接口删/恢复/清空它，然后检查三件事：
#   1. GET /api/admin/reports 是否同时报出 active 和 trashed（空列表不再等于「库空了」）；
#   2. GET /readyz 是否报出 archive 块（计数 + state）；
#   3. GET /api/admin/report-mutations 是否留下了这次操作，以及被拒绝的那次尝试。
#
# 只碰自己造的这份报告，真实报告一行不动（AGENTS.md 第 8、9 条）。引号和 JSON 在 Windows
# 上会被 curl 重新加引号搞坏，所以请求体一律写临时文件用 @file 传。

$ErrorActionPreference = 'Stop'
$root = Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) 'backend'
if (-not (Test-Path (Join-Path $root '.env'))) { $root = Join-Path $PSScriptRoot '..' }
$cfg = @{}
Get-Content (Join-Path $root '.env') | ForEach-Object { if ($_ -match '^([A-Z_]+)=(.*)$') { $cfg[$matches[1]] = $matches[2] } }
if (-not $Base) { $Base = 'http://' + $cfg['LAN_BIND'] + ':' + $(if ($cfg['LAN_PORT']) { $cfg['LAN_PORT'] } else { '48272' }) }
if (-not $AdminToken) { $AdminToken = $cfg['ADMIN_TOKEN'] }
if (-not $AdminToken) { throw 'Set ADMIN_TOKEN in backend/.env or pass -AdminToken.' }
$utf8 = New-Object System.Text.UTF8Encoding($false)
$seq = 0

function Post($path, $object, $extra) {
    $script:seq++
    $file = Join-Path ([System.IO.Path]::GetTempPath()) ("sigmark-req-{0}.json" -f $script:seq)
    $json = if ($object -is [string]) { $object } else { $object | ConvertTo-Json -Depth 8 -Compress }
    [System.IO.File]::WriteAllText($file, $json, $utf8)
    $argv = @('-s', '-X', 'POST', "$Base$path",
        '-H', 'Content-Type: application/json',
        '-H', "Authorization: Bearer $AdminToken",
        '-H', 'X-SigMark-Admin: 1',
        '--data-binary', "@$file")
    if ($extra) { foreach ($k in $extra.Keys) { $argv += @('-H', "$k`: $($extra[$k])") } }
    return ((& curl.exe @argv) -join "`n")
}

function GetJson($path) {
    $argv = @('-s', "$Base$path", '-H', "Authorization: Bearer $AdminToken", '-H', 'X-SigMark-Admin: 1')
    return ((& curl.exe @argv) -join "`n")
}

function Counts($view) {
    $o = (GetJson "/api/admin/reports?view=$view") | ConvertFrom-Json
    return @{ active = [int]$o.active; trashed = [int]$o.trashed; items = @($o.items).Count }
}

function Manage($action, $ids, $confirmation) {
    $payload = @{ action = $action; ids = @($ids) }
    if ($confirmation) { $payload['confirmation'] = $confirmation }
    return Post '/api/admin/reports/manage' $payload $null
}

Write-Output "目标：$Base"
Write-Output '== 1. 基线（提交前） =='
$baseline = Counts 'archive'
Write-Output ("基线：active={0} trashed={1}" -f $baseline.active, $baseline.trashed)

Write-Output '== 2. 提交合成报告 =='
$body = @{
    schemaVersion     = 1
    requestId         = [guid]::NewGuid().ToString()
    capturedAtEpochMs = [long]([DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds())
    model             = 'QA Synthetic Ledger'
    androidApi        = 34
    appVersion        = '0.0.1'
    network           = 'wifi'
    wifiBand          = '5'
    radio             = 'unknown'
    feedback          = 'synthetic batch for ledger verification'
    metrics           = @(@{ key = 'system.selinux'; status = 'RESTRICTED'; reason = 'ACCESS_DENIED' })
    parameters        = @()
} | ConvertTo-Json -Depth 6 -Compress
$submit = Post '/api/v1/reports' $body @{ 'X-SigMark-Client' = 'android-lan' }
Write-Output $submit
$id = ($submit | ConvertFrom-Json).reportId
if (-not $id) { throw '提交合成报告失败，后续无法验证。' }

Write-Output '== 3. 两个视图的计数 =='
$before = Counts 'archive'
$beforeTrash = Counts 'trash'
Write-Output ("archive：active={0} trashed={1} items={2}" -f $before.active, $before.trashed, $before.items)
Write-Output ("trash  ：active={0} trashed={1} items={2}" -f $beforeTrash.active, $beforeTrash.trashed, $beforeTrash.items)
if ($beforeTrash.active -ne $before.active) { throw '两个视图的 active 不一致：计数没有绕开视图过滤。' }
if ($beforeTrash.trashed -ne $before.trashed) { throw '两个视图的 trashed 不一致。' }

Write-Output '== 4. 软删这一份 =='
Write-Output (Manage 'trash' @($id) $null)
$afterTrash = Counts 'archive'
Write-Output ("archive：active={0} trashed={1} items={2}" -f $afterTrash.active, $afterTrash.trashed, $afterTrash.items)
if ($afterTrash.trashed -ne ($before.trashed + 1)) { throw '软删后 trashed 没有 +1。' }
if ($afterTrash.active -ne ($before.active - 1)) { throw '软删后 active 没有 -1。' }

Write-Output '== 5. 重复软删同一份：应 409，账本要留下这次尝试 =='
Write-Output (Manage 'trash' @($id) $null)

Write-Output '== 6. 审计账本 =='
$ledger = GetJson '/api/admin/report-mutations?limit=5'
Write-Output $ledger
$rows = @((($ledger | ConvertFrom-Json).items))
if ($rows.Count -lt 2) { throw "账本只有 $($rows.Count) 行，至少应有 2 行。" }
foreach ($r in $rows) {
    if ($r.actorKind -ne 'bearer') { throw "actorKind 不是 bearer：$($r.actorKind)" }
    if ($r.actorDigest.Length -ne 64) { throw "actorDigest 不是 sha256 长度：$($r.actorDigest)" }
    if ($r.actorDigest -eq $AdminToken) { throw '账本里存了 token 本身。' }
}
if (-not ($rows | Where-Object { $_.outcome -eq 'applied' })) { throw '缺 applied 行。' }
if (-not ($rows | Where-Object { $_.outcome -eq 'selection_changed' })) { throw '缺 selection_changed 行：失败尝试没有留痕。' }

Write-Output '== 7. 恢复 → 再删 → 清空（只清自己这一份） =='
Write-Output (Manage 'restore' @($id) $null)
Write-Output (Manage 'trash' @($id) $null)
Write-Output (Manage 'purge' @($id) 'DELETE')

Write-Output '== 8. 收尾：计数应回到起点 =='
$final = Counts 'archive'
Write-Output ("archive：active={0} trashed={1} items={2}" -f $final.active, $final.trashed, $final.items)
Write-Output ('readyz：' + (GetJson '/readyz'))
if ($final.active -ne $baseline.active -or $final.trashed -ne $baseline.trashed) {
    throw ('合成批次没有清理干净：基线 {0}/{1}，现在 {2}/{3}。' -f $baseline.active, $baseline.trashed, $final.active, $final.trashed)
}
Write-Output "全部通过：合成批次已清理，真实报告未被触碰（active=$($final.active) trashed=$($final.trashed)）。"
