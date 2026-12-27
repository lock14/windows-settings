# Themes, terminals, and customization guide

This guide covers switching or creating color themes, configuring Windows Terminal and Command Prompt, using the shell
prompt, and adding personal settings without modifying tracked repository files. For exact command tables and flags, see
[docs/reference.md](reference.md).

## Color themes (`theme`)

Run `theme` with no arguments to open an interactive `fzf` picker with a live TrueColor preview of syntax highlighting,
diffs, and your shell prompt. Press `Enter` to apply your choice across Windows Terminal, Zellij, Neovim, Vim,
PowerShell, Command Prompt, and CLI viewers at once, or run `theme <slug>` (or `:Theme <slug>` inside Neovim and Vim)
to switch directly.

<!-- BEGIN GENERATED THEME CATALOG -->
- **Built-in palettes (22 managed themes)**:
  - **Classic developer palettes (14)**: `solarized-dark` (default), `solarized-light`, `catppuccin-mocha`, `catppuccin-latte`, `gruvbox-dark`, `gruvbox-light`, `rose-pine`, `rose-pine-dawn`, `everforest-dark`, `tokyonight-night`, `kanagawa-wave`, `dracula`, `nord`, and `onedark`.
  - **Major US Holiday palettes (8)**: `new-years`, `valentines`, `st-patricks`, `easter`, `independence-day`, `halloween`, `thanksgiving`, and `christmas`.
<!-- END GENERATED THEME CATALOG -->

- **Holiday mode**: Run `theme --holiday` (or `:Theme --holiday` in Neovim and Vim) to apply the active or nearest
  upcoming U.S. holiday palette automatically.
- **Preview or dry-run**: Run `theme --preview [slug]` to print a swatch and syntax sample in your terminal, or run
  `theme --dry-run <slug>` to preview planned config updates before applying them.
- **Create a personal theme**: Scaffold a custom palette with `theme --create <slug> [--from <base>]` or place any
  `.theme` file into `$HOME\.config\windows-settings\themes\`. Custom themes appear automatically in `theme --list`,
  interactive previews, and `:Theme` tab completion.
- **Consistent across local and remote tools**: Applying a theme updates Windows Terminal fragments, Zellij, Neovim
  (live over Named Pipe RPC), Vim, PowerShell, PSReadLine, Oh My Posh, and `cmd.exe`. It also styles `bat`, `delta`,
  `btop4win`, `tealdeer`, `fzf`, `eza`, `jq`, and `LS_COLORS`. Standalone `_vimrc` embeds all 22 palettes for
  zero-dependency fallback.

See [Theme commands](reference.md#theme-commands) for the full flag table, or
[docs/color-architecture.md](color-architecture.md) for the 14-slot semantic color contract.

## Windows Terminal, Command Prompt, and system monitor

Workstation profiles configure `MesloLGS Nerd Font Mono`, a steady block cursor, and calibrated dim-text contrast so
comments and inline predictions stay clearly readable:

- **Windows Terminal**: Setup deploys a non-destructive JSON Fragment under
  `%LOCALAPPDATA%\Microsoft\Windows Terminal\Fragments\WindowsSettings\` with all 22 color schemes while preserving user
  profiles. `Alt+*` chords pass through untouched to Zellij while `Ctrl+V` stays available for terminal paste.
- **Command Prompt**: `config/cmd/autorun.cmd` and `config/cmd/macros.doskey` deploy to
  `%LOCALAPPDATA%\cmd\` and register in `HKCU\Software\Microsoft\Command Processor\AutoRun`. They enable UTF-8
  (`chcp 65001`), `COLORTERM=truecolor`, `FORCE_HYPERLINK=1`, isolated `GOPATH`, `GOCACHE`, and `ELAN_HOME`, dynamic
  `theme_env.cmd` and `mise_paths.cmd` hooks, and single-load `doskey` macro parity.
- **Btop4win system monitor**: Uses matching TrueColor graphs (`config/btop/btop.conf` and 22 themes) with Vim
  navigation (`h/j/k/l` to move through processes and `g/G` to jump to the top or bottom).

See [Terminal and monitor keybindings](reference.md#terminal-and-monitor-keybindings) for the quick lookup table.

## Shell prompt, history search, and navigation

Interactive PowerShell and Command Prompt sessions share the same single-line shelf prompt, syntax colors, and quick
navigation tools:

- **Single-line Oh My Posh prompt**: Displays your OS icon (shifting to seasonal glyphs during holiday themes), working
  directory, Git branch status, clickable `<branch>@<N>` pull or merge request badges refreshed asynchronously in the
  background, and right-aligned command status without blocking prompt redraws.
- **Command colors and predictions**: PSReadLine highlights commands in Green, control flow in Yellow, strings in Cyan,
  numbers in Magenta, and inline history predictions in calm `BASE01`.
- **Fuzzy history search**: Press `Ctrl+R` to search command history with `fzf` (falling back to PSReadLine when `fzf`
  is absent).
- **Fast directory jumping**: Jump directly to frequent folders with `z <dir>` or open an interactive picker with `zi`.

See [Git and shell shortcuts](reference.md#git-and-shell-shortcuts) and
[Developer toolchains and modern CLI suite](reference.md#developer-toolchains-and-modern-cli-suite) for all aliases and
installed tools.

## Personal customization without editing tracked files

Keep personal or machine-specific settings in untracked drop-in hooks so repository updates stay conflict-free:

- **PowerShell environment and path entries**: Place `*.ps1` files in `$HOME\.config\windows-settings\env.d\`.
- **Personal PowerShell aliases**: Place `*.ps1` files in `$HOME\.config\windows-settings\aliases.d\`.
- **Personal PowerShell functions**: Place `*.ps1` files in `$HOME\.config\windows-settings\functions.d\`.
- **Command Prompt AutoRun drop-ins**: Place `*.cmd` files in `$HOME\.config\windows-settings\cmd.d\`.
- **Custom color themes**: Place `*.theme` files in `$HOME\.config\windows-settings\themes\`.

### Custom workspace and link hooks (`links.ps1`)

Define optional PowerShell functions in `$HOME\.config\ide\links.ps1` (or point `$env:IDE_LINK_RULES` to another
script) to teach `ide` about custom project layouts, links, or version control tools:

- `New-IdeWorkspace <Name>`: Provisions a directory for `ide new` and `Alt+n` and prints its path on output (defaulting
  to `$env:IDE_WORKSPACE_PARENT\<name>` or `$HOME\<name>`).
- `Get-IdeWorkspaceDirs`: Prints newline-delimited root directories for `ide dir`, `Alt+o`, and tab completion (merged
  with semicolon-delimited `$env:IDE_WORKSPACE_DIRS`).
- `Resolve-IdeWorkspace <Target>`: Resolves custom shorthand names (`ide <name>`) to directory paths.
- `Get-IdeSessionName <Dir>`: Returns a custom Zellij session slug for a workspace directory.
- `Resolve-IdeLink <Href> <Word> <Cwd>`: Prints a URL for a clicked token or shorthand link.
- `Send-IdeNotification <Session> <State> <Agent> <Workdir> <Message>`: Dispatches custom notifications on `approval`,
  `quota`, and `done` transitions.
- `Get-IdeVcsSummary <Workdir>`: Provides custom branch and status metadata for non-Git workspaces.

### AI CLI lifecycle hooks and notifications

`setup/modules/75-AiHooks.ps1` (skippable with `-Skip hooks`) uses exclusive per-file locking, a single pre-mutation
`.bak_<timestamp>` backup, and a multi-line TOML scanner to reconcile `ide state` hooks and `alt+g` keybindings without
overwriting unrelated user settings:

- **Antigravity**: Merges 5 lifecycle events under `"ide-state"` in `$HOME\.gemini\config\hooks.json` and sets
  `subagent.jump_to_waiting` to `["alt+g"]` in `$HOME\.gemini\antigravity-cli\keybindings.json`.
- **Claude Code**: Merges 5 events invoking `cmd.exe /d /c ide.cmd state ...` in `$HOME\.claude\settings.json` and maps
  `"alt+g": "chat:thinkingToggle"` (unbinding `"meta+t": null`) in `$HOME\.claude\keybindings.json`.
- **Codex CLI**: Sets `notify = ["pwsh.exe", "-NoProfile", "-File", "...ide.ps1", "state", "done"]` in
  `$HOME\.codex\config.toml`.
