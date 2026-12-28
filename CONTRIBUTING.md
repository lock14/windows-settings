# Contributing to windows-settings

Thank you for contributing to `windows-settings`. This guide covers the repository layout, local verification commands,
multi-file component contracts, and pull request standards. For end-user documentation, see [README.md](README.md) and
[docs/reference.md](docs/reference.md).

## Prerequisites and verification commands

Contributors need Windows 10 or Windows 11, PowerShell 7+ (`pwsh`), Git for Windows, and `PSScriptAnalyzer`
(`Install-Module -Name PSScriptAnalyzer -Scope CurrentUser`). Optional integration tools include Go (`1.27.5+`), `revive`,
WinLibs MinGW64 (for `go test -race`), Rust (`wasm32-wasip1`), `zellij` (`0.46+`), `nvim`, `oh-my-posh`, `bat`, and
`mise`.

| Check | Command | Purpose |
| :--- | :--- | :--- |
| Build Go IDE CLI | `pwsh -NoProfile -File ./setup/modules/45-GoBins.ps1 -RepoRoot .` | Atomically compile zero-dependency `.build/ide.exe` from `cmd/ide/` and `internal/` |
| Go lint and race tests | `gofmt -l cmd internal`, `go vet ./...`, `revive -set_exit_status -config revive.toml ./...`, `go test -race -shuffle=on -count=1 ./...` | Verify Go formatting, static rules, and concurrency safety across all 17 packages |
| Theme asset sync | `pwsh -NoProfile -File ./bin/theme.ps1 --sync-assets` | Regenerate `.tmTheme`, `btop4win`, Windows Terminal, Zellij, Vim, completion, WASM, and doc catalog assets |
| Theme asset check | `pwsh -NoProfile -File ./bin/theme.ps1 --check-assets` | Confirm zero drift across derived theme assets and generated blocks |
| Documentation lint | `pwsh -NoProfile -File ./tests/lint/Invoke-DocLint.ps1` | Validate typography, links, `README.md` and `AGENTS.md` budgets, and CLI or toolchain parity |
| Keybind parity lint | `pwsh -NoProfile -File ./tests/lint/Invoke-KeybindLint.ps1` | Validate cross-layer keybindings across Zellij, `ws-bar`, Windows Terminal, Go `ide.exe`, Neovim, and docs |
| PowerShell lint | `Invoke-ScriptAnalyzer -Path . -Recurse -Settings ./PSScriptAnalyzerSettings.psd1` | Enforce PowerShell static analysis rules with zero errors or warnings |
| WASM top-bar plugin | `cargo test --manifest-path plugin/ws-bar/Cargo.toml` | Test Rust WASM shelf rendering, link highlighting, and role classification |
| Full test suite | `$env:STRICT_TESTS='1'; $null \| pwsh -NoProfile -File ./tests/test_settings.ps1` | Run all 8 modular test suites with strict zero-skip accounting |

## Repository architecture and layout

The repository separates thin entrypoints and dual-execution binaries from compiled Go packages, installer stages,
declarative configs, themes, and automated tests:

```text
windows-settings/
├── SECURITY.md                        # Vulnerability reporting policy and provisioner security boundaries
├── CODE_OF_CONDUCT.md                 # Contributor Covenant v2.1 community standards
├── LICENSE                            # Apache License 2.0
├── .github/                           # SHA-pinned CI, Security (Gitleaks, govulncheck, CodeQL), Dependabot, templates
├── configuration.dsc.yaml             # WinGet DSC v3 declarative machine configuration
├── mise.toml                          # Declarative polyglot toolchains, LSP servers, and CLI tools
├── mise.lock                          # Windows platform checksum lockfile for Mise toolchains
├── go.mod                             # Zero-dependency Go module for native compiled ide.exe
├── revive.toml                        # Strict Go static analysis rules (20 rules, 120-column limit)
├── bootstrap.ps1                      # Remote bootstrapper forwarding options to setup.ps1
├── setup.ps1                          # Modular provisioning CLI (-User, -Gui, -Skip, -Uninstall, -DryRun)
├── AGENTS.md                          # Concise root agent guardrails and component matrix (<=150 lines, <24 KB)
├── CONTRIBUTING.md                    # Maintainer layout, verification commands, contracts, and PR standards
│
├── cmd/ide/                           # Go CLI entrypoint for .build/ide.exe
├── internal/                          # 17 zero-dependency Go packages (ansi, constants, envpath, fleet, hooks, keymap, keys, launcher, links, monitor, nvimrpc, shellutil, theme, tty, vcs, workspace, zellij)
│
├── bin/                               # 7 dual-execution CLI utilities (.ps1 and .cmd on User PATH)
├── libexec/theme/                     # Private PowerShell modules backing bin/theme.ps1
├── setup/
│   ├── lib/                           # Shared logging, backup-safe deployment, PATH, and cache libraries
│   └── modules/                       # Numbered stage scripts (00-Packages.ps1 through 99-Uninstall.ps1, including 45-GoBins.ps1)
│
├── config/                            # Declarative tool, theme, multiplexer, shell, and editor configs
├── module/                            # Autoloaded WindowsSettings PowerShell module (82 exported functions)
├── plugin/ws-bar/                     # Rust wasm32-wasip1 1-line BASE02 Zellij IDE top-bar plugin
│
├── docs/                              # User guides, reference tables, and deep architectural specs
│   ├── ide-guide.md                   # End-user IDE and AI workspace guide
│   ├── customization.md               # End-user themes, terminals, prompts, and local hooks guide
│   ├── reference.md                   # Unified CLI, keybinding, shortcut, and toolchain reference
│   ├── color-architecture.md          # 22-theme semantic color contract, Pillars I-IX, and syntax rules
│   ├── ide-architecture.md            # Zellij, ws-bar WASM, Win32 Named Pipe RPC, and AI hook specs
│   └── writing-style.md               # Diataxis hierarchy, typography, and PowerShell escaping rules
│
├── .agents/                           # Self-contained Monospace TUI rules and design/audit skills
│   ├── rules/monospace-tui.md         # Native windows-settings Monospace TUI specification
│   └── skills/                        # mono-tui-design and mono-tui-audit workflows
│
└── tests/                             # Automated suites, linters, and polyglot fixtures
    ├── test_settings.ps1              # Master runner with STRICT_TESTS=1 and ALLOWED_TEST_SKIPS
    ├── sync-treesitter.lua            # Headless Tree-sitter parser installer
    ├── lint/                          # Invoke-DocLint.ps1 and Invoke-KeybindLint.ps1
    ├── suites/                        # 8 modular PowerShell domain test suites
    └── fixtures/sample-code/          # 40-language polyglot sample corpus
```

## Common contributor workflows

Follow these contracts when extending the repository:

- **Add a standalone CLI utility**: Create `bin/<name>.ps1` (`CRLF`) and `bin/<name>.cmd` (`CRLF`), keep private
  libraries under `libexec/<name>/`, register wrappers and completions in `module/` and `config/cmd/macros.doskey`,
  document it in [docs/reference.md](docs/reference.md#standalone-utilities), and add tests in `tests/`.
- **Add or update a built-in color theme**: Edit `config/themes/<slug>.theme`, run
  `pwsh -NoProfile -File ./bin/theme.ps1 --sync-assets`, and verify zero drift with `--check-assets`.
- **Add or update language highlighting**: Add a fixture in `tests/fixtures/sample-code/`, a standalone
  `.sublime-syntax` in `config/bat/syntaxes/`, a `.scm` query in `config/nvim/queries/` or `config/nvim/after/queries/`
  (never both), and a mapping in `config/colors/LS_COLORS`.
- **Modify the Go IDE CLI**: Edit `cmd/ide/` or `internal/*/` (`LF`), keep `go.mod` strictly zero-dependency,
  rebuild `.build/ide.exe` with `setup/modules/45-GoBins.ps1`, and run `gofmt`, `go vet`, `revive`, and
  `go test -race`.
- **Modify the Zellij WASM top-bar plugin**: Edit `plugin/ws-bar/src/` (`LF`, never committing `target/` or `*.wasm`),
  preserve `zellij:bars` fallback, and verify with `cargo test`, `cargo clippy`, and `cargo build --release`.

## Pull request checklist

Before opening a pull request:

1. Run all verification commands in the table above and confirm zero errors, zero skips, and zero warnings.
2. Confirm zero hardcoded personal paths or untracked scratch artifacts appear in `git diff`.
3. Update both user prose (`docs/ide-guide.md` or `docs/customization.md`) and lookup tables (`docs/reference.md`)
   whenever adding or changing flags, shortcuts, or environment variables.
4. Write imperative commit subjects targeting 50 characters (hard cap 72) with 72-column wrapped bodies, and submit PR
   descriptions via `gh pr edit --body-file <path>` to avoid PowerShell backtick escaping.

## Code of conduct, security, and license

Participation in this repository is governed by [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Report suspected
vulnerabilities privately by following [SECURITY.md](SECURITY.md). This repository is licensed under the
[Apache License 2.0](LICENSE).
