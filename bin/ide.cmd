@echo off
setlocal

set "BIN_DIR=%~dp0"
for %%I in ("%BIN_DIR%..") do set "REPO_DIR=%%~fI"
set "IDE_EXE=%REPO_DIR%\.build\ide.exe"

if exist "%IDE_EXE%" goto :exec_ide

where pwsh >nul 2>nul
if %ERRORLEVEL% EQU 0 (
    pwsh -NoProfile -ExecutionPolicy Bypass -File "%REPO_DIR%\setup\modules\45-GoBins.ps1" -RepoRoot "%REPO_DIR%" >nul 2>nul
) else (
    powershell -NoProfile -ExecutionPolicy Bypass -File "%REPO_DIR%\setup\modules\45-GoBins.ps1" -RepoRoot "%REPO_DIR%" >nul 2>nul
)

if exist "%IDE_EXE%" goto :exec_ide
echo Error: Native 'ide' binary ("%IDE_EXE%") is not built and could not be built automatically. Run 'setup.ps1' or 'setup\modules\45-GoBins.ps1'. 1>&2
exit /b 1

:exec_ide
set "IDE_SELF=%~f0"
"%IDE_EXE%" %*
exit /b %ERRORLEVEL%
