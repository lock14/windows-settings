<#
.SYNOPSIS
    Cross-Platform Hybrid Terminal IDE and Agent Session Manager shim.
.DESCRIPTION
    Delegates directly to the compiled zero-dependency Go binary (.build\ide.exe),
    building it atomically via setup\modules\45-GoBins.ps1 when missing or stale.
#>

$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = Split-Path -Parent $ScriptDir
$IdeExe = Join-Path (Join-Path $RepoRoot '.build') 'ide.exe'

function Test-IdeBuildStale {
    param([string]$Root, [string]$BinaryPath)
    if (-not [System.IO.File]::Exists($BinaryPath)) { return $true }
    $binTicks = [System.IO.File]::GetLastWriteTimeUtc($BinaryPath).Ticks
    $goMod = Join-Path $Root 'go.mod'
    if ([System.IO.File]::Exists($goMod) -and [System.IO.File]::GetLastWriteTimeUtc($goMod).Ticks -gt $binTicks) {
        return $true
    }
    foreach ($sub in @('cmd', 'internal')) {
        $dir = Join-Path $Root $sub
        if (-not [System.IO.Directory]::Exists($dir)) { continue }
        foreach ($f in [System.IO.Directory]::EnumerateFiles($dir, '*.go', [System.IO.SearchOption]::AllDirectories)) {
            if ($f.EndsWith('_test.go', [System.StringComparison]::OrdinalIgnoreCase)) {
                continue
            }
            if ([System.IO.File]::GetLastWriteTimeUtc($f).Ticks -gt $binTicks) {
                return $true
            }
        }
    }
    return $false
}

if (Test-IdeBuildStale -Root $RepoRoot -BinaryPath $IdeExe) {
    $goBinsScript = Join-Path (Join-Path (Join-Path $RepoRoot 'setup') 'modules') '45-GoBins.ps1'
    if ([System.IO.File]::Exists($goBinsScript)) {
        try {
            & $goBinsScript -RepoRoot $RepoRoot *> $null
        } catch {
            if (-not [System.IO.File]::Exists($IdeExe)) {
                throw
            }
        }
    }
}

if (-not [System.IO.File]::Exists($IdeExe)) {
    [Console]::Error.WriteLine("Error: Native 'ide' binary ($IdeExe) is not built. Run 'setup.ps1' or 'setup\modules\45-GoBins.ps1'.")
    exit 1
}

$prevSelf = $env:IDE_SELF
$env:IDE_SELF = $MyInvocation.MyCommand.Path
try {
    if ($MyInvocation.ExpectingInput) {
        $input | & $IdeExe @args
    } else {
        & $IdeExe @args
    }
    exit $(if ($null -eq $LASTEXITCODE) { 0 } else { $LASTEXITCODE })
} finally {
    $env:IDE_SELF = $prevSelf
}
