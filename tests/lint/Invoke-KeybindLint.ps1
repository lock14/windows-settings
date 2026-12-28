<#
.SYNOPSIS
    Validate cross-layer keybinding, TUI label, cheatsheet, terminal pass-through,
    and user documentation dual-representation parity.
#>
[CmdletBinding()]
param(
    [string]$RootDir = (Split-Path -Parent (Split-Path -Parent $PSScriptRoot))
)

$ErrorActionPreference = 'Stop'

$errors = [System.Collections.Generic.List[string]]::new()
$sgrRegex = [regex]::new('\x1b\[[0-9;]*m', [System.Text.RegularExpressions.RegexOptions]::Compiled)
$midDot = [string][char]0x00B7
$sessionGlyph = [string][char]0xEBC8

function Add-KeybindError([string]$Message) {
    $errors.Add($Message)
}

function Get-VisibleCellWidth([string]$Text) {
    if (-not $Text) { return 0 }
    $plain = $sgrRegex.Replace($Text, '').Replace("`t", '    ')
    $total = 0
    $len = $plain.Length
    for ($idx = 0; $idx -lt $len; $idx++) {
        $ch = $plain[$idx]
        if ([char]::IsHighSurrogate($ch) -and ($idx + 1) -lt $len -and [char]::IsLowSurrogate($plain[$idx + 1])) {
            $cp = [char]::ConvertToUtf32($ch, $plain[$idx + 1])
            $idx++
        } else {
            $cp = [int]$ch
        }
        if ($cp -ge 0x20 -and $cp -lt 0x7F) {
            $total += 1
        } elseif ($cp -lt 0x20 -or $cp -eq 0x7F -or $cp -in @(0x200B, 0x200C, 0x200D, 0xFE0E, 0xFE0F, 0xFEFF)) {
            continue
        } elseif (($cp -ge 0xE000 -and $cp -le 0xF8FF) -or ($cp -ge 0xF0000 -and $cp -le 0x10FFFF)) {
            $total += 1
        } else {
            $cat = if ($cp -le 0xFFFF) {
                [System.Globalization.CharUnicodeInfo]::GetUnicodeCategory([char]$cp)
            } else {
                [System.Globalization.CharUnicodeInfo]::GetUnicodeCategory([char]::ConvertFromUtf32($cp), 0)
            }
            if ($cat -in @(
                    [System.Globalization.UnicodeCategory]::NonSpacingMark,
                    [System.Globalization.UnicodeCategory]::SpacingCombiningMark,
                    [System.Globalization.UnicodeCategory]::EnclosingMark,
                    [System.Globalization.UnicodeCategory]::Format
                )) {
                continue
            }
            if (($cp -ge 0x1F300 -and $cp -le 0x1FAFF) -or
                ($cp -ge 0x1100 -and $cp -le 0x115F) -or
                ($cp -ge 0x2E80 -and $cp -le 0x303E) -or
                ($cp -ge 0x3040 -and $cp -le 0x33BF) -or
                ($cp -ge 0x3400 -and $cp -le 0x4DBF) -or
                ($cp -ge 0x4E00 -and $cp -le 0xA4CF) -or
                ($cp -ge 0xAC00 -and $cp -le 0xD7A3) -or
                ($cp -ge 0xF900 -and $cp -le 0xFAFF) -or
                ($cp -ge 0xFE10 -and $cp -le 0xFE6F) -or
                ($cp -ge 0xFF01 -and $cp -le 0xFF60) -or
                ($cp -ge 0xFFE0 -and $cp -le 0xFFE6) -or
                ($cp -ge 0x20000 -and $cp -le 0x3FFFD)) {
                $total += 2
            } else {
                $total += 1
            }
        }
    }
    return $total
}

function ConvertTo-FzfKeyList([string]$Label) {
    $keys = [System.Collections.Generic.List[string]]::new()
    if (-not $Label.Contains(':')) { return $keys }
    $lhs = ($Label -split ':', 2)[0].Trim()
    $prefix = ''
    foreach ($part in ($lhs -split '/')) {
        $tok = $part.Trim()
        if (-not $tok) { continue }
        $low = $tok.ToLowerInvariant()
        if ($low.StartsWith('alt+')) {
            $prefix = 'alt-'
            $keys.Add('alt-' + $low.Substring(4))
        } elseif ($low.StartsWith('ctrl+')) {
            $prefix = 'ctrl-'
            $keys.Add('ctrl-' + $low.Substring(5))
        } elseif ($low.StartsWith('m-')) {
            $prefix = 'alt-'
            $keys.Add('alt-' + $low.Substring(2))
        } elseif ($low.StartsWith('c-')) {
            $prefix = 'ctrl-'
            $keys.Add('ctrl-' + $low.Substring(2))
        } elseif ($low -match '^f\d+$' -or $low -in @('enter', 'tab', 'esc', 'space')) {
            $prefix = ''
            $keys.Add($low)
        } elseif ($prefix -ne '' -and $low.Length -eq 1) {
            $keys.Add($prefix + $low)
        } else {
            $keys.Add($low)
        }
    }
    return $keys
}

# 1. Load ide.exe and _internal dump-keymap
$ideExe = Join-Path $RootDir '.build\ide.exe'
if (-not (Test-Path -LiteralPath $ideExe -PathType Leaf)) {
    [Console]::Error.WriteLine("Keybind lint error: missing compiled binary at $ideExe")
    exit 1
}

$dumpRaw = (& $ideExe _internal dump-keymap 2>&1) -join "`n"
if ($LASTEXITCODE -ne 0) {
    [Console]::Error.WriteLine("Keybind lint error: ide.exe _internal dump-keymap failed: $dumpRaw")
    exit 1
}
$kmDump = $dumpRaw | ConvertFrom-Json

# 2. CLI --help parity against keymap dump usage_text
$helpRaw = ((& $ideExe --help 2>&1) -join "`n").Replace("`r`n", "`n").TrimEnd()
$expectedHelp = "$($kmDump.usage_text)".Replace("`r`n", "`n").TrimEnd()
if ($helpRaw -cne $expectedHelp) {
    Add-KeybindError 'ide.exe --help output drifted from _internal dump-keymap usage_text'
}

# 3. Zellij config/zellij/config.kdl & setup/lib/Deploy.ps1 bindings
$zellijCfgPath = Join-Path $RootDir 'config\zellij\config.kdl'
if (Test-Path -LiteralPath $zellijCfgPath -PathType Leaf) {
    $zjLines = foreach ($ln in [System.IO.File]::ReadAllLines($zellijCfgPath)) {
        if ($ln.TrimStart().StartsWith('//')) { continue }
        $ln
    }
    $zjNoComments = $zjLines -join "`n"
    $zjKeybindsSection = if ($zjNoComments -match '(?s)(keybinds\s+clear-defaults=true\s*\{.*?)mousebinds\s*\{') {
        $Matches[1]
    } else {
        $zjNoComments
    }

    $forbiddenZjBinds = @(
        'bind "Alt s"', 'bind "Alt S"', 'bind "Alt m"',
        'bind "Alt Left"', 'bind "Alt Right"', 'bind "Alt Up"', 'bind "Alt Down"',
        'bind "Ctrl h"', 'bind "Ctrl j"', 'bind "Ctrl k"', 'bind "Ctrl l"'
    )
    foreach ($fb in $forbiddenZjBinds) {
        if ($zjKeybindsSection.Contains($fb)) {
            Add-KeybindError "config/zellij/config.kdl: forbidden keyboard binding '$fb'"
        }
    }

    $requiredZjKeys = [System.Collections.Generic.List[string]]@(
        'Alt h', 'Alt j', 'Alt k', 'Alt l',
        'Alt w', 'Alt W', 'Alt Shift w',
        'Alt M', 'Alt Shift m',
        'Alt n', 'Alt o', 'Alt u', 'Alt c', 'Alt v',
        'Alt ?', 'F1',
        'Alt q', 'Alt Q',
        'Alt Shift Left', 'Alt Shift Down', 'Alt Shift Up', 'Alt Shift Right',
        'Alt H', 'Alt J', 'Alt K', 'Alt L',
        'Ctrl b'
    )
    foreach ($prop in $kmDump.topbar_role_specs.PSObject.Properties) {
        $spec = $prop.Value
        $requiredZjKeys.Add(("$($spec.focus_chord)".Replace('+', ' ')))
        $requiredZjKeys.Add(("$($spec.park_chord)".Replace('+', ' ')))
    }
    $requiredZjKeys.Add(("$($kmDump.topbar_zoom_chord)".Replace('+', ' ')))

    foreach ($rk in $requiredZjKeys) {
        $pat = 'bind\s+(?:[^\r\n{]*?)"' + [regex]::Escape($rk) + '"'
        if ($zjKeybindsSection -cnotmatch $pat) {
            Add-KeybindError "config/zellij/config.kdl: missing required keyboard binding '$rk'"
        }
    }

    if ($zjKeybindsSection -match '(?s)\btmux\s*\{(?<tmuxBody>.*?)\n    \}') {
        $tmuxBody = $Matches['tmuxBody']
        $requiredTmuxKeys = @('d', 's', 'n', 'o', 'w', 'W', '|', '-', 'z', 'f', 'c', 'v', 'b', 'r', 'R', 'g', 'm', '?', 'q', 'Q')
        foreach ($tk in $requiredTmuxKeys) {
            $tPat = 'bind\s+(?:[^\r\n{]*?)"' + [regex]::Escape($tk) + '"'
            if ($tmuxBody -cnotmatch $tPat) {
                Add-KeybindError "config/zellij/config.kdl (tmux mode): missing prefix binding '$tk'"
            }
        }
    } else {
        Add-KeybindError 'config/zellij/config.kdl: missing tmux prefix mode block'
    }
} else {
    Add-KeybindError 'config/zellij/config.kdl: file missing'
}

$deployPath = Join-Path $RootDir 'setup\lib\Deploy.ps1'
if (Test-Path -LiteralPath $deployPath -PathType Leaf) {
    $deployRaw = [System.IO.File]::ReadAllText($deployPath)
    if ($deployRaw -notmatch '\$wasmRoleBinds[\s\S]*?toggle:ai' -or
        $deployRaw -notmatch '\$fallbackRoleBinds[\s\S]*?"toggle"\s+"ai"' -or
        $deployRaw -notmatch 'bind "Alt E"' -or
        $deployRaw -notmatch 'bind "Alt T"') {
        Add-KeybindError 'setup/lib/Deploy.ps1: Deploy-ZellijConfig missing Alt A/E/T or toggle:ai role parity'
    }
}

# 4. Rust WASM top bar (plugin/ws-bar/src/render.rs) parity
$renderRsPath = Join-Path $RootDir 'plugin\ws-bar\src\render.rs'
if (Test-Path -LiteralPath $renderRsPath -PathType Leaf) {
    $renderRaw = [System.IO.File]::ReadAllText($renderRsPath)
    foreach ($prop in $kmDump.topbar_role_specs.PSObject.Properties) {
        $spec = $prop.Value
        foreach ($token in @("($($spec.focus_chord))", "[$($spec.park_chord)]")) {
            if (-not $renderRaw.Contains($token)) {
                Add-KeybindError "plugin/ws-bar/src/render.rs: missing role hint '$token'"
            }
        }
    }
    foreach ($reqBar in @("($($kmDump.topbar_zoom_chord))", '(Alt+w)', 'Monitor (Alt+M)', 'Help (Alt+?)')) {
        if (-not $renderRaw.Contains($reqBar)) {
            Add-KeybindError "plugin/ws-bar/src/render.rs: missing hint '$reqBar'"
        }
    }
    foreach ($staleBar in @('(Alt+s)', 'Monitor (Alt+m)')) {
        if ($renderRaw.Contains($staleBar)) {
            Add-KeybindError "plugin/ws-bar/src/render.rs: stale conflicted hint '$staleBar'"
        }
    }
}

# 5. Windows Terminal pass-through parity
$forbiddenWtKeys = @('ctrl+c', 'ctrl+v', 'alt+h', 'alt+j', 'alt+k', 'alt+l', 'alt+w', 'alt+z', 'alt+n', 'alt+o', 'alt+a', 'alt+e', 'alt+t', 'alt+m', 'alt+q')
foreach ($wtRel in @('config\terminal\settings.json', 'config\terminal\windows-settings.json')) {
    $wtFull = Join-Path $RootDir $wtRel
    if (-not (Test-Path -LiteralPath $wtFull -PathType Leaf)) { continue }
    $wtRaw = [System.IO.File]::ReadAllText($wtFull)
    foreach ($wk in $forbiddenWtKeys) {
        if ($wtRaw -match ('"' + [regex]::Escape($wk) + '"')) {
            Add-KeybindError "${wtRel}: binding '$wk' conflicts with Zellij Alt+* pass-through"
        }
    }
}

# 6. Go TUI keymap, switcher & theme picker parity
foreach ($act in $kmDump.actions) {
    $aid = "$($act.action_id)"
    $boundSet = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
    if ($act.fzf_keys) {
        foreach ($fk in $act.fzf_keys) { [void]$boundSet.Add("$fk") }
    }
    if ($act.fzf_expect) {
        foreach ($fe in $act.fzf_expect) { [void]$boundSet.Add("$fe") }
    }

    foreach ($lblField in @('full_label', 'compact_label', 'tiny_label')) {
        $lbl = "$($act.$lblField)"
        if (-not $lbl.Contains(':')) {
            Add-KeybindError "keymap.go: $aid.$lblField ('$lbl') missing ':' separator"
            continue
        }
        $parsedKeys = ConvertTo-FzfKeyList -Label $lbl
        if ($parsedKeys.Count -eq 0) {
            Add-KeybindError "keymap.go: $aid.$lblField ('$lbl') has no recognizable key chord"
        }
        foreach ($pk in $parsedKeys) {
            if (-not $boundSet.Contains($pk)) {
                Add-KeybindError "keymap.go: $aid.$lblField ('$lbl') advertises '$pk' not bound in fzf_keys/fzf_expect"
            }
        }
    }

    $fullLbl = "$($act.full_label)"
    if ($fullLbl -match '(?<![A-Za-z0-9])(M-|C-)') {
        Add-KeybindError "keymap.go: $aid.full_label ('$fullLbl') must use Alt+/Ctrl+ notation"
    }
    foreach ($shortField in @('compact_label', 'tiny_label')) {
        $sl = "$($act.$shortField)"
        if ($sl.Contains('Alt+') -or $sl.Contains('Ctrl+')) {
            Add-KeybindError "keymap.go: $aid.$shortField ('$sl') must use compact M-/C- notation"
        }
    }
}

foreach ($prop in $kmDump.footers.PSObject.Properties) {
    $pw = [int]$prop.Name
    $ftr = "$($prop.Value)"
    $budget = [Math]::Max(10, ($pw - 2) - 4)
    $visW = Get-VisibleCellWidth -Text $ftr
    if ($visW -gt $budget) {
        Add-KeybindError "keymap.go: footer overflow at pane_w=$pw (width=$visW > budget=$budget): '$ftr'"
    }
    $hasLongMod = ($ftr -match '(Alt\+|Ctrl\+)')
    $hasShortMod = ($ftr -match '(?<![A-Za-z0-9])(M-|C-)')
    if ($hasLongMod -and $hasShortMod) {
        Add-KeybindError "keymap.go: mixed modifier notation in footer at pane_w=${pw}: '$ftr'"
    }
    foreach ($seg in ($ftr.Trim() -split [regex]::Escape(" $midDot "))) {
        if (-not $seg.Contains(':')) {
            Add-KeybindError "keymap.go: malformed footer token '$seg' at pane_w=$pw"
        }
    }
    if ($pw -ge 46 -and -not $ftr.Contains('F1:')) {
        Add-KeybindError "keymap.go: F1 help dropped from footer at pane_w=$pw"
    }
}

if ("$($kmDump.open_dir_prompt)" -cne 'Open IDE > ') {
    Add-KeybindError "keymap.go: expected open_dir_prompt='Open IDE > ', got '$($kmDump.open_dir_prompt)'"
}
if ("$($kmDump.switcher_abort_key)" -cne 'alt-w') {
    Add-KeybindError "keymap.go: expected switcher_abort_key='alt-w', got '$($kmDump.switcher_abort_key)'"
}
if ("$($kmDump.monitor_chord)" -cne 'Alt+Shift+M') {
    Add-KeybindError "keymap.go: expected monitor_chord='Alt+Shift+M', got '$($kmDump.monitor_chord)'"
}
if ("$($kmDump.jump_waiting_chord)" -cne 'Alt+Shift+W') {
    Add-KeybindError "keymap.go: expected jump_waiting_chord='Alt+Shift+W', got '$($kmDump.jump_waiting_chord)'"
}
if ("$($kmDump.agent_subagent_key)" -cne 'Alt+g') {
    Add-KeybindError "keymap.go: expected agent_subagent_key='Alt+g', got '$($kmDump.agent_subagent_key)'"
}

$switcherPath = Join-Path $RootDir 'internal\launcher\switcher.go'
if (Test-Path -LiteralPath $switcherPath -PathType Leaf) {
    $switcherRaw = [System.IO.File]::ReadAllText($switcherPath)
    foreach ($reqSym in @('keymap.SessionsExpectSpec()', 'keymap.SwitcherAbortKey', 'keymap.FormatSessionsFooter')) {
        if (-not $switcherRaw.Contains($reqSym)) {
            Add-KeybindError "internal/launcher/switcher.go: missing '$reqSym'"
        }
    }
    foreach ($act in $kmDump.actions) {
        if (-not $act.fzf_keys) { continue }
        foreach ($fk in $act.fzf_keys) {
            if ($fk -in @('enter', 'tab')) { continue }
            if ($fk -eq "$($kmDump.switcher_abort_key)") {
                if (-not $switcherRaw.Contains('keymap.SwitcherAbortKey + ":abort"')) {
                    Add-KeybindError "internal/launcher/switcher.go: abort key '$fk' not bound via keymap.SwitcherAbortKey"
                }
                continue
            }
            $escFk = [regex]::Escape("$fk")
            if ($switcherRaw -notmatch ("(--bind=|,)${escFk}:")) {
                Add-KeybindError "internal/launcher/switcher.go: keymap action '$($act.action_id)' key '$fk' not bound in fzf args"
            }
        }
    }
}

$launcherDir = Join-Path $RootDir 'internal\launcher'
if (Test-Path -LiteralPath $launcherDir -PathType Container) {
    $launcherRaw = (@(Get-ChildItem -LiteralPath $launcherDir -Filter '*.go' -File |
        Where-Object { -not $_.Name.EndsWith('_test.go') } |
        ForEach-Object { [System.IO.File]::ReadAllText($_.FullName) })) -join "`n"
    foreach ($reqSym in @('CreateWSFlipOpenKey', 'CreateWSLayoutKey', 'DirPickerFlipNewKey')) {
        if (-not $launcherRaw.Contains($reqSym)) {
            Add-KeybindError "internal/launcher/: missing '$reqSym' keymap integration"
        }
    }
}

$themePreviewPath = Join-Path $RootDir 'libexec\theme\Preview.ps1'
if (Test-Path -LiteralPath $themePreviewPath -PathType Leaf) {
    $tpRaw = [System.IO.File]::ReadAllText($themePreviewPath)
    $pickerBody = if ($tpRaw -match '(?s)function Invoke-FzfThemePicker.*$') { $Matches[0] } else { $tpRaw }
    if (-not $pickerBody.Contains('--border-label-pos=bottom') -or -not $pickerBody.Contains('resize:refresh-preview')) {
        Add-KeybindError 'libexec/theme/Preview.ps1: theme picker must use bottom --border-label and resize:refresh-preview'
    }
    if ($pickerBody.Contains('--header=')) {
        Add-KeybindError 'libexec/theme/Preview.ps1: theme picker must not pass --header='
    }
}

# 7. Neovim, _vimrc, AI hooks & user docs dual-representation parity
$nvimIdePath = Join-Path $RootDir 'config\nvim\lua\solarized\ide.lua'
if (Test-Path -LiteralPath $nvimIdePath -PathType Leaf) {
    $nvimIdeRaw = [System.IO.File]::ReadAllText($nvimIdePath)
    foreach ($reqMap in @(
        '<M-w>', '<M-W>', '<M-M>', '<M-n>', '<M-o>',
        '<M-a>', '<M-e>', '<M-t>', '<M-A>', '<M-E>', '<M-T>',
        '<M-H>', '<M-J>', '<M-K>', '<M-L>', '<M-?>', '<M-q>', '<M-Q>'
    )) {
        if (-not $nvimIdeRaw.Contains($reqMap)) {
            Add-KeybindError "config/nvim/lua/solarized/ide.lua: missing mapping '$reqMap'"
        }
    }
    foreach ($badMap in @('<M-s>', '<M-S>', '<M-m>')) {
        if ($nvimIdeRaw.Contains($badMap)) {
            Add-KeybindError "config/nvim/lua/solarized/ide.lua: forbidden conflicted mapping '$badMap'"
        }
    }
    if ($nvimIdeRaw -match 'map\("v",' -or $nvimIdeRaw -match 'map\(\{[^}]*"v"[^}]*\}') {
        Add-KeybindError 'config/nvim/lua/solarized/ide.lua: use "x" mode instead of "v" to preserve Select-mode snippets'
    }
}

$nvimKmPath = Join-Path $RootDir 'config\nvim\lua\solarized\keymaps.lua'
if (Test-Path -LiteralPath $nvimKmPath -PathType Leaf) {
    $nvimKmRaw = [System.IO.File]::ReadAllText($nvimKmPath)
    foreach ($reqKm in @('<C-h>', '<C-j>', '<C-k>', '<C-l>', '<M-h>', '<M-j>', '<M-k>', '<M-l>', '<Home>', '<kHome>', '<leader>w', '<leader>h', '<leader>e', '<leader>E')) {
        if (-not $nvimKmRaw.Contains($reqKm)) {
            Add-KeybindError "config/nvim/lua/solarized/keymaps.lua: missing mapping '$reqKm'"
        }
    }
}

$proseDocParts = [System.Collections.Generic.List[string]]::new()
foreach ($rel in @('README.md', 'docs\ide-guide.md', 'docs\customization.md')) {
    $full = Join-Path $RootDir $rel
    if (Test-Path -LiteralPath $full -PathType Leaf) {
        $proseDocParts.Add([System.IO.File]::ReadAllText($full))
    }
}
$tableDocParts = [System.Collections.Generic.List[string]]::new()
foreach ($rel in @('docs\reference.md', 'README.md')) {
    $full = Join-Path $RootDir $rel
    if (Test-Path -LiteralPath $full -PathType Leaf) {
        $tableDocParts.Add([System.IO.File]::ReadAllText($full))
    }
}
$docProse = (@($proseDocParts | ForEach-Object { $_ -split "`n" } | Where-Object { -not $_.Trim().StartsWith('|') })) -join "`n"
$docTables = (@($tableDocParts | ForEach-Object { $_ -split "`n" } | Where-Object { $_.Trim().StartsWith('|') })) -join "`n"

$nvimLeaderSet = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::Ordinal)
$nvimLuaFiles = [System.Collections.Generic.List[string]]::new()
$solLuaDir = Join-Path $RootDir 'config\nvim\lua\solarized'
if (Test-Path -LiteralPath $solLuaDir -PathType Container) {
    foreach ($f in (Get-ChildItem -LiteralPath $solLuaDir -Filter '*.lua' -File | Sort-Object Name)) {
        $nvimLuaFiles.Add($f.FullName)
    }
}
$ftLuaDir = Join-Path $RootDir 'config\nvim\ftplugin'
if (Test-Path -LiteralPath $ftLuaDir -PathType Container) {
    foreach ($f in (Get-ChildItem -LiteralPath $ftLuaDir -Filter '*.lua' -File | Sort-Object Name)) {
        $nvimLuaFiles.Add($f.FullName)
    }
}
foreach ($lf in $nvimLuaFiles) {
    $relLf = $lf.Substring($RootDir.Length).TrimStart('\', '/').Replace('\', '/')
    $nonComment = (@([System.IO.File]::ReadAllLines($lf) | Where-Object { -not $_.TrimStart().StartsWith('--') })) -join "`n"
    foreach ($m in [regex]::Matches($nonComment, '[''"]<leader>([^''"]+)[''"]')) {
        $lbl = 'Space ' + $m.Groups[1].Value
        [void]$nvimLeaderSet.Add($lbl)
        if (-not $docProse.Contains($lbl) -or -not $docTables.Contains($lbl)) {
            Add-KeybindError "${relLf}: Neovim leader mapping '$lbl' missing dual representation in user docs"
        }
    }
}

$vimrcPath = Join-Path $RootDir 'config\vim\_vimrc'
if (Test-Path -LiteralPath $vimrcPath -PathType Leaf) {
    $vimrcRaw = [System.IO.File]::ReadAllText($vimrcPath)
    foreach ($rv in @('<Space>w', '<Space>h', '<M-h>', '<M-j>', '<M-k>', '<M-l>', '<Home>', 'set nomodeline')) {
        if (-not $vimrcRaw.Contains($rv)) {
            Add-KeybindError "config/vim/_vimrc: missing core mapping/setting '$rv'"
        }
    }
}

$hooksPath = Join-Path $RootDir 'setup\modules\75-AiHooks.ps1'
if (Test-Path -LiteralPath $hooksPath -PathType Leaf) {
    $hooksRaw = [System.IO.File]::ReadAllText($hooksPath)
    foreach ($rh in @('subagent.jump_to_waiting', 'alt+g', 'chat:thinkingToggle', 'meta+t')) {
        if (-not $hooksRaw.Contains($rh)) {
            Add-KeybindError "setup/modules/75-AiHooks.ps1: missing reconciliation key '$rh'"
        }
    }
    if ($docProse.ToLowerInvariant().IndexOf('alt+g') -lt 0 -or $docTables.ToLowerInvariant().IndexOf('alt+g') -lt 0) {
        Add-KeybindError "setup/modules/75-AiHooks.ps1: 'alt+g' override missing dual representation in user docs"
    }
}

# 8. ide.exe keys cheatsheet runtime bounds & modifier uniformity
$savedEnv = @{}
foreach ($ev in @('IDE_KEYS_STYLE', 'IDE_KEYS_NO_WAIT', 'IDE_NERD_FONTS', 'IDE_ASCII', 'TERM', 'NO_COLOR', 'ZELLIJ', 'ZELLIJ_SESSION_NAME')) {
    $savedEnv[$ev] = [Environment]::GetEnvironmentVariable($ev, 'Process')
}
try {
    $env:IDE_KEYS_NO_WAIT = '1'
    $env:IDE_ASCII = '0'
    $env:TERM = 'xterm-256color'
    $env:NO_COLOR = '1'
    Remove-Item Env:\ZELLIJ -ErrorAction SilentlyContinue
    Remove-Item Env:\ZELLIJ_SESSION_NAME -ErrorAction SilentlyContinue

    $tiers = @(
        @{ Style = 'spacious'; MaxLines = 30; MaxCols = 104 },
        @{ Style = 'compact';  MaxLines = 22; MaxCols = 76 }
    )
    $reqPhrases = @('Alt+w', 'Alt+Shift+W', 'Alt+Shift+M', 'Alt+Shift+Arrows', 'Alt+g', 'Alt+n', 'Alt+o', 'Space gs / a / t', 'Space a / A (Vis)')
    $advertisedLeaders = @('Space ff', 'Space fg', 'Space gs', 'Space m', 'Space e', 'Space E', 'Space a', 'Space A', 'Space il', 'Space if', 'Space ia', 'Space id')

    foreach ($tier in $tiers) {
        foreach ($nf in @('1', '0')) {
            $env:IDE_KEYS_STYLE = $tier.Style
            $env:IDE_NERD_FONTS = $nf
            $rawLines = @(& $ideExe keys 2>&1)
            if ($LASTEXITCODE -ne 0) {
                Add-KeybindError "ide.exe keys ($($tier.Style), nf=$nf): exited with status $LASTEXITCODE"
                continue
            }
            $plainLines = @($rawLines | ForEach-Object { $sgrRegex.Replace("$_", '') })
            if ($plainLines.Count -gt $tier.MaxLines) {
                Add-KeybindError "ide.exe keys ($($tier.Style), nf=$nf): $($plainLines.Count) lines exceeds $($tier.MaxLines)-line budget"
            }
            for ($li = 0; $li -lt $plainLines.Count; $li++) {
                $ln = $plainLines[$li]
                $vw = Get-VisibleCellWidth -Text $ln
                if ($vw -gt $tier.MaxCols) {
                    Add-KeybindError "ide.exe keys ($($tier.Style), nf=$nf) line $($li + 1): width $vw exceeds $($tier.MaxCols)-col budget: '$ln'"
                }
                if ($nf -eq '1' -and $ln -match '(?<![A-Za-z0-9])(M-|C-|Pfx\+)') {
                    Add-KeybindError "ide.exe keys ($($tier.Style)) line $($li + 1): non-uniform modifier '$($Matches[0])' in '$ln'"
                }
            }
            $joined = $plainLines -join "`n"
            if ($nf -eq '1' -and -not $joined.Contains($sessionGlyph)) {
                Add-KeybindError "ide.exe keys ($($tier.Style)): IDE_NERD_FONTS=1 stripped Nerd Font header icon"
            }
            if ($nf -eq '0' -and $joined.Contains($sessionGlyph)) {
                Add-KeybindError "ide.exe keys ($($tier.Style)): IDE_NERD_FONTS=0 leaked Nerd Font header icon"
            }
            if ($nf -eq '1') {
                foreach ($rp in $reqPhrases) {
                    if (-not $joined.Contains($rp)) {
                        Add-KeybindError "ide.exe keys ($($tier.Style)): missing required entry '$rp'"
                    }
                }
                if ($nvimLeaderSet.Count -gt 0) {
                    foreach ($rl in $advertisedLeaders) {
                        if (-not $nvimLeaderSet.Contains($rl)) {
                            Add-KeybindError "ide.exe keys: cheatsheet advertises '$rl' not found in Neovim lua"
                        }
                    }
                }
            }
        }
    }
} finally {
    foreach ($ev in $savedEnv.Keys) {
        if ($null -eq $savedEnv[$ev]) {
            [Environment]::SetEnvironmentVariable($ev, $null, 'Process')
        } else {
            [Environment]::SetEnvironmentVariable($ev, $savedEnv[$ev], 'Process')
        }
    }
}

if ($errors.Count -gt 0) {
    foreach ($e in $errors) {
        [Console]::Error.WriteLine("Keybind lint error: $e")
    }
    exit 1
}
exit 0
