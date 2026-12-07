# 交付项 3 的一键命令：带 ROM 产物哈希构建 + 发布 + 逐项核对
#
# 为什么要有这个脚本：这一步的失败方式全都**静默**。
#   - 不传 -PSIGMARK_LAN_URL：BuildConfig.LAN_ORIGIN 是空串，整条 LAN 链路失效，
#     按钮能点、报告能生成、请求根本不发出去，没有任何报错；
#   - 不传 -PSIGMARK_ROM_ARTIFACT_SHA256：报告里那一行是 OPTIONAL_UNSET，
#     报告本身完全正常，只有去查库才发现「没人声明过产物」；
#   - 传了短串：构建直接失败（这一条是好的，见下面第 1 步的守卫）。
#
# 用法（拿到真实 ROM 哈希之后）：
#   powershell -NoProfile -ExecutionPolicy Bypass -File backend\scripts\rom-artifact-release.ps1 `
#       -Sha256 <64 位小写十六进制> -Name "1.29.0 (73) 绑定 oriole AP2A 产物"
#
# 明确不做：不替你编一个哈希。没有真实产物时这个脚本拒绝运行——这一项的完成定义就是
# 「真实报告带该声明」，合成值会让报告看起来完成而实际上什么都没绑。

param(
    [Parameter(Mandatory = $true)][string]$Sha256,
    [Parameter(Mandatory = $true)][string]$Name,
    [string]$LanUrl = ""
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
Set-Location $root

# ── 0. 拒绝编造 ───────────────────────────────────────────────────────────
if ($Sha256 -notmatch '^[0-9a-f]{64}$') {
    throw "SIGMARK_ROM_ARTIFACT_SHA256 必须是 64 位小写十六进制；收到 '$Sha256'。"
}
if ($Sha256 -eq ('0' * 64)) {
    throw "全零不是产物哈希，是占位符。没有真实 ROM 时不要走这一步。"
}

# ── 1. 拿服务器地址（缺了就整条 LAN 链路静默失效）────────────────────────
$envFile = Join-Path $root 'backend\.env'
$env = @{}
if (Test-Path $envFile) {
    foreach ($line in Get-Content $envFile) {
        $line = $line.Trim()
        if (-not $line -or $line.StartsWith('#') -or -not $line.Contains('=')) { continue }
        $k, $v = $line.Split('=', 2)
        $env[$k.Trim()] = $v.Trim()
    }
}
if (-not $LanUrl) {
    if (-not $env['LAN_BIND']) { throw '没有 LAN_BIND：先填 backend\.env，或显式传 -LanUrl。' }
    $port = if ($env['LAN_PORT']) { $env['LAN_PORT'] } else { '48272' }
    $LanUrl = "http://$($env['LAN_BIND']):$port"
}
Write-Host "构建目标服务器: $LanUrl"
Write-Host "ROM 产物哈希  : $Sha256"

# ── 2. 构建（两个参数都必须显式传）────────────────────────────────────────
& .\gradlew.bat :app:assembleDebug ":app:testDebugUnitTest" `
    "-PSIGMARK_LAN_URL=$LanUrl" "-PSIGMARK_ROM_ARTIFACT_SHA256=$Sha256"
if ($LASTEXITCODE -ne 0) { throw "构建失败" }

# ── 3. 核对注入真的落进了 APK 的构建配置 ──────────────────────────────────
$buildConfig = 'app\build\generated\source\buildConfig\debug\com\sigmark\app\BuildConfig.java'
if (-not (Test-Path $buildConfig)) { throw "找不到 $buildConfig：构建没有生成它" }
$romLine = (Select-String -Path $buildConfig -Pattern 'ROM_ARTIFACT_SHA256').Line
$lanLine = (Select-String -Path $buildConfig -Pattern 'LAN_ORIGIN').Line
if ($romLine -notmatch [regex]::Escape($Sha256)) { throw "BuildConfig 里的 ROM_ARTIFACT_SHA256 不是注入值：$romLine" }
if ($lanLine -match 'LAN_ORIGIN = ""') { throw "LAN_ORIGIN 是空串：整条 LAN 链路会静默失效" }
Write-Host $romLine.Trim()
Write-Host $lanLine.Trim()

# ── 4. 发布到构建中心（App 的「检查更新」只读这里）───────────────────────
$apk = Join-Path $root 'app\build\outputs\apk\debug\app-debug.apk'
if (-not (Test-Path $apk)) { throw "找不到 APK：$apk" }
Push-Location (Join-Path $root 'backend')
try {
    python -B scripts/build_worker.py import-apk $apk --origin $LanUrl --name $Name --publish
    if ($LASTEXITCODE -ne 0) { throw "发布失败" }
} finally { Pop-Location }

# ── 5. 核对已发布产物：version / versionCode / sha256 三项都要对 ──────────
$headers = @{ Authorization = "Bearer $($env['ADMIN_TOKEN'])" }
if (-not $env['ADMIN_TOKEN']) { throw '没有 ADMIN_TOKEN，无法核对已发布产物' }
$current = Invoke-RestMethod -Uri "$LanUrl/api/downloads/current" -Headers $headers
$localSha = (Get-FileHash $apk -Algorithm SHA256).Hash.ToLower()
Write-Host ("已发布: version={0} versionCode={1}" -f $current.version, $current.versionCode)
Write-Host ("            sha256={0}" -f $current.sha256)
Write-Host ("本次构建的 sha256={0}" -f $localSha)
if ($current.sha256 -ne $localSha) {
    throw "已发布的 sha256 与刚构建的 APK 不一致：发布的不是这个包"
}

Write-Host ''
Write-Host '下一步（只能用真机）：'
Write-Host '  1) 覆盖安装：adb install -r app\build\outputs\apk\debug\app-debug.apk'
Write-Host '     签名不一致时会失败，只能卸载重装——那会清掉本机样本，先问用户。'
Write-Host '  2) 采一份报告，确认 system.romArtifactSha256 为 AVAILABLE 且值等于上面的哈希。'
Write-Host '  3) 同一 ROM 再采一份，确认 GET /api/admin/rom-artifacts 把它们聚合到同一个 sha256 下。'
Write-Host '  4) 故意传一个短串构建一次，必须直接失败（守卫，已实测）。'
