<#
.SYNOPSIS
    Master automated validation runner for windows-settings.
.DESCRIPTION
    Executes all 8 modular test suites under tests/suites/ (or a filtered subset
    when a suite name such as 'theme', 'ide', 'nvim', 'doclint', or 'setup' is passed).
#>
[Diagnostics.CodeAnalysis.SuppressMessageAttribute('PSAvoidGlobalVars', '', Justification = 'Suite 04 explicitly verifies prior global:LASTEXITCODE handling')]
param(
    [Parameter(Position = 0)]
    [string]$Suite = '',

    [Parameter(ValueFromPipeline = $true, DontShow = $true)]
    [object]$InputObject = $null
)

process {
    $null = $InputObject
}

end {
    $ErrorActionPreference = 'Stop'
    $ScriptDir = $PSScriptRoot
    $RootDir = Split-Path -Parent $ScriptDir
    $SuitesDir = Join-Path $ScriptDir 'suites'
    Write-Verbose "Running suites against repository root: $RootDir"

    $script:TestsPassed = 0
    $script:TestsSkipped = 0
    $script:TestsFailed = 0

    function Add-TestPass([string]$Name) {
        Write-Host "  [PASS] $Name" -ForegroundColor Green
        $script:TestsPassed++
    }

    function Add-TestFail([string]$Name, [string]$Reason) {
        Write-Host "  [FAIL] $Name" -ForegroundColor Red
        Write-Host "         $Reason" -ForegroundColor DarkRed
        $script:TestsFailed++
    }

    function Add-TestSkip([string]$Name, [string]$Tag = '', [string]$Reason = '') {
        $isStrict = ($env:STRICT_TESTS -eq '1') -or ($env:CI -eq 'true')
        if ($isStrict) {
            $allowedTags = if ($env:ALLOWED_TEST_SKIPS) {
                @($env:ALLOWED_TEST_SKIPS -split ',' | ForEach-Object { $_.Trim().ToLowerInvariant() } | Where-Object { $_ })
            } else {
                @()
            }
            $tagLow = $Tag.Trim().ToLowerInvariant()
            $allowed = ($tagLow -ne '') -and (($allowedTags -contains $tagLow) -or ($allowedTags -contains 'all'))
            if (-not $allowed) {
                $hint = if ($Tag) { " (set ALLOWED_TEST_SKIPS=$Tag to permit)" } else { '' }
                Add-TestFail $Name "Unexpected skip in CI/STRICT_TESTS mode: $Reason$hint"
                return
            }
        }
        $suffix = if ($Reason) { " ($Reason)" } else { '' }
        Write-Host "  [SKIP] $Name$suffix" -ForegroundColor DarkYellow
        $script:TestsSkipped++
    }

    $env:WS_TEST_MODE = '1'
    $env:WINDOWS_SETTINGS_PRESERVE_BUILD = '1'

    Write-Host '========================================' -ForegroundColor Cyan
    Write-Host 'Running windows-settings Test Suite     ' -ForegroundColor Cyan
    Write-Host '========================================' -ForegroundColor Cyan

    $suiteSpecs = @(
        @{ File = '01-Syntax.ps1';              Tags = @('1', 'syntax') },
        @{ File = '02-AssetsAndGovernance.ps1'; Tags = @('2', 'assets', 'doclint', 'docs', 'theme', 'keybind', 'keybinds') },
        @{ File = '03-ModuleAndNeovim.ps1';     Tags = @('3', 'module', 'nvim', 'vim', 'env') },
        @{ File = '04-CliThemeAndIde.ps1';      Tags = @('4', 'bin', 'cli', 'theme', 'ide') },
        @{ File = '05-GitGuards.ps1';           Tags = @('5', 'git') },
        @{ File = '06-CompletionsAndPrompt.ps1'; Tags = @('6', 'completions', 'prompt', 'omp') },
        @{ File = '07-HygieneAndWrappers.ps1';  Tags = @('7', 'hygiene', 'wrappers', 'eol') },
        @{ File = '08-SetupAndHooks.ps1';       Tags = @('8', 'setup', 'hooks', 'uninstall') }
    )

    $filter = $Suite.Trim().ToLowerInvariant()
    $matchedAny = $false
    foreach ($spec in $suiteSpecs) {
        if ($filter -and ($spec.Tags -notcontains $filter) -and ($spec.File.ToLowerInvariant() -notlike "*$filter*")) {
            continue
        }
        $matchedAny = $true
        $suitePath = Join-Path $SuitesDir $spec.File
        if (Test-Path -LiteralPath $suitePath -PathType Leaf) {
            . $suitePath
        } else {
            Add-TestFail "Suite missing: $($spec.File)" "File not found at $suitePath"
        }
    }

    if (-not $matchedAny) {
        Write-Error "Unknown test suite filter '$Suite' (expected: syntax, assets, doclint, module, nvim, theme, ide, git, completions, hygiene, or setup)."
        exit 1
    }

    Write-Host "`n========================================" -ForegroundColor Cyan
    Write-Host ("Test Summary: {0} Passed, {1} Skipped, {2} Failed" -f $script:TestsPassed, $script:TestsSkipped, $script:TestsFailed) -ForegroundColor $(if ($script:TestsFailed -eq 0) { 'Green' } else { 'Red' })
    Write-Host '========================================' -ForegroundColor Cyan

    if ($script:TestsFailed -gt 0) {
        exit 1
    }
    exit 0
}
