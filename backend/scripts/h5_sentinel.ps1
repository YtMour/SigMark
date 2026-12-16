param([string]$Repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path)
# H5 哨兵：跑那条「第 1 对在真实语料上一次都没判过」的测试。
# 它是**常驻红**的哨兵，默认被 Skip 掉（否则每轮 `go test` 都红，真正的回归红会淹在噪声里）。
$ErrorActionPreference = "Continue"
Push-Location (Join-Path $Repo "backend")
try {
    $env:SIGMARK_H5_SENTINEL = "1"
    go test ./cmd/sigmark -run TestH5AuthenticityModelCoresPairJudgesNothingInTheRealCorpus -count=1 -v
    if ($LASTEXITCODE -eq 0) { Write-Host "H5 已修：哨兵转绿，可以把这条加上常驻断言了" -ForegroundColor Green }
    else { Write-Host "H5 仍未修：上面那行分布就是证据" -ForegroundColor Yellow }
} finally {
    Remove-Item Env:SIGMARK_H5_SENTINEL -ErrorAction SilentlyContinue
    Pop-Location
}
