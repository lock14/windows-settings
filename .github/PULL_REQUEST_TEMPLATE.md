## Summary

Explain the problem or limitation in the prior code and why this design was chosen.

## Architecture and safety checklist

- [ ] **Portability and zero personal paths**: Uses canonical environment variables (`$HOME`, `$env:LOCALAPPDATA`, `$env:APPDATA`, `$PROFILE`) and `Join-Path`; contains zero hardcoded personal paths.
- [ ] **Line-ending discipline**: `.ps1`, `.psm1`, `.psd1`, `.cmd`, `.bat`, and `.doskey` use `CRLF`; `.go`, `go.mod`, `.md`, `.json`, `.kdl`, `.yml`, `.yaml`, `.toml`, `.lock`, `.rs`, `.lua`, `.scm`, `.theme`, `.txt`, and `LICENSE` use `LF`.
- [ ] **Idempotency, backups, and dry-run**: Provisioning, theme, IDE, and update mutations preserve unrelated user settings, create `.bak_<timestamp>` backups only when content differs, and honor `-DryRun` or `--dry-run`.
- [ ] **Dual-execution and shell parity**: Any `bin/` utility changes keep `<name>.ps1`, `<name>.cmd`, PowerShell wrappers, tab completions, and `cmd.exe` `doskey` macros synchronized.
- [ ] **Shell startup performance**: Introduces zero `Get-ChildItem -Recurse` traversals, `Get-Command` `PATH` scans, or synchronous child-process spawns on the `WindowsSettings` module import path.
- [ ] **Universal color contract**: Any theme, syntax, or query updates adhere to the 3-tier semantic color contract across all 22 palettes.

## Verification

- [ ] Ran `gofmt -l cmd internal`, `go vet ./...`, `revive -set_exit_status -config revive.toml ./...`, and `go test -race -shuffle=on -count=1 ./...`.
- [ ] Ran `pwsh -NoProfile -File ./bin/theme.ps1 --check-assets`, `Invoke-DocLint.ps1`, `Invoke-KeybindLint.ps1`, and `Invoke-ScriptAnalyzer`.
- [ ] Ran `$env:STRICT_TESTS = '1'; $null | pwsh -NoProfile -File ./tests/test_settings.ps1` with zero skips and zero failures.
- [ ] Updated and synchronized documentation (`README.md`, `docs/*.md`, `CONTRIBUTING.md`, `AGENTS.md`).
