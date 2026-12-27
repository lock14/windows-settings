# =============================================================
# Suite 1: PowerShell AST Syntax Validation
# =============================================================
Write-Host "`n[1/8] Checking PowerShell Scripts & Module Syntax..." -ForegroundColor Yellow

$psFiles = Get-ChildItem -Path $RootDir -Recurse -Include '*.ps1', '*.psm1', '*.psd1' |
    Where-Object { $_.FullName -notmatch '[\\/](\.git|\.build|tests[\\/]temp|plugin[\\/]ws-bar[\\/]target)[\\/]' }

foreach ($file in $psFiles) {
    $parseErrors = $null
    $tokens = $null
    [System.Management.Automation.Language.Parser]::ParseFile($file.FullName, [ref]$tokens, [ref]$parseErrors) | Out-Null
    $relName = $file.FullName.Substring($RootDir.Length).TrimStart('\', '/').Replace('\', '/')
    if ($parseErrors.Count -eq 0) {
        Add-TestPass "Syntax valid: $relName"
    } else {
        $msg = ($parseErrors | ForEach-Object { $_.Message }) -join '; '
        Add-TestFail "Syntax invalid: $relName" $msg
    }
}

$pssaCmd = Get-Command Invoke-ScriptAnalyzer -ErrorAction SilentlyContinue
if ($pssaCmd) {
    $pssaSettings = Join-Path $RootDir 'PSScriptAnalyzerSettings.psd1'
    $pssaResults = @(Invoke-ScriptAnalyzer -Path $RootDir -Recurse -Settings $pssaSettings)
    if ($pssaResults.Count -eq 0) {
        Add-TestPass 'PSScriptAnalyzer passed with zero errors or warnings'
    } else {
        $pssaSummary = ($pssaResults | ForEach-Object { "$($_.ScriptName):$($_.Line) [$($_.RuleName)] $($_.Message)" }) -join '; '
        Add-TestFail 'PSScriptAnalyzer static analysis' $pssaSummary
    }
} else {
    Add-TestSkip -Name 'PSScriptAnalyzer static analysis' -Tag 'pssa' -Reason 'PSScriptAnalyzer module not installed'
}
