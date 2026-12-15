<#
bump-version.ps1 — 版本升位 + 全量同步（事务式：先校验全部 pattern，再统一写盘）
本脚本即 docs/VERSIONING.md 规则的可执行形式。

用法:
    build\bump-version.ps1 -Patch    # 修复 / 加固 / 构建保底 +1   -> x.y.(z+1)
    build\bump-version.ps1 -Minor    # 新增功能或行为机制           -> x.(y+1).0
    build\bump-version.ps1 -Major    # 破坏性变更                  -> (x+1).0.0

规则摘要（详见 docs/VERSIONING.md）:
  * 每次产出新 exe 之前必须执行（至少 -Patch）；纯文档改动不执行本脚本。
  * 执行前先向用户报告"建议版本 + 理由"并获得确认，确认后才运行。
  * 升位后随执行在 docs/VERSIONING.md 的版本历史表追加一行（脚本不自动追加）。
  * 同步位置（真源 = version.go 的 const Version）:
      version.go                                    Go/UI/日志常量
      wails.json                                    info.productVersion -> exe/NSIS 版本
      frontend/package.json                         前端包版本（一致性）
      frontend/package-lock.json                    顶层 version 与 packages[""].version
      docs/DESIGN.md                                文档标称版本
      build/windows/installer/wails_tools.nsh       NSIS 兜底值（wails build 会按 wails.json
                                                    重新生成该文件，手动同步仅为仓库一致；软目标）
      build/windows/versioninfo.json                已废弃：当前构建不读取它（exe 版本资源走
                                                    wails.json -> build/windows/info.json -> wails
                                                    构建期生成的 syso）。保留文件并同步数值以免
                                                    误导工具；软目标，不再有 make-syso.ps1 /
                                                    rsrc_versioninfo.syso 同步链路。

事务语义：所有硬目标文件必须先存在、pattern 必须全部命中，且每个文件只计算一次新内容；
全部通过后才统一写盘。任一写盘失败会尽力回滚已写文件，不会留下"version.go 已变、其它
文件还是旧版本"的半升级状态，因此不会在修复后重跑时多跳一个版本号。

用法示例最后会提示人工追加 docs/VERSIONING.md 的历史行。
#>
[CmdletBinding()]
param(
    [switch]$Patch,
    [switch]$Minor,
    [switch]$Major
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot   # build\ -> 仓库根

$chosen = @()
if ($Patch) { $chosen += 'Patch' }
if ($Minor) { $chosen += 'Minor' }
if ($Major) { $chosen += 'Major' }
if ($chosen.Count -ne 1) {
    Write-Error "Exactly one of -Patch / -Minor / -Major must be given. Rules: docs/VERSIONING.md"
    exit 1
}

# --- read current version (source of truth: version.go) ---
$goPath = Join-Path $root 'version.go'
if (-not (Test-Path -LiteralPath $goPath)) {
    Write-Error "version.go not found at $goPath"
    exit 1
}
$goText = [System.IO.File]::ReadAllText($goPath)
if ($goText -notmatch 'const Version = "(\d+)\.(\d+)\.(\d+)"') {
    Write-Error "Cannot parse `"const Version = `"x.y.z`"`" in $goPath"
    exit 1
}
# NOTE: locals must NOT be named $major/$minor/$patch — PowerShell variable
# names are case-insensitive, so those alias the [switch]$Major/$Minor/$Patch
# parameters, and assigning an Int32 to a [switch]-constrained variable throws
# "cannot convert Int32 to SwitchParameter". Hence the ver* prefix.
$verMajor = [int]$Matches[1]
$verMinor = [int]$Matches[2]
$verPatch = [int]$Matches[3]
$old = "$verMajor.$verMinor.$verPatch"

switch ($chosen[0]) {
    'Major' { $verMajor++; $verMinor = 0; $verPatch = 0 }
    'Minor' { $verMinor++; $verPatch = 0 }
    'Patch' { $verPatch++ }
}
$new = "$verMajor.$verMinor.$verPatch"

# --- plan phase: compute every replacement in memory, validate all patterns ---
# No file is written until every hard target has a hit. This keeps a missing
# pattern (or a missing file) from leaving version.go ahead of the other files
# (which used to make a re-run bump the version a second time).
$plans = New-Object System.Collections.Generic.List[object]

function Add-Plan {
    param([string]$Path, [string]$Pattern, [string]$Replacement, [switch]$Soft)
    if (-not (Test-Path -LiteralPath $Path)) {
        if ($Soft) { Write-Warning "missing (soft, skipped): $Path"; return }
        Write-Error "missing required file: $Path"
        exit 1
    }
    # A file may receive several replacements (package-lock.json,
    # versioninfo.json). Chain them: each later plan starts from the previous
    # plan's text, otherwise writing the plans in order would let an earlier
    # plan overwrite a later one with content computed from the old text.
    $prev = $null
    for ($i = $plans.Count - 1; $i -ge 0; $i--) {
        if ($plans[$i].Path -eq $Path) { $prev = $plans[$i]; break }
    }
    if ($prev) {
        $bytes = $prev.Bytes
        $hasBom = $prev.HasBom
        $text = $prev.Text
    } else {
        $bytes = [System.IO.File]::ReadAllBytes($Path)
        $hasBom = $bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF
        $text = [System.IO.File]::ReadAllText($Path)
    }
    $updated = [regex]::Replace($text, $Pattern, $Replacement)
    if ($updated -eq $text) {
        if ($Soft) { Write-Warning "pattern absent (soft, skipped): $Path"; return }
        Write-Error "pattern not found in ${Path}: $Pattern"
        exit 1
    }
    $plans.Add([pscustomobject]@{ Path = $Path; Bytes = $bytes; Text = $updated; HasBom = $hasBom })
}

$wailsJson = Join-Path $root 'wails.json'
$pkgJson = Join-Path $root 'frontend/package.json'
$pkgLock = Join-Path $root 'frontend/package-lock.json'
$designDoc = Join-Path $root 'docs/DESIGN.md'
$wailsTools = Join-Path $root 'build/windows/installer/wails_tools.nsh'
$versionInfo = Join-Path $root 'build/windows/versioninfo.json'

$num = '\d+\.\d+\.\d+'
$ver = [regex]::Escape($new)

Add-Plan -Path $goPath `
    -Pattern 'const Version = "\d+\.\d+\.\d+"' `
    -Replacement ('const Version = "' + $new + '"')

Add-Plan -Path $wailsJson `
    -Pattern ('("productVersion":\s*")' + $num + '(")') `
    -Replacement ('${1}' + $new + '${2}')

Add-Plan -Path $pkgJson `
    -Pattern ('("version":\s*")' + $num + '(")') `
    -Replacement ('${1}' + $new + '${2}')

# package-lock.json (lockfileVersion 3): the root "version" (2-space indent) and
# packages[""].version (the first entry of "packages", after its "name" line).
# Other packages also have a 6-space "version", so the second pattern anchors on
# the "" entry's name+version pair instead of a bare indentation match.
Add-Plan -Path $pkgLock `
    -Pattern ('(?m)^(  "version": ")' + $num + '(",)') `
    -Replacement ('${1}' + $new + '${2}')

Add-Plan -Path $pkgLock `
    -Pattern ('(?ms)^(    "": \{\r?\n      "name": "[^"]*",\r?\n      "version": ")' + $num + '(",)') `
    -Replacement ('${1}' + $new + '${2}')

Add-Plan -Path $designDoc `
    -Pattern '(版本：)\d+\.\d+\.\d+' `
    -Replacement ('${1}' + $new)

Add-Plan -Path $wailsTools `
    -Pattern ('(!define INFO_PRODUCTVERSION ")' + $num + '(")') `
    -Replacement ('${1}' + $new + '${2}') `
    -Soft

# Deprecated legacy file (build no longer reads it; see header). Kept in sync
# so stale metadata cannot mislead tooling. Soft: absence/format change is fine.
Add-Plan -Path $versionInfo `
    -Pattern '("Major":\s*)\d+(,\s*"Minor":\s*)\d+(,\s*"Patch":\s*)\d+(,\s*"Build":\s*)\d+' `
    -Replacement ('${1}' + $verMajor + '${2}' + $verMinor + '${3}' + $verPatch + '${4}0') `
    -Soft
Add-Plan -Path $versionInfo `
    -Pattern '("FileVersion":\s*")\d+\.\d+\.\d+\.\d+(")' `
    -Replacement ('${1}' + $new + '.0${2}') `
    -Soft
Add-Plan -Path $versionInfo `
    -Pattern '("ProductVersion":\s*")\d+\.\d+\.\d+(")' `
    -Replacement ('${1}' + $new + '${2}') `
    -Soft

Write-Host "bump $($chosen[0]): $old -> $new"

# --- commit phase: write every planned file; best-effort rollback on error ---
$written = New-Object System.Collections.Generic.List[object]
try {
    foreach ($plan in $plans) {
        $written.Add($plan)
        [System.IO.File]::WriteAllText($plan.Path, $plan.Text, [System.Text.UTF8Encoding]::new($plan.HasBom))
        Write-Host "  synced: $($plan.Path)"
    }
} catch {
    Write-Warning "write failed, rolling back already-written files: $_"
    foreach ($w in $written) {
        try {
            [System.IO.File]::WriteAllBytes($w.Path, $w.Bytes)
            Write-Host "  rolled back: $($w.Path)"
        } catch {
            Write-Warning "rollback failed for $($w.Path): $_"
        }
    }
    exit 1
}

# --- verify: every planned file on disk must now equal its final computed content ---
$finalByPath = @{}
foreach ($plan in $plans) { $finalByPath[$plan.Path] = $plan }
foreach ($plan in $finalByPath.Values) {
    $now = [System.IO.File]::ReadAllText($plan.Path)
    if ($now -ne $plan.Text) {
        Write-Error "verification failed: $($plan.Path) does not contain the expected content for $new"
        exit 1
    }
}
if ([System.IO.File]::ReadAllText($goPath) -notmatch ('const Version = "' + $ver + '"')) {
    Write-Error "verification failed: version.go does not contain $new"
    exit 1
}

Write-Host "done: version = $new"
Write-Host "next: append a row to the history table in docs/VERSIONING.md, then build (wails build [-nsis])."
Write-Host "note: wails build regenerates wails_tools.nsh from wails.json; versioninfo.json is deprecated (build uses info.json)."
