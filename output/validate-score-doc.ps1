$ErrorActionPreference = 'Stop'
$p = 'D:\SigMark\docs\SECURITY-SCORE.md'
$t = [System.IO.File]::ReadAllText((Resolve-Path $p))
$lines = (Get-Content -Encoding UTF8 $p).Count
Write-Output ("lines=" + $lines)
$cr = [string][char]13
$lf = [string][char]10
Write-Output ("bareCR=" + [regex]::Matches($t, $cr + "(?!" + $lf + ")").Count)
$fence = '(?m)^' + [string][char]96 + [string][char]96 + [string][char]96
Write-Output ("fences=" + [regex]::Matches($t, $fence).Count)

$linkPattern = '\]\(([^)#\s]+)(#[^)]*)?\)'
$bad = @()
$n = 0
foreach ($m in [regex]::Matches($t, $linkPattern)) {
    $path = $m.Groups[1].Value
    if ($path -match '^https?:') { continue }
    $n++
    $full = Join-Path 'D:\SigMark\docs' $path
    if (-not (Test-Path $full)) { $bad += $path }
}
Write-Output ("links=" + $n + " broken=" + $bad.Count)
$bad | Select-Object -Unique | ForEach-Object { Write-Output ("BROKEN " + $_) }

$sg = Get-Content -Encoding UTF8 'D:\SigMark\backend\cmd\sigmark\score.go'
$seen = @{}
foreach ($x in [regex]::Matches($t, 'score\.go#L(\d+)')) { $seen[[int]$x.Groups[1].Value] = 1 }
$b = 0
foreach ($k in $seen.Keys) {
    if ($k -lt 1 -or $k -gt $sg.Count -or $sg[$k - 1].Trim() -eq '') { $b++; Write-Output ("BAD score.go:" + $k) }
}
Write-Output ("scoreAnchors=" + $seen.Count + " bad=" + $b)

$targets = @(
    @{ f = 'backend\cmd\sigmark\virtual_evidence.go'; pat = 'virtual_evidence\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\protocol.go'; pat = 'protocol\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\score_ldplayer_test.go'; pat = 'score_ldplayer_test\.go#L(\d+)' },
    @{ f = 'app\src\main\java\com\sigmark\app\lan\LanDetails.kt'; pat = 'LanDetails\.kt#L(\d+)' },
    @{ f = 'app\src\main\java\com\sigmark\app\collector\DeviceCollectors.kt'; pat = 'DeviceCollectors\.kt#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\field_dictionary.go'; pat = 'field_dictionary\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\device_profile.go'; pat = 'device_profile\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\hardware_facts.go'; pat = 'hardware_facts\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\identity_consistency.go'; pat = 'identity_consistency\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\score_test.go'; pat = 'score_test\.go#L(\d+)' },
    @{ f = 'backend\cmd\sigmark\score_redteam_emulator_test.go'; pat = 'score_redteam_emulator_test\.go#L(\d+)' }
)
foreach ($tg in $targets) {
    $src = Get-Content -Encoding UTF8 (Join-Path 'D:\SigMark' $tg.f)
    $set = @{}
    foreach ($x in [regex]::Matches($t, $tg.pat)) { $set[[int]$x.Groups[1].Value] = 1 }
    $bb = 0
    foreach ($k in $set.Keys) {
        if ($k -lt 1 -or $k -gt $src.Count -or $src[$k - 1].Trim() -eq '') { $bb++; Write-Output ("BAD " + $tg.f + ":" + $k) }
    }
    Write-Output ($tg.f + " anchors=" + $set.Count + " bad=" + $bb)
}
