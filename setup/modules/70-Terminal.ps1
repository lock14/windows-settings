# =============================================================
# setup/modules/70-Terminal.ps1 - Zellij, WT Fragment & Theme
# =============================================================
param(
    [Parameter(Mandatory = $true)]
    [string]$RepoRoot,
    [string]$Theme = '',
    [switch]$FunctionsOnly,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$libDir = Join-Path (Split-Path -Parent $PSScriptRoot) 'lib'
if (-not (Get-Command Write-SetupStage -CommandType Function -ErrorAction SilentlyContinue)) {
    . (Join-Path $libDir 'Log.ps1')
}
if (-not (Get-Command Deploy-ConfigFile -CommandType Function -ErrorAction SilentlyContinue)) {
    . (Join-Path $libDir 'Deploy.ps1')
}

function Test-WtClipboardCtrlEntry {
    param(
        [Parameter(Mandatory = $true)]
        $Entry,
        [switch]$IsKeybinding
    )
    if ($null -eq $Entry) { return $false }
    $keysProp = $Entry.PSObject.Properties['keys']
    if (-not $keysProp -or -not $keysProp.Value) { return $false }
    $keyStr = ("$($keysProp.Value)").Trim().ToLowerInvariant()
    if ($keyStr -notin @('ctrl+c', 'ctrl+v')) { return $false }

    if ($IsKeybinding) {
        $idProp = $Entry.PSObject.Properties['id']
        if ($idProp -and $idProp.Value) {
            $idStr = "$($idProp.Value)"
            if ($keyStr -eq 'ctrl+c' -and $idStr -eq 'Terminal.CopyToClipboard') { return $true }
            if ($keyStr -eq 'ctrl+v' -and $idStr -eq 'Terminal.PasteFromClipboard') { return $true }
        }
    }

    $cmdProp = $Entry.PSObject.Properties['command']
    if ($cmdProp -and $null -ne $cmdProp.Value) {
        if ($cmdProp.Value -is [string]) {
            if ($keyStr -eq 'ctrl+c' -and $cmdProp.Value -eq 'copy') { return $true }
            if ($keyStr -eq 'ctrl+v' -and $cmdProp.Value -eq 'paste') { return $true }
        } else {
            $actProp = $cmdProp.Value.PSObject.Properties['action']
            if ($actProp -and $actProp.Value) {
                if ($keyStr -eq 'ctrl+c' -and "$($actProp.Value)" -eq 'copy') { return $true }
                if ($keyStr -eq 'ctrl+v' -and "$($actProp.Value)" -eq 'paste') { return $true }
            }
        }
    }
    return $false
}

function Sync-WindowsTerminalClipboardSettings {
    [Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSUseSingularNouns', '', Justification = 'Matches Windows Terminal settings.json terminology')]
    param(
        [Parameter(Mandatory = $true)]
        [string]$SettingsPath,
        [switch]$DryRun
    )
    if (-not [System.IO.File]::Exists($SettingsPath)) { return }
    try {
        $raw = [System.IO.File]::ReadAllText($SettingsPath, [System.Text.Encoding]::UTF8)
        $obj = $raw | ConvertFrom-Json -ErrorAction Stop
    } catch {
        Write-SetupWarn "Skipping Windows Terminal clipboard sync for ${SettingsPath}: $($_.Exception.Message)"
        return
    }
    if ($null -eq $obj) { return }

    $changed = $false
    $cosProp = $obj.PSObject.Properties['copyOnSelect']
    if (-not $cosProp -or $cosProp.Value -ne $true) {
        $obj | Add-Member -NotePropertyName copyOnSelect -NotePropertyValue $true -Force
        $changed = $true
    }
    $cfProp = $obj.PSObject.Properties['copyFormatting']
    if (-not $cfProp -or "$($cfProp.Value)" -cne 'none') {
        $obj | Add-Member -NotePropertyName copyFormatting -NotePropertyValue 'none' -Force
        $changed = $true
    }

    $kbProp = $obj.PSObject.Properties['keybindings']
    if ($kbProp -and $kbProp.Value -is [System.Collections.IEnumerable] -and -not ($kbProp.Value -is [string])) {
        $keptKb = [System.Collections.Generic.List[object]]::new()
        $origKbCount = 0
        foreach ($item in @($kbProp.Value)) {
            $origKbCount++
            if (-not (Test-WtClipboardCtrlEntry -Entry $item -IsKeybinding)) {
                $keptKb.Add($item)
            }
        }
        if ($keptKb.Count -ne $origKbCount) {
            $obj | Add-Member -NotePropertyName keybindings -NotePropertyValue @($keptKb.ToArray()) -Force
            $changed = $true
        }
    }

    $actProp = $obj.PSObject.Properties['actions']
    if ($actProp -and $actProp.Value -is [System.Collections.IEnumerable] -and -not ($actProp.Value -is [string])) {
        $keptAct = [System.Collections.Generic.List[object]]::new()
        $origActCount = 0
        foreach ($item in @($actProp.Value)) {
            $origActCount++
            if (-not (Test-WtClipboardCtrlEntry -Entry $item)) {
                $keptAct.Add($item)
            }
        }
        if ($keptAct.Count -ne $origActCount) {
            $obj | Add-Member -NotePropertyName actions -NotePropertyValue @($keptAct.ToArray()) -Force
            $changed = $true
        }
    }

    if (-not $changed) {
        Write-SetupSuccess "Windows Terminal clipboard settings at $SettingsPath are already up to date."
        return
    }

    $backup = Get-TimestampedBackupPath $SettingsPath
    if ($DryRun) {
        Write-SetupDryRun "Would backup $SettingsPath to $backup"
        Write-SetupDryRun "Would enable copyOnSelect=true, copyFormatting=none, and remove ctrl+c/ctrl+v clipboard overrides in $SettingsPath"
        return
    }

    $jsonOut = ($obj | ConvertTo-Json -Depth 16).Replace("`r`n", "`n").Replace('\u002b', '+').Replace('\u002B', '+').TrimEnd("`n") + "`n"
    Copy-Item -LiteralPath $SettingsPath -Destination $backup -Force
    Write-FileAtomicUtf8NoBom -DestinationPath $SettingsPath -Content $jsonOut
    Write-SetupSuccess "Updated Windows Terminal clipboard settings at $SettingsPath"
}

if ($FunctionsOnly) { return }

Write-SetupStage -Stage '70-Terminal' -Message 'Configuring Zellij workspace, Windows Terminal fragment, and active theme...'
$userHome = if ($HOME) { $HOME } else { $env:USERPROFILE }

# 1. Zellij WASM Top Bar, Permissions, Config, Layouts & Theme Seed
$zellijSrcDir = Join-Path (Join-Path $RepoRoot 'config') 'zellij'
$zellijDestDir = if ($env:APPDATA) {
    Join-Path (Join-Path $env:APPDATA 'Zellij') 'config'
} else {
    Join-Path (Join-Path $userHome '.config') 'zellij'
}

$useWasmBar = Sync-ZellijBarPlugin -RepoRoot $RepoRoot -DryRun:$DryRun
if ($useWasmBar) {
    Sync-ZellijPluginPermission -DryRun:$DryRun
}

if (Test-Path -LiteralPath $zellijSrcDir -PathType Container) {
    Deploy-ZellijConfig -SourcePath (Join-Path $zellijSrcDir 'config.kdl') `
        -DestinationPath (Join-Path $zellijDestDir 'config.kdl') `
        -UseWasmBar $useWasmBar `
        -DryRun:$DryRun

    Deploy-ConfigFile -Name 'Zellij 3-pane IDE layout' `
        -SourcePath (Join-Path (Join-Path $zellijSrcDir 'layouts') 'ide-3pane.kdl') `
        -DestinationPath (Join-Path (Join-Path $zellijDestDir 'layouts') 'ide-3pane.kdl') `
        -DryRun:$DryRun

    Deploy-ConfigFile -Name 'Zellij 2-pane IDE layout' `
        -SourcePath (Join-Path (Join-Path $zellijSrcDir 'layouts') 'ide-2pane.kdl') `
        -DestinationPath (Join-Path (Join-Path $zellijDestDir 'layouts') 'ide-2pane.kdl') `
        -DryRun:$DryRun

    $zellijThemeSeedDst = Join-Path (Join-Path $zellijDestDir 'themes') 'windows-settings.kdl'
    if (-not (Test-Path -LiteralPath $zellijThemeSeedDst -PathType Leaf) -or $DryRun) {
        Deploy-ConfigFile -Name 'Zellij theme seed' `
            -SourcePath (Join-Path (Join-Path $zellijSrcDir 'themes') 'windows-settings.kdl') `
            -DestinationPath $zellijThemeSeedDst `
            -DryRun:$DryRun
    }
}

# 2. Windows Terminal Zero-Touch JSON Fragment
if ($env:LOCALAPPDATA) {
    $fragmentSource = Join-Path (Join-Path (Join-Path $RepoRoot 'config') 'terminal') 'windows-settings.json'
    $primaryDest = Join-Path (Join-Path (Join-Path (Join-Path $env:LOCALAPPDATA 'Microsoft') 'Windows Terminal') 'Fragments\WindowsSettings') 'windows-settings.json'
    $altDests = @(
        (Join-Path (Join-Path (Join-Path $env:LOCALAPPDATA 'Packages') 'Microsoft.WindowsTerminal_8wekyb3d8bbwe\LocalState\Fragments\WindowsSettings') 'windows-settings.json'),
        (Join-Path (Join-Path (Join-Path $env:LOCALAPPDATA 'Packages') 'Microsoft.WindowsTerminalPreview_8wekyb3d8bbwe\LocalState\Fragments\WindowsSettings') 'windows-settings.json')
    )
    Deploy-ConfigFile -Name 'Windows Terminal JSON Fragment' `
        -SourcePath $fragmentSource `
        -DestinationPath $primaryDest `
        -AltDestinations $altDests `
        -DryRun:$DryRun

    foreach ($wtSettingsCand in @(
        (Join-Path $env:LOCALAPPDATA 'Packages\Microsoft.WindowsTerminal_8wekyb3d8bbwe\LocalState\settings.json'),
        (Join-Path $env:LOCALAPPDATA 'Packages\Microsoft.WindowsTerminalPreview_8wekyb3d8bbwe\LocalState\settings.json'),
        (Join-Path $env:LOCALAPPDATA 'Microsoft\Windows Terminal\settings.json')
    )) {
        Sync-WindowsTerminalClipboardSettings -SettingsPath $wtSettingsCand -DryRun:$DryRun
    }
}

# 3. Apply Active Color Theme via bin/theme.ps1
$themeScript = Join-Path (Join-Path $RepoRoot 'bin') 'theme.ps1'
if (Test-Path -LiteralPath $themeScript -PathType Leaf) {
    $savedThemeFile = Join-Path (Join-Path (Join-Path $userHome '.config') 'windows-settings') 'theme'
    $targetTheme = if ($Theme -and $Theme.Trim()) {
        $Theme.Trim().ToLowerInvariant()
    } elseif (Test-Path -LiteralPath $savedThemeFile -PathType Leaf) {
        ([System.IO.File]::ReadAllText($savedThemeFile, [System.Text.Encoding]::UTF8)).Trim().ToLowerInvariant()
    } else {
        'solarized-dark'
    }
    if (-not $targetTheme) { $targetTheme = 'solarized-dark' }

    if ($DryRun) {
        if ($targetTheme -eq 'holiday') {
            & $themeScript --dry-run --holiday --no-live | Out-Host
        } else {
            & $themeScript --dry-run --set $targetTheme --no-live | Out-Host
        }
    } else {
        $themeArgs = if ($targetTheme -eq 'holiday') { @('--holiday') } else { @('--set', $targetTheme) }
        if ([Console]::IsOutputRedirected -or $env:WS_TEST_MODE -eq '1') {
            $themeArgs += '--no-live'
        }
        & $themeScript @themeArgs | Out-Host
    }
}
