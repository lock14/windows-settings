# Agent guidelines and repository architecture for windows-settings

This repository provides automated workstation provisioning, dotfiles, a 22-theme 24-bit TrueColor palette engine, a
compiled zero-dependency Go `ide.exe` workspace manager over Zellij `0.46+`, and shell environments across PowerShell
7+, Oh My Posh, Neovim, Command Prompt (`cmd.exe`), and Windows Terminal on Windows 10 and Windows 11.

Any AI agent modifying this repository must follow the invariants below and consult the linked specifications:

- [Visual precision and semantic color architecture](docs/color-architecture.md): Solarized Dark 14-slot palette,
  22-theme rules, Universal semantic color contract, Pillars I to IX, and Tree-sitter or Sublime syntax rules.
- [IDE workspace, multiplexer, and portable shell architecture](docs/ide-architecture.md): Frameless Zellij `0.46+`
  geometry, `ws-bar` WASM shelf, zero-dependency Go `ide.exe` with pure-stdlib Win32 Named Pipe MsgPack-RPC, `fzf`
  fleet switcher, hook-only `OSC 7501` AI state machine, and portable `_vimrc` and `autorun.cmd` contracts.
- [Monospace TUI design standard and project rules](.agents/rules/monospace-tui.md): Self-contained responsive
  `90`-column versus `80×24` breakpoints, width-fitted footers, calm `BASE01` borders, 4-tier color degradation, and
  Nerd Font fallback (paired with [mono-tui-design](.agents/skills/mono-tui-design/SKILL.md) and
  [mono-tui-audit](.agents/skills/mono-tui-audit/SKILL.md)).
- [Documentation architecture and technical writing style](docs/writing-style.md): Diátaxis multi-doc layout, dual
  representation, non-accretion, typography restraint, and PowerShell backtick-escaping discipline.

## 1. Non-negotiable core invariants and guardrails

| Rule | Invariant | Description |
| :--- | :--- | :--- |
| Never | No hardcoded personal paths or internal names | Never commit personal paths (`C:\Users\<username>\`, `/Users/<username>/`, `/home/<username>/`) or company-internal hostnames or product names. Use `$HOME`, `$env:USERPROFILE`, `$env:LOCALAPPDATA`, `$env:APPDATA`, `$PROFILE`, `Join-Path`, and `Split-Path`. |
| Never | No CRLF, LF, or BOM violations | Enforce via `.gitattributes`: `.ps1`, `.psm1`, `.psd1`, `.cmd`, `.bat`, and `.doskey` strictly use `CRLF`; `.go`, `go.mod`, `.md`, `.json`, `.kdl`, `.yml`, `.yaml`, `.toml`, `.lock`, `.rs`, `.lua`, `.scm`, `.theme`, `.tmTheme`, `.sublime-syntax`, `.gitconfig`, `.conf`, `.txt`, and `LICENSE` strictly use `LF`. Use `[char]0x...` escapes in non-BOM `.ps1` files. |
| Never | No destructive overwrites, non-idempotency, or missing dry-run | Create `.bak_<timestamp>` backups before modifying changed user files, deploy Windows Terminal fragments non-destructively, keep GUI apps opt-in (`-Gui`), set `$ErrorActionPreference = 'Stop'`, and honor `-DryRun` or `--dry-run` across `setup.ps1`, `bootstrap.ps1`, `bin/{theme,ide,update-system}.ps1`. |
| Never | No Go external dependencies or retired PowerShell IDE library | Keep `go.mod` strictly zero-dependency (no `require`, no `go.sum`). Build `.build/ide.exe` via `setup/modules/45-GoBins.ps1` from `cmd/ide/` and 17 `internal/*/` packages. Do not recreate the retired PowerShell IDE library directory. |
| Never | No legacy CLI shims, shadowed variables, or unguarded Git ops | Remove obsolete flags cleanly; never shadow PowerShell automatic variables (`$args`, `$input`, `$Host`, `$HOME`, `$PID`, `$PROFILE`, `$Error`, `$Matches`, `$PSItem`); keep `gprune` to `-d` and require confirmation for `gpurge`; refuse renaming `main` or `master` in `guser-branch`; verify clean trees in `gsync`. |
| Never | No recursive startup scans, sync spawns, or alias collisions | Keep `$PROFILE` to 1 line targeting sub-10ms warm startup. Never run `Get-ChildItem -Recurse` or `Get-Command` `PATH` scans during module load; rely on caches in `$HOME\.cache\{powershell,windows-settings}\` and `%LOCALAPPDATA%\cmd\`. Leave `cat` un-aliased for `uutils` `cat.exe`. |
| Never | No EOL Java releases | Provision active Java LTS releases (`java = "lts"`) via `mise.toml` and `mise.lock` (guarded in `bin/update-system.ps1` via `WINDOWS_SETTINGS_UPDATE_LOCK=1`). Never target Java 8 or 11. |
| Never | No semantic color or syntax contract violations | Keep qualifiers and factory calls in `BASE0`; never fracture compound tokens; keep `YELLOW` exclusive to control flow; keep `bold = false` on Markdown headings; keep TOML `[table]` Blue, `key =` Green, and timestamps Magenta; keep `.ps1`/`.psm1`/`.psd1` in `BASE0` in `LS_COLORS`. |
| Never | No Tree-sitter, LSP, or headless Neovim traps | Guard contextual keywords, avoid `@none` resets, supersede upstream `url` metadata across the 13 base `.scm` queries without `;; extends` and never duplicate `queries/` and `after/queries/` (43 queries total), use `#set! priority 130` on compound leaves, set `fg = "NONE"` on `DiagnosticUnderline*`, and run headless Neovim with `-i NONE` and `GIT_DEFAULT_REF_FORMAT=files`. |
| Never | No root `Ctrl+hjkl` steals, tray daemons, or remapped `:q` | Keep `Ctrl+hjkl` internal to Neovim splits (`Alt+hjkl` universal), keep Zellij attention in-terminal (`tray_icon false`, `desktop_notifications` disabled, `track_commands false`, `attention_muted=true` on `Editor`, `zellij terminal --standalone` for `--desktop`), drive AI state via `ide state` and `ide ack` (`setup/modules/75-AiHooks.ps1`), and never remap `:q`, `:wq`, `:qa`, or `:wqa`. |
| Never | No duplicate agent files, scratch clutter, or unescaped backticks | Keep a single root `AGENTS.md` (<=150 lines, <24 KB; no `CLAUDE.md`, `.agents/AGENTS.md`, or retired LLM index file). Never commit `target/`, `*.wasm`, `.build/`, or `.bak*`. Never pass Markdown backticks inside `"..."` in PowerShell; use `--body-file`, `git commit -F`, or `@' ... '@`. |
| Always | Dual-execution binaries and standalone `_vimrc` and `autorun.cmd` parity | Every `bin/` tool ships `<name>.ps1` paired with `<name>.cmd` (7 executables, 0 subdirectories). Keep `config/vim/_vimrc` zero-dependency (22 themes) and keep `config/cmd/{autorun.cmd,macros.doskey}` in parity. |
| Always | Close every CI gap in local verification | Whenever CI, CodeQL, or a security scan catches an issue missed locally, add a deterministic test or linter rule covering that failure class before merging. |

## 2. Component matrix and associated test suites

| Component | Repository source | Target system location | Associated test coverage |
| :--- | :--- | :--- | :--- |
| Provisioning CLI and bootstrapper | `setup.ps1`, `bootstrap.ps1`, `setup/{lib,modules}/*.ps1` | Orchestrators and stages (`00` to `99`, including `45-GoBins.ps1`) | `tests/suites/08-SetupAndHooks.ps1` |
| Dual-execution CLI utilities | `bin/*.{ps1,cmd}` (7 tools) | Registered in User `$env:Path` | `tests/suites/{04,07}-*.ps1` |
| Compiled Go IDE CLI | `go.mod`, `revive.toml`, `cmd/ide/`, `internal/*/` (17 packages) | `.build/ide.exe` backing thin `bin/ide.{ps1,cmd}` shims | `go test -race`, `tests/suites/04-CliThemeAndIde.ps1` |
| Internal theme library | `libexec/theme/*.ps1` | Private modules dot-sourced by `bin/theme.ps1` | `tests/suites/{02,04}-*.ps1` |
| PowerShell module, OMP, and `cmd.exe` | `module/*.{psd1,psm1,ps1}`, `config/powershell/*`, `config/cmd/*` | `$HOME\Documents\PowerShell\Modules\WindowsSettings\`, `%LOCALAPPDATA%\cmd\` | `tests/suites/{03,05,06}-*.ps1` |
| Neovim, Tree-sitter, and Vim | `config/nvim/` and `config/vim/_vimrc` | `$env:LOCALAPPDATA\nvim\`, `$HOME\_vimrc`, `$HOME\.vimrc` | `tests/suites/{02,03}-*.ps1`, `tests/sync-treesitter.lua` |
| Zellij workspace and WASM top bar | `config/zellij/` and `plugin/ws-bar/` | `%APPDATA%\Zellij\config\` and `windows-settings-bar.wasm` | `tests/suites/02-AssetsAndGovernance.ps1`, `cargo test` |
| Themes, fragments, and CLI configs | `config/{themes,bat,colors,terminal,btop,git,tealdeer,clangd}/` | User config dirs and Windows Terminal Fragments | `tests/suites/02-AssetsAndGovernance.ps1` |
| Polyglot toolchains and DSC | `mise.toml`, `mise.lock`, `configuration.dsc.yaml` | `$HOME\.config\mise\` and WinGet DSC v3 | `tests/suites/{02,04}-*.ps1` |
| TUI rules, docs, and linters | `.agents/`, `docs/`, `tests/lint/Invoke-{Doc,Keybind}Lint.ps1` | Governance, Diátaxis guides, and parity checks | `STRICT_TESTS=1 tests/test_settings.ps1` |

## 3. Step-by-step task recipes for agents

- **Toolchain update**: Edit `mise.toml` (`"lts"` or `"latest"`), refresh `mise.lock`, update `docs/reference.md` and
  tests, and run verification.
- **Setup CLI option**: Add parameter in `setup.ps1` (and `bootstrap.ps1`), implement `-DryRun` and live behavior in
  `setup/modules/<NN>-*.ps1`, update `docs/reference.md`, and add tests.
- **Shell function or alias**: Edit `module/*.ps1`, export in `module/WindowsSettings.psd1`, mirror in
  `config/cmd/macros.doskey`, update `docs/reference.md`, and add tests.
- **Go IDE CLI change**: Edit `cmd/ide/` or `internal/*/` (`LF`), keep `go.mod` zero-dependency, rebuild via
  `setup/modules/45-GoBins.ps1`, and run `gofmt`, `go vet`, `revive -set_exit_status`, and `go test -race`.
- **Theme change**: Edit `config/themes/<slug>.theme`, run `bin/theme.ps1 --sync-assets`, and verify `--check-assets`.
- **Docs and PRs**: Follow [docs/writing-style.md](docs/writing-style.md), update user prose (`README.md`,
  `docs/ide-guide.md`, `docs/customization.md`), lookup tables (`docs/reference.md`), and maintainer docs in the same
  PR, and use `gh pr edit --body-file <path>`.

## 4. Verification checklist and definition of done

1. Rebuild `.build/ide.exe` and verify Go lint and race tests:

   ```powershell
   pwsh -NoProfile -File ./setup/modules/45-GoBins.ps1 -RepoRoot .
   gofmt -l cmd internal
   go vet ./...
   revive -set_exit_status -config revive.toml ./...
   go test -race -shuffle=on -count=1 ./...
   ```

2. Verify theme asset sync, doc and keybind parity linters, and PowerShell static analysis:

   ```powershell
   pwsh -NoProfile -File ./bin/theme.ps1 --check-assets
   pwsh -NoProfile -File ./tests/lint/Invoke-DocLint.ps1
   pwsh -NoProfile -File ./tests/lint/Invoke-KeybindLint.ps1
   Invoke-ScriptAnalyzer -Path . -Recurse -Settings ./PSScriptAnalyzerSettings.psd1
   ```

3. Verify the Zellij WASM top-bar plugin when Rust is installed (`cargo test`, `clippy`, `build --release`) and run the
   full strict test suite:

   ```powershell
   $env:STRICT_TESTS = '1'
   $null | pwsh -NoProfile -File ./tests/test_settings.ps1
   ```

4. Inspect `git diff` and `git status -s` to confirm zero personal paths, zero scratch files, valid line endings, and
   `AGENTS.md` at 150 lines or fewer and under 24 KB.
