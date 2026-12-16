<#
.SYNOPSIS
清理无法判断真值的报告：把「没有人工标注」的报告移进回收站（可恢复）。

.DESCRIPTION
判定链不读真值，但准确率与逐条判据的误报账**只统计有真值的报告**。
没有真值的报告既不能算抓到、也不能算误报，留着只会让分母虚高。

策略（唯一一条，写死在代码里，避免每次清理口算）：
  保留 = 有 report_truth 的报告 + 钉死的复现样本；其余全部进回收站。

为什么这里用 psql 取 ID 列表、而不是翻页 API：
  列表接口的游标是 (received_at, id) 复合值，在 PowerShell 里拼 URL 容易出错，
  而这条脚本动的是「哪几份留在库里」——取列表这一步必须比翻页逻辑更可靠。

安全：
  - 默认 dry-run，只打印会动哪些；
  - -Apply 才真的动；
  - 动之前先 pg_dump 备份（-SkipBackup 可跳过，但别跳）；
  - 全走 POST /reports/{id}/trash（带真值的会被 409 挡住，这里本来就不动它们）；
  - 恢复走 POST /reports/{id}/restore。

.EXAMPLE
.\cleanup_unlabelled.ps1                # 看看会清掉几份
.\cleanup_unlabelled.ps1 -Apply         # 真清，先自动备份
#>
[CmdletBinding()]
param(
  [switch]$Apply,
  [switch]$SkipBackup,
  [string]$Base = 'http://127.0.0.1:48272',
  [string]$Token = $env:SIGMARK_QA_TOKEN,
  [string]$Container = 'sigmark-lan-db-1',
  [string]$BackupDir = (Join-Path $PSScriptRoot '..\..\backend\var'),
  # 钉死的复现样本：不参与清理。e2e 依赖它验证「声明与实测矛盾 → suspicious」，
  # 清掉它不会让检查变红——它会变成一条 404，而 404 很容易被当成「样本没了很正常」。
  [string[]]$Pinned = @('e81b58de-cbc9-41ec-aba1-c577cec489bc')
)

$ErrorActionPreference = 'Stop'
$headers = @{ Authorization = "Bearer $Token"; 'X-SigMark-Admin' = '1' }

function Query-Ids([string]$sql) {
  $raw = docker exec $Container psql -U sigmark -d sigmark -t -A -c $sql
  return @($raw | ForEach-Object { $_.Trim() } | Where-Object { $_ -match '^[0-9a-f-]{36}$' })
}

# 1) 待清理 = 在库 - 有真值 - 钉死样本
$active = Query-Ids "select id from reports where trashed_at is null order by id"
$labelled = Query-Ids "select report_id from report_truth"
$keep = @{}
foreach ($id in $labelled) { if ($id) { $keep[$id] = $true } }
foreach ($id in $Pinned) { if ($id) { $keep[$id] = $true } }
$targets = @($active | Where-Object { -not $keep.ContainsKey($_) })

Write-Host ("在库 " + $active.Count + " 份；有真值 " + $labelled.Count + " 份；钉死样本 " + $Pinned.Count + " 份")
Write-Host ("待清理 " + $targets.Count + " 份")
if ($targets.Count -eq 0) { Write-Host '没有需要清理的。'; return }
if (-not $Apply) {
  Write-Host '（dry-run）加 -Apply 才真的清理。前 5 份示例：'
  $targets | Select-Object -First 5 | ForEach-Object { Write-Host ("  " + $_) }
  return
}

# 2) 备份（报告体 + 真值；基线表不参与清理，也就不进这份备份）
if (-not $SkipBackup) {
  $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
  $out = Join-Path $BackupDir ("reports-before-cleanup-" + $stamp + ".sql")
  docker exec $Container pg_dump -U sigmark -d sigmark --data-only --table=public.reports --table=public.report_truth -f /tmp/cleanup.sql | Out-Null
  docker cp ($Container + ":/tmp/cleanup.sql") $out | Out-Null
  Write-Host ("备份：" + $out)
}

# 3) 逐份进回收站（可恢复）
$ok = 0
foreach ($id in $targets) {
  try {
    Invoke-RestMethod -Uri ($Base + "/api/admin/reports/" + $id + "/trash") -Method Post -Headers $headers | Out-Null
    $ok++
  } catch {
    Write-Host ("失败：" + $id + " —— " + $_.ErrorDetails.Message)
  }
}
Write-Host ("已清理 " + $ok + " / " + $targets.Count + " 份。恢复：POST /api/admin/reports/<id>/restore")
