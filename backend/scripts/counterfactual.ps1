<#
.SYNOPSIS
反事实探针：改一个字段，看判定会怎样变（只读，不落库）。

.DESCRIPTION
回答「如果只改这一处，会不会被抓」——红队用它找最贵的判据，蓝队用它验证判据是否真的管用。

两侧都跑同一个 scoreReportDocument，所以任何一侧换算法，diff 立刻失效。

.EXAMPLE
.\counterfactual.ps1 -Report e5f42e59-... -Set "system.device=ovaltine"
.\counterfactual.ps1 -Report e5f42e59-... -Set "system.device=ovaltine","system.model=Pixel 6"
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)][string]$Report,
  [Parameter(Mandatory = $true)][string[]]$Set,
  [string]$Base = 'http://127.0.0.1:48272',
  [string]$Token = $env:SIGMARK_QA_TOKEN
)

$ErrorActionPreference = 'Stop'
$overrides = @()
foreach ($pair in $Set) {
  $split = $pair.IndexOf('=')
  if ($split -lt 1) { throw "格式应为 group.key=值，收到：$pair" }
  $overrides += @{ key = $pair.Substring(0, $split); value = $pair.Substring($split + 1) }
}
$body = @{ overrides = $overrides } | ConvertTo-Json -Depth 4 -Compress
try {
  $r = Invoke-RestMethod -Uri ($Base + '/api/admin/reports/' + $Report + '/counterfactual') `
    -Method Post -ContentType 'application/json' -Body $body `
    -Headers @{ Authorization = "Bearer $Token"; 'X-SigMark-Admin' = '1' }
} catch {
  $code = try { [int]$_.Exception.Response.StatusCode } catch { 'ERR' }
  Write-Host ("失败：HTTP " + $code + " — " + $_.ErrorDetails.Message)
  exit 1
}

Write-Host ("基准：" + $r.baseValue + "/" + $r.baseBand + "  →  试算：" + $r.trialValue + "/" + $r.trialBand + "  Δ" + $r.valueDelta)
Write-Host ("生效：" + ($r.applied -join ', '))
if ($r.ignored) { Write-Host ("忽略（报告里没有这些行）：" + ($r.ignored -join ', ')) }
if ($r.addedCodes) { Write-Host ("新增扣分：" + ($r.addedCodes -join ', ')) }
if ($r.removedCodes) { Write-Host ("撤掉扣分：" + ($r.removedCodes -join ', ')) }
if ($r.addedGaps) { Write-Host ("新增缺口：" + ($r.addedGaps -join ' | ')) }
if ($r.removedGaps) { Write-Host ("消失缺口：" + ($r.removedGaps -join ' | ')) }
Write-Host ("结论：" + $r.note)
