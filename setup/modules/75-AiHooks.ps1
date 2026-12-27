# =============================================================
# setup/modules/75-AiHooks.ps1 - 3-Agent AI Lifecycle Hooks
# Reconciles Antigravity (agy), Claude Code, and Codex CLI hooks
# =============================================================
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSUseSingularNouns', '', Justification = 'AI CLI hooks reconciliation module')]
param(
    [string]$RepoRoot = '',
    [string]$AgyHooksPath = '',
    [string]$AgyKeybindingsPath = '',
    [string]$ClaudeSettingsPath = '',
    [string]$ClaudeKeybindingsPath = '',
    [string]$CodexConfigPath = '',
    [switch]$Remove,
    [switch]$FunctionsOnly,
    [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$libDir = Join-Path (Split-Path -Parent $PSScriptRoot) 'lib'
if (-not (Get-Command Write-SetupStage -CommandType Function -ErrorAction SilentlyContinue)) {
    . (Join-Path $libDir 'Log.ps1')
}
if (-not (Get-Command Write-FileAtomicUtf8NoBom -CommandType Function -ErrorAction SilentlyContinue)) {
    . (Join-Path $libDir 'Deploy.ps1')
}

function ConvertTo-OrderedMap($InputObject) {
    if ($null -eq $InputObject) { return $null }
    if ($InputObject -is [System.Collections.IDictionary]) {
        $map = [ordered]@{}
        foreach ($k in $InputObject.Keys) {
            $map[[string]$k] = ConvertTo-OrderedMap $InputObject[$k]
        }
        return $map
    }
    if ($InputObject -is [System.Management.Automation.PSCustomObject]) {
        $map = [ordered]@{}
        foreach ($prop in $InputObject.PSObject.Properties) {
            $map[$prop.Name] = ConvertTo-OrderedMap $prop.Value
        }
        return $map
    }
    if ($InputObject -is [System.Collections.IEnumerable] -and -not ($InputObject -is [string])) {
        $list = [System.Collections.Generic.List[object]]::new()
        foreach ($item in $InputObject) {
            $list.Add((ConvertTo-OrderedMap $item))
        }
        return , $list.ToArray()
    }
    return $InputObject
}

function Read-JsonOrderedObject([string]$FilePath) {
    if (-not [System.IO.File]::Exists($FilePath)) {
        return [ordered]@{}
    }
    try {
        $raw = [System.IO.File]::ReadAllText($FilePath, [System.Text.Encoding]::UTF8).Trim()
        if (-not $raw) { return [ordered]@{} }
        $parsed = $raw | ConvertFrom-Json -ErrorAction Stop
        if ($parsed -is [System.Collections.IEnumerable] -and -not ($parsed -is [string]) -and -not ($parsed -is [System.Collections.IDictionary])) {
            return $null
        }
        if ($parsed -is [System.Management.Automation.PSCustomObject] -or $parsed -is [System.Collections.IDictionary]) {
            return (ConvertTo-OrderedMap $parsed)
        }
        return $null
    } catch {
        return $null
    }
}

function Save-ReconciledHookFile {
    param(
        [Parameter(Mandatory = $true)]
        [string]$Label,
        [Parameter(Mandatory = $true)]
        [string]$FilePath,
        [string]$Content = '',
        [switch]$DeleteWhenEmpty,
        [switch]$DryRun
    )
    $exists = [System.IO.File]::Exists($FilePath)
    if ($DeleteWhenEmpty -and -not $Content) {
        if (-not $exists) { return }
        $backup = Get-TimestampedBackupPath $FilePath
        if ($DryRun) {
            Write-SetupDryRun "Would backup $FilePath to $backup and remove $Label"
            return
        }
        Copy-Item -LiteralPath $FilePath -Destination $backup -Force
        Remove-Item -LiteralPath $FilePath -Force -ErrorAction SilentlyContinue
        Write-Host "  Removed $Label at $FilePath" -ForegroundColor Green
        return
    }

    $normalizedLf = $Content.Replace("`r`n", "`n").TrimEnd("`n") + "`n"
    if ($exists) {
        $existingRaw = [System.IO.File]::ReadAllText($FilePath, [System.Text.Encoding]::UTF8)
        if ($existingRaw -ceq $normalizedLf) {
            Write-SetupSuccess "$Label at $FilePath is already up to date."
            return
        }
        $backup = Get-TimestampedBackupPath $FilePath
        if ($DryRun) {
            Write-SetupDryRun "Would backup $FilePath to $backup"
            Write-SetupDryRun "Would update $Label in $FilePath"
            return
        }
        Copy-Item -LiteralPath $FilePath -Destination $backup -Force
        Write-FileAtomicUtf8NoBom -DestinationPath $FilePath -Content $normalizedLf
        Write-SetupSuccess "$Label updated in $FilePath"
    } else {
        if ($DryRun) {
            Write-SetupDryRun "Would configure $Label in $FilePath"
            return
        }
        Write-FileAtomicUtf8NoBom -DestinationPath $FilePath -Content $normalizedLf
        Write-SetupSuccess "$Label configured in $FilePath"
    }
}

function Invoke-WithHookFileLock {
    param(
        [Parameter(Mandatory = $true)]
        [string]$TargetPath,
        [Parameter(Mandatory = $true)]
        [scriptblock]$Action,
        [switch]$DryRun
    )
    if ($DryRun) {
        & $Action
        return
    }
    $userHome = if ($HOME) { $HOME } else { $env:USERPROFILE }
    $cacheRoot = if ($env:XDG_CACHE_HOME -and $env:XDG_CACHE_HOME.Trim()) {
        $env:XDG_CACHE_HOME.Trim()
    } else {
        Join-Path $userHome '.cache'
    }
    $lockDir = Join-Path (Join-Path $cacheRoot 'windows-settings') 'locks'
    if (-not [System.IO.Directory]::Exists($lockDir)) {
        [void][System.IO.Directory]::CreateDirectory($lockDir)
    }
    $fullKey = [System.IO.Path]::GetFullPath($TargetPath).ToLowerInvariant()
    $hashBytes = [System.Security.Cryptography.SHA256]::HashData([System.Text.Encoding]::UTF8.GetBytes($fullKey))
    $digest = ([System.BitConverter]::ToString($hashBytes, 0, 8)).Replace('-', '').ToLowerInvariant()
    $lockPath = Join-Path $lockDir "ws-ai-hook-$digest.lock"

    $lockStream = $null
    for ($attempt = 0; $attempt -lt 40; $attempt++) {
        try {
            $lockStream = [System.IO.File]::Open(
                $lockPath,
                [System.IO.FileMode]::OpenOrCreate,
                [System.IO.FileAccess]::ReadWrite,
                [System.IO.FileShare]::None
            )
            break
        } catch [System.IO.IOException] {
            if ($attempt -eq 39) { throw }
            Start-Sleep -Milliseconds 25
        }
    }
    try {
        & $Action
    } finally {
        if ($null -ne $lockStream) {
            $lockStream.Dispose()
        }
    }
}

function Sync-AntigravityHooksFile([string]$HooksPath, [switch]$Remove, [switch]$DryRun) {
    Invoke-WithHookFileLock -TargetPath $HooksPath -DryRun:$DryRun -Action {
        $data = Read-JsonOrderedObject $HooksPath
        if ($null -eq $data) {
            Write-SetupWarn "Skipping $HooksPath because existing file is not a valid JSON object."
            return
        }

        $legacyKey = 'windows-settings-ide'
        $hookKey = 'ide-state'

        if ($Remove) {
            if (-not [System.IO.File]::Exists($HooksPath)) { return }
            $hadManaged = $data.Contains($hookKey) -or $data.Contains($legacyKey)
            if (-not $hadManaged) { return }
            if ($data.Contains($hookKey)) { [void]$data.Remove($hookKey) }
            if ($data.Contains($legacyKey)) { [void]$data.Remove($legacyKey) }
            if ($data.Count -eq 0) {
                Save-ReconciledHookFile -Label 'Antigravity lifecycle hooks' -FilePath $HooksPath -DeleteWhenEmpty -DryRun:$DryRun
            } else {
                $jsonOut = ($data | ConvertTo-Json -Depth 12)
                Save-ReconciledHookFile -Label 'Antigravity lifecycle hooks' -FilePath $HooksPath -Content $jsonOut -DryRun:$DryRun
            }
            return
        }

        $desiredBlock = [ordered]@{
            SessionStart = @(
                [ordered]@{
                    type    = 'command'
                    command = 'ide.cmd _internal agy-hook SessionStart'
                    timeout = 5
                }
            )
            PreInvocation = @(
                [ordered]@{
                    type    = 'command'
                    command = 'ide.cmd _internal agy-hook PreInvocation'
                    timeout = 5
                }
            )
            PreToolUse = @(
                [ordered]@{
                    matcher = 'ask_question'
                    hooks   = @(
                        [ordered]@{
                            type    = 'command'
                            command = 'ide.cmd _internal agy-hook PreToolUse'
                            timeout = 5
                        }
                    )
                }
            )
            PostToolUse = @(
                [ordered]@{
                    matcher = 'ask_question'
                    hooks   = @(
                        [ordered]@{
                            type    = 'command'
                            command = 'ide.cmd _internal agy-hook PostToolUse'
                            timeout = 5
                        }
                    )
                }
            )
            Stop = @(
                [ordered]@{
                    type    = 'command'
                    command = 'ide.cmd _internal agy-hook Stop'
                    timeout = 5
                }
            )
        }

        $hadLegacy = $data.Contains($legacyKey)
        if ($hadLegacy) {
            [void]$data.Remove($legacyKey)
        }

        $currentCompact = if (-not $hadLegacy -and $data.Contains($hookKey)) {
            ($data[$hookKey] | ConvertTo-Json -Depth 12 -Compress)
        } else {
            ''
        }
        $desiredCompact = ($desiredBlock | ConvertTo-Json -Depth 12 -Compress)
        if ([System.IO.File]::Exists($HooksPath) -and -not $hadLegacy -and $currentCompact -ceq $desiredCompact) {
            Write-SetupSuccess "Antigravity lifecycle hooks at $HooksPath are already up to date."
            return
        }

        $data[$hookKey] = $desiredBlock
        $jsonOut = ($data | ConvertTo-Json -Depth 12)
        Save-ReconciledHookFile -Label 'Antigravity lifecycle hooks' -FilePath $HooksPath -Content $jsonOut -DryRun:$DryRun
    }
}

function Sync-AntigravityKeybindingsFile([string]$KeybindingsPath, [switch]$Remove, [switch]$DryRun) {
    $jumpAction = 'subagent.jump_to_waiting'
    $managedKeys = @('alt+g')
    Invoke-WithHookFileLock -TargetPath $KeybindingsPath -DryRun:$DryRun -Action {
        $data = Read-JsonOrderedObject $KeybindingsPath
        if ($null -eq $data) {
            Write-SetupWarn "Skipping $KeybindingsPath because existing file is not a valid JSON object."
            return
        }
        if ($Remove) {
            if (-not [System.IO.File]::Exists($KeybindingsPath) -or -not $data.Contains($jumpAction)) { return }
            $curVal = $data[$jumpAction]
            $isManaged = ($curVal -is [System.Collections.IEnumerable]) -and -not ($curVal -is [string]) -and
                (@($curVal).Count -eq 1) -and ("$(@($curVal)[0])" -ceq 'alt+g')
            if (-not $isManaged) { return }
            [void]$data.Remove($jumpAction)
            if ($data.Count -eq 0) {
                Save-ReconciledHookFile -Label 'Antigravity alt+g keybinding' -FilePath $KeybindingsPath -DeleteWhenEmpty -DryRun:$DryRun
            } else {
                Save-ReconciledHookFile -Label 'Antigravity alt+g keybinding' -FilePath $KeybindingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
            }
            return
        }

        if ($data.Contains($jumpAction)) { return }
        $data[$jumpAction] = $managedKeys
        Save-ReconciledHookFile -Label 'Antigravity alt+g keybinding' -FilePath $KeybindingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
    }
}

function Select-ClaudeUserHookGroup($Groups) {
    $kept = [System.Collections.Generic.List[object]]::new()
    if ($null -eq $Groups) { return , $kept.ToArray() }
    $ideCmdRegex = '(?i)(?:^|[\s"&|(/\\])ide(?:\.cmd|\.ps1)?["'']?\s+(?:--agent-state|state)\b'

    $groupList = if ($Groups -is [System.Collections.IEnumerable] -and -not ($Groups -is [string]) -and -not ($Groups -is [System.Collections.IDictionary])) {
        @($Groups)
    } else {
        @($Groups)
    }

    foreach ($grp in $groupList) {
        if (-not ($grp -is [System.Collections.IDictionary])) { continue }
        if (-not $grp.Contains('hooks') -or $null -eq $grp['hooks']) {
            $kept.Add($grp)
            continue
        }
        $hooksArr = if ($grp['hooks'] -is [System.Collections.IEnumerable] -and -not ($grp['hooks'] -is [string]) -and -not ($grp['hooks'] -is [System.Collections.IDictionary])) {
            @($grp['hooks'])
        } else {
            @($grp['hooks'])
        }
        $remHooks = [System.Collections.Generic.List[object]]::new()
        foreach ($h in $hooksArr) {
            $isIdeHook = ($h -is [System.Collections.IDictionary]) -and
                $h.Contains('command') -and
                ($h['command'] -is [string]) -and
                ($h['command'] -match $ideCmdRegex)
            if (-not $isIdeHook) {
                $remHooks.Add($h)
            }
        }
        if ($remHooks.Count -gt 0) {
            $clonedGrp = [ordered]@{}
            foreach ($k in $grp.Keys) {
                $clonedGrp[$k] = $grp[$k]
            }
            $clonedGrp['hooks'] = , $remHooks.ToArray()
            $kept.Add($clonedGrp)
        }
    }
    return , $kept.ToArray()
}

function Sync-ClaudeSettingsFile([string]$SettingsPath, [switch]$Remove, [switch]$DryRun) {
    Invoke-WithHookFileLock -TargetPath $SettingsPath -DryRun:$DryRun -Action {
        $data = Read-JsonOrderedObject $SettingsPath
        if ($null -eq $data) {
            Write-SetupWarn "Skipping $SettingsPath because existing file is not a valid JSON object."
            return
        }

        if ($Remove) {
            if (-not [System.IO.File]::Exists($SettingsPath)) { return }
            if (-not $data.Contains('hooks') -or -not ($data['hooks'] -is [System.Collections.IDictionary])) { return }
            $origCompact = ($data | ConvertTo-Json -Depth 12 -Compress)
            $rawHooks = $data['hooks']
            $newHooks = [ordered]@{}
            foreach ($evName in $rawHooks.Keys) {
                $cleaned = Select-ClaudeUserHookGroup $rawHooks[$evName]
                if ($cleaned.Count -gt 0) {
                    $newHooks[$evName] = , $cleaned
                }
            }
            if ($newHooks.Count -gt 0) {
                $data['hooks'] = $newHooks
            } else {
                [void]$data.Remove('hooks')
            }
            $nextCompact = ($data | ConvertTo-Json -Depth 12 -Compress)
            if ($origCompact -ceq $nextCompact) { return }
            if ($data.Count -eq 0) {
                Save-ReconciledHookFile -Label 'Claude Code lifecycle hooks' -FilePath $SettingsPath -DeleteWhenEmpty -DryRun:$DryRun
            } else {
                Save-ReconciledHookFile -Label 'Claude Code lifecycle hooks' -FilePath $SettingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
            }
            return
        }

        $eventSpecs = @(
            @{ Event = 'SessionStart';     Command = 'cmd.exe /d /c ide.cmd state idle' },
            @{ Event = 'UserPromptSubmit'; Command = 'cmd.exe /d /c ide.cmd state running' },
            @{ Event = 'PreToolUse';       Command = 'cmd.exe /d /c ide.cmd state running' },
            @{ Event = 'Notification';     Command = 'cmd.exe /d /c ide.cmd state approval' },
            @{ Event = 'Stop';             Command = 'cmd.exe /d /c ide.cmd state done' }
        )

        $origCompact = if ([System.IO.File]::Exists($SettingsPath)) { ($data | ConvertTo-Json -Depth 12 -Compress) } else { '' }
        $hooksMap = if ($data.Contains('hooks') -and ($data['hooks'] -is [System.Collections.IDictionary])) {
            $data['hooks']
        } else {
            [ordered]@{}
        }

        foreach ($spec in $eventSpecs) {
            $ev = $spec.Event
            $existingGroups = if ($hooksMap.Contains($ev)) { $hooksMap[$ev] } else { $null }
            $cleanedList = [System.Collections.Generic.List[object]]::new()
            foreach ($cg in (Select-ClaudeUserHookGroup $existingGroups)) {
                $cleanedList.Add($cg)
            }
            $managedGroup = [ordered]@{
                hooks = @(
                    [ordered]@{
                        type    = 'command'
                        command = $spec.Command
                    }
                )
            }
            $cleanedList.Add($managedGroup)
            $hooksMap[$ev] = , $cleanedList.ToArray()
        }
        $data['hooks'] = $hooksMap

        $nextCompact = ($data | ConvertTo-Json -Depth 12 -Compress)
        if ([System.IO.File]::Exists($SettingsPath) -and $origCompact -ceq $nextCompact) {
            Write-SetupSuccess "Claude Code lifecycle hooks at $SettingsPath are already up to date."
            return
        }

        Save-ReconciledHookFile -Label 'Claude Code lifecycle hooks' -FilePath $SettingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
    }
}

function Sync-ClaudeKeybindingsFile([string]$KeybindingsPath, [switch]$Remove, [switch]$DryRun) {
    $thinkingAction = 'chat:thinkingToggle'
    $managedKey = 'alt+g'
    Invoke-WithHookFileLock -TargetPath $KeybindingsPath -DryRun:$DryRun -Action {
        $data = Read-JsonOrderedObject $KeybindingsPath
        if ($null -eq $data) {
            Write-SetupWarn "Skipping $KeybindingsPath because existing file is not a valid JSON object."
            return
        }
        $hasBindings = $data.Contains('bindings') -and $null -ne $data['bindings']
        if ($hasBindings -and -not ($data['bindings'] -is [System.Collections.IEnumerable] -and -not ($data['bindings'] -is [string]) -and -not ($data['bindings'] -is [System.Collections.IDictionary]))) {
            Write-SetupWarn "Skipping $KeybindingsPath because 'bindings' is not an array."
            return
        }

        if ($Remove) {
            if (-not [System.IO.File]::Exists($KeybindingsPath) -or -not $hasBindings) { return }
            $changed = $false
            $keptBlocks = [System.Collections.Generic.List[object]]::new()
            foreach ($blk in @($data['bindings'])) {
                if (-not ($blk -is [System.Collections.IDictionary]) -or "$($blk['context'])" -cne 'Chat' -or -not ($blk['bindings'] -is [System.Collections.IDictionary])) {
                    $keptBlocks.Add($blk)
                    continue
                }
                $bmap = [ordered]@{}
                foreach ($bk in $blk['bindings'].Keys) { $bmap[$bk] = $blk['bindings'][$bk] }
                $hadManagedG = $bmap.Contains($managedKey) -and ("$($bmap[$managedKey])" -ceq $thinkingAction)
                if ($hadManagedG) {
                    [void]$bmap.Remove($managedKey)
                    $changed = $true
                    if ($bmap.Contains('meta+t') -and $null -eq $bmap['meta+t']) {
                        [void]$bmap.Remove('meta+t')
                    }
                }
                $hasExtraKeys = (@($blk.Keys | Where-Object { $_ -notin @('context', 'bindings') }).Count -gt 0)
                if ($bmap.Count -gt 0 -or $hasExtraKeys) {
                    $newBlk = [ordered]@{}
                    foreach ($ok in $blk.Keys) { $newBlk[$ok] = $blk[$ok] }
                    $newBlk['bindings'] = $bmap
                    $keptBlocks.Add($newBlk)
                } else {
                    $changed = $true
                }
            }
            if (-not $changed) { return }
            if ($keptBlocks.Count -gt 0) {
                $data['bindings'] = @($keptBlocks.ToArray())
            } else {
                [void]$data.Remove('bindings')
            }
            $nonMetaKeys = @($data.Keys | Where-Object { $_ -notin @('$schema', '$docs') })
            if ($nonMetaKeys.Count -eq 0) {
                Save-ReconciledHookFile -Label 'Claude Code alt+g keybinding' -FilePath $KeybindingsPath -DeleteWhenEmpty -DryRun:$DryRun
            } else {
                Save-ReconciledHookFile -Label 'Claude Code alt+g keybinding' -FilePath $KeybindingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
            }
            return
        }

        $blocks = [System.Collections.Generic.List[object]]::new()
        if ($hasBindings) {
            foreach ($blk in @($data['bindings'])) { $blocks.Add($blk) }
        }
        $chatIdx = -1
        for ($i = 0; $i -lt $blocks.Count; $i++) {
            $blk = $blocks[$i]
            if (-not ($blk -is [System.Collections.IDictionary]) -or "$($blk['context'])" -cne 'Chat') { continue }
            if (-not ($blk['bindings'] -is [System.Collections.IDictionary])) { return }
            $bmap = $blk['bindings']
            if ($chatIdx -lt 0) { $chatIdx = $i }
            if (($bmap.Contains('meta+t') -and $null -ne $bmap['meta+t']) -or $bmap.Contains('alt+t')) { return }
            if ($bmap.Contains($managedKey) -and "$($bmap[$managedKey])" -cne $thinkingAction) { return }
            foreach ($kc in $bmap.Keys) {
                if ("$($bmap[$kc])" -ceq $thinkingAction -and "$kc" -cne $managedKey) { return }
            }
        }

        if ($chatIdx -lt 0) {
            $blocks.Add([ordered]@{
                context  = 'Chat'
                bindings = [ordered]@{
                    'meta+t'    = $null
                    $managedKey = $thinkingAction
                }
            })
        } else {
            $targetBlk = [ordered]@{}
            foreach ($tk in $blocks[$chatIdx].Keys) { $targetBlk[$tk] = $blocks[$chatIdx][$tk] }
            $targetBmap = [ordered]@{}
            foreach ($bk in $blocks[$chatIdx]['bindings'].Keys) { $targetBmap[$bk] = $blocks[$chatIdx]['bindings'][$bk] }
            $targetBmap['meta+t'] = $null
            $targetBmap[$managedKey] = $thinkingAction
            $targetBlk['bindings'] = $targetBmap
            $blocks[$chatIdx] = $targetBlk
        }

        $data['bindings'] = @($blocks.ToArray())
        Save-ReconciledHookFile -Label 'Claude Code alt+g keybinding' -FilePath $KeybindingsPath -Content ($data | ConvertTo-Json -Depth 12) -DryRun:$DryRun
    }
}

function Get-TomlLineWithoutComment([string]$Line, [string]$InMultiline) {
    $sb = [System.Text.StringBuilder]::new($Line.Length)
    $i = 0
    $n = $Line.Length
    $ml = $InMultiline
    while ($i -lt $n) {
        if ($ml -eq '"""') {
            if ($Line[$i] -eq '\' -and ($i + 1) -lt $n) {
                [void]$sb.Append($Line.Substring($i, 2))
                $i += 2
                continue
            }
            if (($i + 2) -lt $n -and $Line.Substring($i, 3) -eq '"""') {
                $qEnd = $i + 3
                while ($qEnd -lt $n -and $Line[$qEnd] -eq '"' -and ($qEnd - $i) -lt 5) { $qEnd++ }
                [void]$sb.Append($Line.Substring($i, $qEnd - $i))
                $ml = ''
                $i = $qEnd
                continue
            }
            [void]$sb.Append($Line[$i])
            $i++
        } elseif ($ml -eq "'''") {
            if (($i + 2) -lt $n -and $Line.Substring($i, 3) -eq "'''") {
                $qEnd = $i + 3
                while ($qEnd -lt $n -and $Line[$qEnd] -eq "'" -and ($qEnd - $i) -lt 5) { $qEnd++ }
                [void]$sb.Append($Line.Substring($i, $qEnd - $i))
                $ml = ''
                $i = $qEnd
                continue
            }
            [void]$sb.Append($Line[$i])
            $i++
        } else {
            $ch = $Line[$i]
            if ($ch -eq '#') { break }
            if (($i + 2) -lt $n -and $Line.Substring($i, 3) -eq '"""') {
                $ml = '"""'
                [void]$sb.Append('"""')
                $i += 3
            } elseif (($i + 2) -lt $n -and $Line.Substring($i, 3) -eq "'''") {
                $ml = "'''"
                [void]$sb.Append("'''")
                $i += 3
            } elseif ($ch -eq '"') {
                [void]$sb.Append($ch)
                $i++
                while ($i -lt $n) {
                    [void]$sb.Append($Line[$i])
                    if ($Line[$i] -eq '\' -and ($i + 1) -lt $n) {
                        [void]$sb.Append($Line[$i + 1])
                        $i += 2
                    } elseif ($Line[$i] -eq '"') {
                        $i++
                        break
                    } else {
                        $i++
                    }
                }
            } elseif ($ch -eq "'") {
                [void]$sb.Append($ch)
                $i++
                while ($i -lt $n) {
                    [void]$sb.Append($Line[$i])
                    if ($Line[$i] -eq "'") {
                        $i++
                        break
                    }
                    $i++
                }
            } else {
                [void]$sb.Append($ch)
                $i++
            }
        }
    }
    return @{ Text = $sb.ToString(); InMultiline = $ml }
}

function Get-TomlTopLevelLayout([string[]]$Lines) {
    $ml = ''
    $bracketDepth = 0
    $braceDepth = 0
    $stmtStart = -1
    $firstTableIdx = -1
    $stmts = [System.Collections.Generic.List[object]]::new()

    for ($idx = 0; $idx -lt $Lines.Count; $idx++) {
        $ln = $Lines[$idx]
        if (-not $ml -and $bracketDepth -eq 0 -and $braceDepth -eq 0 -and $stmtStart -lt 0) {
            $stripped = $ln.TrimStart(' ', "`t")
            if (-not $stripped -or $stripped.StartsWith('#')) { continue }
            if ($stripped.StartsWith('[')) {
                $firstTableIdx = $idx
                break
            }
            $stmtStart = $idx
        }

        $i = 0
        $n = $ln.Length
        while ($i -lt $n) {
            if ($ml -eq '"""') {
                if ($ln[$i] -eq '\' -and ($i + 1) -lt $n) { $i += 2; continue }
                if (($i + 2) -lt $n -and $ln.Substring($i, 3) -eq '"""') {
                    $qEnd = $i + 3
                    while ($qEnd -lt $n -and $ln[$qEnd] -eq '"' -and ($qEnd - $i) -lt 5) { $qEnd++ }
                    $ml = ''
                    $i = $qEnd
                    continue
                }
                $i++
            } elseif ($ml -eq "'''") {
                if (($i + 2) -lt $n -and $ln.Substring($i, 3) -eq "'''") {
                    $qEnd = $i + 3
                    while ($qEnd -lt $n -and $ln[$qEnd] -eq "'" -and ($qEnd - $i) -lt 5) { $qEnd++ }
                    $ml = ''
                    $i = $qEnd
                    continue
                }
                $i++
            } else {
                $ch = $ln[$i]
                if ($ch -eq '#') { break }
                if (($i + 2) -lt $n -and $ln.Substring($i, 3) -eq '"""') {
                    $ml = '"""'; $i += 3
                } elseif (($i + 2) -lt $n -and $ln.Substring($i, 3) -eq "'''") {
                    $ml = "'''"; $i += 3
                } elseif ($ch -eq '"') {
                    $i++
                    while ($i -lt $n) {
                        if ($ln[$i] -eq '\' -and ($i + 1) -lt $n) { $i += 2 }
                        elseif ($ln[$i] -eq '"') { $i++; break }
                        else { $i++ }
                    }
                } elseif ($ch -eq "'") {
                    $i++
                    while ($i -lt $n) {
                        if ($ln[$i] -eq "'") { $i++; break }
                        $i++
                    }
                } elseif ($ch -eq '[') { $bracketDepth++; $i++ }
                elseif ($ch -eq ']') { if ($bracketDepth -gt 0) { $bracketDepth-- }; $i++ }
                elseif ($ch -eq '{') { $braceDepth++; $i++ }
                elseif ($ch -eq '}') { if ($braceDepth -gt 0) { $braceDepth-- }; $i++ }
                else { $i++ }
            }
        }

        if ($stmtStart -ge 0 -and -not $ml -and $bracketDepth -eq 0 -and $braceDepth -eq 0) {
            $chunks = [System.Collections.Generic.List[string]]::new()
            $mlTmp = ''
            for ($si = $stmtStart; $si -le $idx; $si++) {
                $res = Get-TomlLineWithoutComment -Line $Lines[$si] -InMultiline $mlTmp
                $chunks.Add($res.Text)
                $mlTmp = $res.InMultiline
            }
            $joined = $chunks -join ' '
            if ($joined -match '^\s*(?:"([^"\\]*)"|''([^'']*)''|([A-Za-z0-9_-]+))\s*=') {
                $lhsKey = if ($Matches[1]) { $Matches[1] } elseif ($Matches[2]) { $Matches[2] } else { $Matches[3] }
                $stmts.Add(@{ Start = $stmtStart; End = $idx; Key = $lhsKey; Joined = $joined })
            }
            $stmtStart = -1
        }
    }

    return @{ FirstTableIndex = $firstTableIdx; Statements = $stmts }
}

function Test-ManagedCodexNotifySpan([string]$JoinedStatement) {
    $ideNotifyRegex = '(?i)^\s*(?:"notify"|''notify''|notify)\s*=\s*\[\s*[^\]]*ide(?:\.ps1|\.cmd)?["'']?\s*,\s*["''](?:--agent-state|state)["'']\s*,\s*["'']done["'']\s*,?\s*\]\s*$'
    return ($JoinedStatement -match $ideNotifyRegex)
}

function Sync-CodexConfigFile([string]$ConfigPath, [string]$ResolvedRepoRoot, [switch]$Remove, [switch]$DryRun) {
    Invoke-WithHookFileLock -TargetPath $ConfigPath -DryRun:$DryRun -Action {
        $idePs1Path = Join-Path (Join-Path $ResolvedRepoRoot 'bin') 'ide.ps1'
        $escapedIdePs1 = $idePs1Path.Replace('\', '\\')
        $canonicalLine = "notify = [`"pwsh.exe`", `"-NoLogo`", `"-NoProfile`", `"-NonInteractive`", `"-File`", `"$escapedIdePs1`", `"state`", `"done`"]"

        $exists = [System.IO.File]::Exists($ConfigPath)
        $existingText = if ($exists) { [System.IO.File]::ReadAllText($ConfigPath, [System.Text.Encoding]::UTF8) } else { '' }
        $lines = if ($existingText) { @($existingText.Replace("`r`n", "`n") -split "`n") } else { @() }
        if ($lines.Count -gt 0 -and $lines[$lines.Count - 1] -eq '') {
            $lines = if ($lines.Count -gt 1) { @($lines[0..($lines.Count - 2)]) } else { @() }
        }

        $layout = Get-TomlTopLevelLayout -Lines $lines
        $notifySpans = @($layout.Statements | Where-Object { $_.Key -eq 'notify' })

        if ($Remove) {
            if (-not $exists -or $notifySpans.Count -eq 0) { return }
            $removeSet = [System.Collections.Generic.HashSet[int]]::new()
            foreach ($sp in $notifySpans) {
                if (Test-ManagedCodexNotifySpan -JoinedStatement $sp.Joined) {
                    for ($li = $sp.Start; $li -le $sp.End; $li++) {
                        [void]$removeSet.Add($li)
                    }
                }
            }
            if ($removeSet.Count -eq 0) { return }
            $kept = [System.Collections.Generic.List[string]]::new()
            for ($idx = 0; $idx -lt $lines.Count; $idx++) {
                if (-not $removeSet.Contains($idx)) {
                    $kept.Add($lines[$idx])
                }
            }
            while ($kept.Count -gt 0 -and -not $kept[0].Trim()) {
                $kept.RemoveAt(0)
            }
            $hasContent = [bool]($kept | Where-Object { $_.Trim() } | Select-Object -First 1)
            if (-not $hasContent) {
                Save-ReconciledHookFile -Label 'Codex CLI notify hook' -FilePath $ConfigPath -DeleteWhenEmpty -DryRun:$DryRun
            } else {
                $body = ($kept -join "`n").TrimEnd()
                Save-ReconciledHookFile -Label 'Codex CLI notify hook' -FilePath $ConfigPath -Content $body -DryRun:$DryRun
            }
            return
        }

        $managedSpans = @($notifySpans | Where-Object { Test-ManagedCodexNotifySpan -JoinedStatement $_.Joined })
        $sawCustomNotify = ($notifySpans.Count -gt $managedSpans.Count)
        $newLines = [System.Collections.Generic.List[string]]::new()
        foreach ($ln in $lines) { $newLines.Add($ln) }

        if ($managedSpans.Count -gt 0) {
            for ($si = $managedSpans.Count - 1; $si -ge 0; $si--) {
                $sp = $managedSpans[$si]
                $spanLen = $sp.End - $sp.Start + 1
                $newLines.RemoveRange($sp.Start, $spanLen)
                if ($si -eq 0) {
                    $newLines.Insert($sp.Start, $canonicalLine)
                }
            }
        } elseif (-not $sawCustomNotify) {
            if ($layout.FirstTableIndex -lt 0) {
                if ($newLines.Count -gt 0 -and -not $newLines[$newLines.Count - 1].Trim()) {
                    $newLines.Insert($newLines.Count - 1, $canonicalLine)
                } else {
                    $newLines.Add($canonicalLine)
                }
            } else {
                $insertAt = $layout.FirstTableIndex
                if ($insertAt -eq 0 -or $newLines[$insertAt - 1].Trim()) {
                    $newLines.Insert($insertAt, '')
                }
                $newLines.Insert($insertAt, $canonicalLine)
            }
        }

        $rendered = ($newLines -join "`n").TrimEnd()
        Save-ReconciledHookFile -Label 'Codex CLI notify hook' -FilePath $ConfigPath -Content $rendered -DryRun:$DryRun
    }
}

function Sync-AiCliHooks {
    param(
        [string]$RepoRoot = '',
        [string]$AgyHooksPath = '',
        [string]$AgyKeybindingsPath = '',
        [string]$ClaudeSettingsPath = '',
        [string]$ClaudeKeybindingsPath = '',
        [string]$CodexConfigPath = '',
        [switch]$Remove,
        [switch]$DryRun
    )
    $userHome = if ($HOME) { $HOME } else { $env:USERPROFILE }
    $baseRepo = if ($RepoRoot) { $RepoRoot } else { Split-Path -Parent (Split-Path -Parent $PSScriptRoot) }
    $resolvedRepo = if (Test-Path -LiteralPath $baseRepo -PathType Container) {
        (Resolve-Path -LiteralPath $baseRepo).ProviderPath
    } else {
        [System.IO.Path]::GetFullPath($baseRepo)
    }

    $targetAgy = if ($AgyHooksPath) { $AgyHooksPath } else { Join-Path (Join-Path (Join-Path $userHome '.gemini') 'config') 'hooks.json' }
    $targetAgyKb = if ($AgyKeybindingsPath) { $AgyKeybindingsPath } else { Join-Path (Join-Path (Join-Path $userHome '.gemini') 'antigravity-cli') 'keybindings.json' }
    $targetClaude = if ($ClaudeSettingsPath) { $ClaudeSettingsPath } else { Join-Path (Join-Path $userHome '.claude') 'settings.json' }
    $targetClaudeKb = if ($ClaudeKeybindingsPath) { $ClaudeKeybindingsPath } else { Join-Path (Join-Path $userHome '.claude') 'keybindings.json' }
    $targetCodex = if ($CodexConfigPath) { $CodexConfigPath } else { Join-Path (Join-Path $userHome '.codex') 'config.toml' }

    Sync-AntigravityHooksFile -HooksPath $targetAgy -Remove:$Remove -DryRun:$DryRun
    Sync-ClaudeSettingsFile -SettingsPath $targetClaude -Remove:$Remove -DryRun:$DryRun
    Sync-CodexConfigFile -ConfigPath $targetCodex -ResolvedRepoRoot $resolvedRepo -Remove:$Remove -DryRun:$DryRun
    Sync-AntigravityKeybindingsFile -KeybindingsPath $targetAgyKb -Remove:$Remove -DryRun:$DryRun
    Sync-ClaudeKeybindingsFile -KeybindingsPath $targetClaudeKb -Remove:$Remove -DryRun:$DryRun
}

if ($FunctionsOnly) { return }

if (-not $Remove -and -not $AgyHooksPath -and -not $ClaudeSettingsPath -and -not $CodexConfigPath) {
    Write-SetupStage -Stage '75-AiHooks' -Message 'Configuring AI CLI lifecycle hooks (agy, claude, codex)...'
}

Sync-AiCliHooks -RepoRoot $RepoRoot `
    -AgyHooksPath $AgyHooksPath `
    -AgyKeybindingsPath $AgyKeybindingsPath `
    -ClaudeSettingsPath $ClaudeSettingsPath `
    -ClaudeKeybindingsPath $ClaudeKeybindingsPath `
    -CodexConfigPath $CodexConfigPath `
    -Remove:$Remove `
    -DryRun:$DryRun
