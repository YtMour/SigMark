<#
.SYNOPSIS
全库盲区扫描：哪些字段改了没人发现（判据的公共盲区）。

.DESCRIPTION
对库里每份报告跑一次 blindspot 扫描，汇总每个字段「沉默 / 被探」的次数。
沉默率高且样本足够的字段，就是该补判据的地方。

注意：沉默 ≠ 无害。它只说明现在没有判据在看这个字段（或两侧都判不出来）。
.EXAMPLE
.\blindspot_sweep.ps1
#>
[CmdletBinding()]
param(
  [string]$Base = 'http://127.0.0.1:48272',
  [string]$Token = $env:SIGMARK_QA_TOKEN,
  [string]$Container = 'sigmark-lan-db-1',
  [int]$MinProbes = 2
)

$ErrorActionPreference = 'Stop'
$headers = @{ Authorization = "Bearer $Token"; 'X-SigMark-Admin' = '1' }

$ids = docker exec $Container psql -U sigmark -d sigmark -t -A -c "select id from reports where trashed_at is null order by id" |
  ForEach-Object { $_.Trim() } | Where-Object { $_ -match '^[0-9a-f-]{36}$' }
Write-Host ("在库报告：" + $ids.Count + " 份")

$tally = @{}
foreach ($id in $ids) {
  try {
    $scan = Invoke-RestMethod -Uri ($Base + '/api/admin/reports/' + $id + '/blindspot') -Method Post -ContentType 'application/json' -Body '{}' -Headers $headers
  } catch {
    Write-Host ("跳过 " + $id + "：" + $_.Exception.Message + " " + $_.ErrorDetails.Message)
    continue
  }
  foreach ($row in @($scan.silent)) {
    $key = $row.key
    if (-not $tally.ContainsKey($key)) { $tally[$key] = @{ silent = 0; trial = $row.trial } }
    $tally[$key].silent++
  }
}

$rows = $tally.GetEnumerator() | ForEach-Object {
  [pscustomobject]@{ Key = $_.Key; Silent = $_.Value.silent; Trial = $_.Value.trial }
} | Where-Object { $_.Silent -ge $MinProbes } | Sort-Object -Property Silent -Descending

Write-Host ("沉默字段（出现在 >= " + $MinProbes + " 份报告里）：" + @($rows).Count + " 个")
$rows | Select-Object -First 40 | Format-Table -AutoSize | Out-String -Width 160 | Write-Host
Write-Host '沉默 ≠ 无害：它只说明现在没有判据在看这个字段。这份清单是「去补一条判据」的待办，不是「可以随便改」的许可。'
