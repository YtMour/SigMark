# SigMark LAN 数据库备份：pg_dump 自定义格式 + 保留窗口。
#
# 为什么单独一个脚本而不是 cron 一行：AGENTS 第 9 条自己写着「勿把 JSON 下载当成
# 完整数据库备份」——报告库长期保留，卷是唯一真相，备份得是 pg_dump 自定义格式
# （-Fc，压缩 + pg_restore 可单表挑），不是 ps 文本转储。
#
# 泄漏纪律（AGENTS 13）：容器名 / 用户 / 库名 / 目录全走环境变量，默认值里
# 没有任何本机信息；时间戳是 UTC，文件名跨机器可比。
#
# 用法：
#   powershell -NoProfile -ExecutionPolicy Bypass -File backend/scripts/backup_db.ps1
#   $env:SIGMARK_BACKUP_DIR = '<某块盘>\sigmark-backups'; powershell -... -File ...
#   $env:SIGMARK_BACKUP_KEEP = 30   # 保留份数，默认 14
param(
    [int]$Keep = 0
)
$ErrorActionPreference = 'Stop'
if ($Keep -le 0) {
    $Keep = if ($env:SIGMARK_BACKUP_KEEP) { [int]$env:SIGMARK_BACKUP_KEEP } else { 14 }
}
$container = if ($env:SIGMARK_DB_CONTAINER) { $env:SIGMARK_DB_CONTAINER } else { 'sigmark-lan-db-1' }
$dbUser    = if ($env:SIGMARK_DB_USER)    { $env:SIGMARK_DB_USER }    else { 'sigmark' }
$dbName    = if ($env:SIGMARK_DB_NAME)    { $env:SIGMARK_DB_NAME }    else { 'sigmark' }
$repoRoot  = Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
$backupDir = if ($env:SIGMARK_BACKUP_DIR) { $env:SIGMARK_BACKUP_DIR } else { Join-Path $repoRoot 'output\backups' }
if (-not (Test-Path $backupDir)) { New-Item -ItemType Directory -Path $backupDir -Force | Out-Null }

$stamp  = (Get-Date).ToUniversalTime().ToString('yyyyMMdd-HHmmss') + 'Z'
$inTmp  = "/tmp/sigmark-$stamp.dump"
$dest   = Join-Path $backupDir "sigmark-$stamp.dump"

# 1) 容器内 dump 到 /tmp：pwsh 的 stdout 重定向会 corrupt 二进制，先落容器再 docker cp。
docker exec $container pg_dump -U $dbUser -Fc -f $inTmp $dbName
if ($LASTEXITCODE -ne 0) { throw "pg_dump failed (exit $LASTEXITCODE)" }

# 2) 容器内验目录：pg_restore -l 能列出条目才算 dump 是活的。空文件与活 dump 在
#    docker cp 之后长得一样，验证必须发生在拷贝之前。
$manifest = docker exec $container pg_restore -l $inTmp
if ($LASTEXITCODE -ne 0) { throw "pg_restore -l failed: dump looks dead" }
$entries = ($manifest | Measure-Object -Line).Lines
if ($entries -lt 10) { throw "manifest only $entries entries — dump looks dead" }

# 3) 拷出来 + 清容器内临时文件。
docker cp "${container}:$inTmp" $dest
if (-not (Test-Path $dest)) { throw "docker cp produced no file" }
docker exec $container rm -f $inTmp

# 4) 保留窗口：按文件名时间戳排，多余的删。只删 sigmark-*.dump，不碰目录里别的东西。
$stale = Get-ChildItem $backupDir -Filter 'sigmark-*.dump' |
    Sort-Object Name -Descending | Select-Object -Skip $Keep
foreach ($old in $stale) { Remove-Item $old.FullName -Force }

$size = (Get-Item $dest).Length
Write-Output ("backup ok: {0} ({1:N1} MB, manifest {2} entries, kept window {3})" -f `
    $dest, ($size / 1MB), $entries, $Keep)