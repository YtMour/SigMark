<#
.SYNOPSIS
给一份报告打「真值」标注（honest / disguised），供准确率与逐条判据的误报账使用。

.DESCRIPTION
标注是人工判断，不是判定结果：判定链只读 reports，本脚本只写 report_truth。
每次覆盖都必须带 -Note，否则半年后没人知道当初凭什么那么判。

.EXAMPLE
.\label_truth.ps1 -Report bda8826d-... -Truth honest -Note "自购原版 Pixel 6，未改机"
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)][string]$Report,
  [Parameter(Mandatory = $true)][ValidateSet('honest', 'disguised')][string]$Truth,
  [Parameter(Mandatory = $true)][string]$Note,
  [string]$Base = 'http://127.0.0.1:48272',
  [string]$Token = $env:SIGMARK_QA_TOKEN
)

$ErrorActionPreference = 'Stop'
$body = @{ groundTruth = $Truth; note = $Note } | ConvertTo-Json -Compress
$uri = "$Base/api/admin/reports/$Report/truth"
try {
  $response = Invoke-RestMethod -Uri $uri -Method Post -Body $body -ContentType 'application/json' `
    -Headers @{ Authorization = "Bearer $Token"; 'X-SigMark-Admin' = '1' }
  "{0} → {1}（{2}）" -f $response.reportId, $response.groundTruth, $response.labelledAt
} catch {
  $code = try { [int]$_.Exception.Response.StatusCode } catch { 'ERR' }
  "失败：HTTP $code — $($_.ErrorDetails.Message)"
  exit 1
}
