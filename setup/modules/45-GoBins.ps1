# =============================================================
# setup/modules/45-GoBins.ps1 - Build Native Go CLI (.build/ide.exe)
# =============================================================
param(
    [Parameter(Mandatory = $true)]
    [string]$RepoRoot,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$libDir = Join-Path (Split-Path -Parent $PSScriptRoot) 'lib'
if (-not (Get-Command Write-SetupStage -CommandType Function -ErrorAction SilentlyContinue)) {
    . (Join-Path $libDir 'Log.ps1')
}

$goModPath = Join-Path $RepoRoot 'go.mod'
if (-not [System.IO.File]::Exists($goModPath)) {
    return
}

function Resolve-GoToolchainBinary {
    $direct = $null
    if ($env:LOCALAPPDATA) {
        $miseGoRoot = Join-Path (Join-Path (Join-Path $env:LOCALAPPDATA 'mise') 'installs') 'go'
        if ([System.IO.Directory]::Exists($miseGoRoot)) {
            $direct = Get-ChildItem -LiteralPath $miseGoRoot -Filter 'go.exe' -Recurse -File -ErrorAction SilentlyContinue |
                Where-Object { $_.FullName -match '(?i)[\\/]bin[\\/]go\.exe$' } |
                Sort-Object FullName -Descending |
                Select-Object -First 1
        }
    }
    if ($null -ne $direct) {
        return $direct.FullName
    }
    $cmd = Get-Command go.exe, go -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($null -ne $cmd -and $cmd.Source) {
        return $cmd.Source
    }
    return ''
}

$buildDir = Join-Path $RepoRoot '.build'
$outBin = Join-Path $buildDir 'ide.exe'
$modeFile = Join-Path $buildDir '.ide.mode'

Write-SetupStage -Stage '45-GoBins' -Message "Building native Go IDE CLI into $outBin..."

if ($env:WINDOWS_SETTINGS_PRESERVE_BUILD -eq '1' -and [System.IO.File]::Exists($outBin)) {
    Write-SetupSuccess "Preserved existing native Go IDE binary at $outBin."
    return
}

$goBin = Resolve-GoToolchainBinary
if (-not $goBin) {
    if ($DryRun) {
        Write-SetupDryRun "Go toolchain not found on PATH; would skip building $outBin"
    } else {
        Write-SetupWarn "Go toolchain not found on PATH; skipping native Go IDE CLI build ($outBin)."
    }
    return
}

if ($DryRun) {
    Write-SetupDryRun "Would execute: (cd $RepoRoot; $goBin build -trimpath -o $outBin ./cmd/ide)"
    return
}

if (-not [System.IO.Directory]::Exists($buildDir)) {
    [void][System.IO.Directory]::CreateDirectory($buildDir)
}

Get-ChildItem -LiteralPath $buildDir -Filter 'ide.exe.old.*' -File -ErrorAction SilentlyContinue |
    ForEach-Object { Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue }

$tmpBin = Join-Path $buildDir ".ide.$PID.tmp.exe"
try {
    $psi = [System.Diagnostics.ProcessStartInfo]::new($goBin)
    $psi.WorkingDirectory = $RepoRoot
    foreach ($argItem in @('build', '-trimpath', '-o', $tmpBin, './cmd/ide')) {
        $psi.ArgumentList.Add($argItem)
    }
    [void]$psi.Environment.Remove('GOROOT')
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.CreateNoWindow = $true

    $proc = [System.Diagnostics.Process]::Start($psi)
    if ($null -eq $proc) {
        throw "Failed to launch go compiler at $goBin"
    }
    $outTask = $proc.StandardOutput.ReadToEndAsync()
    $errTask = $proc.StandardError.ReadToEndAsync()
    $proc.WaitForExit()
    $stdoutText = $outTask.GetAwaiter().GetResult()
    $stderrText = $errTask.GetAwaiter().GetResult()
    if ($proc.ExitCode -ne 0) {
        $detail = if ($stderrText.Trim()) { $stderrText.Trim() } else { $stdoutText.Trim() }
        throw "go build failed (exit $($proc.ExitCode)): $detail"
    }

    try {
        [System.IO.File]::Move($tmpBin, $outBin, $true)
    } catch [System.UnauthorizedAccessException], [System.IO.IOException] {
        if (-not [System.IO.File]::Exists($outBin)) {
            throw
        }
        $staleBin = Join-Path $buildDir ('ide.exe.old.' + [guid]::NewGuid().ToString('N').Substring(0, 8))
        [System.IO.File]::Move($outBin, $staleBin, $true)
        [System.IO.File]::Move($tmpBin, $outBin, $true)
        Remove-Item -LiteralPath $staleBin -Force -ErrorAction SilentlyContinue
    }
    [System.IO.File]::WriteAllText($modeFile, "plain`n", [System.Text.UTF8Encoding]::new($false))
    Write-SetupSuccess "Built $outBin"
} catch {
    if ([System.IO.File]::Exists($tmpBin)) {
        Remove-Item -LiteralPath $tmpBin -Force -ErrorAction SilentlyContinue
    }
    throw
}
