# IDE and AI workspace guide

`ide` opens a self-contained project workspace with an AI coding assistant, a Neovim code editor, and a PowerShell
terminal inside a single Zellij `0.46+` window (with an automatic `--backend wt` Windows Terminal fallback). Every
shortcut mentioned below is also indexed in
[IDE workspace keybindings and navigation](reference.md#ide-workspace-keybindings-and-navigation).

## Launch and arrange a workspace

Run `ide` inside any folder, or pass a path, active session name, or custom project shorthand (`ide [dir|name]`):

- **Choose a layout**: `ide` (or `ide3`) opens the default 3-pane Inverted-T layout with the AI assistant top-left,
  editor top-right, and PowerShell along the bottom. Run `ide2` (or `ide --2pane`) for a 2-pane AI and editor split.
- **Choose an AI CLI**: Select `agy`, `claude`, or `codex` per launch with `ide --agent <cli>`, switch in place with
  `ide agent <cli>` (or `ide agent restart`), or set a default in `$env:IDE_AI_CLI`.
- **Start detached, in a desktop window, or create folders**: Pass `-d` or `--detach` to start a workspace in the
  background, or `--desktop` to open a standalone 1-hop GPU desktop window (`zellij terminal --standalone`). Run
  `ide -n [name]` (`ide new`) to create a new project folder, or `ide -o [query]` (`ide dir`) to pick an existing one.
- **Use the top status bar**: Click the left session badge to switch workspaces, left-click `AI`, `Editor`, or `Shell`
  to focus or unzoom a pane, or right-click for the workspace menu. When unfocused, the `AI` badge tints Orange while
  waiting for approval, Green on completion, Yellow on quota limits, and Cyan while running.

Adjust panes at any time without losing running processes or custom dimensions:

- **Hide and restore panes**: Park the AI assistant (`Alt+Shift+A`), editor (`Alt+Shift+E`), or shell (`Alt+Shift+T`)
  out of the way and press the same chord again to restore it.
- **Swap, split, zoom, and resize**: Swap panes directionally with `Alt+Shift+H/J/K/L`, split a pane right or down with
  `Ctrl+b |` or `Ctrl+b -`, and toggle full-window zoom with `Alt+z`. Press `Alt+Shift+Left/Down/Up/Right` (or resize
  mode) to adjust pane sizes.
- **Monitor, refresh, detach, and hide chrome**: Open the floating system monitor (`btop4win` or built-in TUI fallback)
  with `Alt+Shift+M` or `Ctrl+b m`. Reload workspace themes and settings with `Ctrl+b r` (`ide refresh`), detach with
  `Ctrl+b d`, or toggle the top bar with `Ctrl+b b`.
- **Quit safely**: Standard editor commands (`:q`, `:wq`, `:qa`, `:wqa`) close only editor windows and buffers. Quit an
  entire workspace safely after checking for unsaved files with `Alt+q`, `Space q`, `:Q`, `:Quit`, `quit`, `qide`, or
  `ide quit`. Force-close immediately with `Alt+Shift+Q`, `:Q!`, `idek`, or `ide quit --force`.

## Switch across multiple projects

When you run several `ide` workspaces at once, the fleet switcher lets you monitor and triage every AI agent from one
floating popup:

- **Open the project switcher**: Press `Alt+w`, `Space s`, or `Ctrl+b s` (or run `ide -s` or `ide switch`). Press
  `Ctrl+b w` for Zellij's native `session-manager`. Sessions sort automatically by urgency: `ATTN` approval blockers
  first, then unacknowledged `DONE` completions, `WORKING` and `QUOTA`, `IDLE`, and bare `SHELL`.
- **Preview live activity**: On terminals 90 columns or wider, the left pane lists sessions and metadata while the
  right pane streams a live ANSI preview of the highlighted AI pane (stacking vertically on smaller `80×24` screens).
- **Jump straight to a pane or action**: Press `Enter` to switch sessions, or press `Ctrl+a`, `Ctrl+e`, or `Ctrl+t` to
  focus the target AI, editor, or shell pane. Select multiple sessions with `Tab` to acknowledge them together
  (`Ctrl+y` or `ide ack`) or quit them safely (`Ctrl+x`). Press `Ctrl+o` (`ide pr`) to open the branch pull or merge
  request, `Alt+r` to switch or restart the AI CLI, `Ctrl+r` or `F5` to reload, `F1` or `Alt+?` for help, and `Alt+w`
  to close.
- **Create, browse, and triage queues**: Press `Alt+n` (`Space n`) to create a new project (`Tab` cycles agents and
  `Alt+2` toggles layout), or press `Alt+o` (`Space o`) to browse existing project directories (`Escape` returns to the
  session list). From any workspace, press `Alt+Shift+W`, `Ctrl+b S`, or `Ctrl+b W` (`ide next`) to jump straight to
  the oldest waiting AI agent.
- **Inspect fleet and Git state from scripts**: Run `ide list` (`--plain` or `--json` for 19-field JSON records) to
  inspect active workspaces, or run `ide vcs` (`summary`, `pr-url`, `pr-badge`, `stale`) to query five-forge Git
  metadata. Set `IDE_NERD_FONTS=0` to hide Nerd Font icons on plain terminals.

## Edit, explore, and send code to AI

Neovim is pre-configured with a side-by-side file explorer, fuzzy search, language intelligence, Markdown preview, and
direct AI context shortcuts over Windows Named Pipe MsgPack-RPC:

- **Browse files and search**:
  - Open the column file explorer at the current file's folder with `Space e` or at the project root with `Space E`
    (`-` also opens `mini.files`). Move with `h/j/k/l` or arrow keys, press `Enter` to open, `=` to save file renames
    or deletions, `g?` for help, and `q` to close.
  - Fuzzy-find project files with `Space ff`, search file contents with `Space fg`, switch open buffers with `Space fb`,
    and review modified Git files with `Space gs`.
- **Navigate code and refactor**:
  - Jump to a symbol definition (`gd`), list references (`gr`), inspect hover docs (`K`), rename symbols (`Space rn`),
    run quick-fix code actions (`Space ca`), and read line diagnostics (`Space d`).
  - In Java projects, organize imports (`Space jo`) and extract variables (`Space jv`), constants (`Space jc`), or
    methods (`Space jm`).
- **Everyday editor helpers**: Save with `Space w`, clear search highlights with `Space h`, toggle formatted Markdown
  with `Space m`, cycle open buffers with `H` and `L`, and jump between the first non-blank character and column 1 with
  `Home`. Sync your editor and shell folder with `Space cd` (`:IdeCd` or shell `icd`), and open files from the shell
  into the editor pane with `v [+line] <file>`.
- **Send code and diagnostics to AI**:
  - In visual mode, `Space a` sends a `@file#L1-L2` reference to the AI pane and focuses it, while `Space A` stages the
    selection without leaving the editor.
  - In normal mode, send the current line (`Space il`), whole file (`Space if`), background whole file (`Space ia`), or
    buffer diagnostics (`Space id`). Use `:IdeSend [session]` (or `:IdeSend!` to switch focus) to send context to
    another workspace.
  - Enter Zellij scrollback with `Alt+u` or `Ctrl+b v` (`e` edits scrollback in Neovim).
- **Click links and share the clipboard**:
  - `Alt+Click` or `Ctrl+Click` URLs or prompt pull request badges in the shell or AI pane to open them in your
    browser. Click file paths, compiler errors (`file:line:col`), or Markdown links to open the file and line in the
    editor.
  - Inside the editor, `Ctrl+Click`, `Alt+Click`, `gx`, and Markdown `gd` or `Enter` follow links, images, and heading
    anchors. Jump back or forward in one step with `<X1Mouse>`, `<X2Mouse>`, `Ctrl+O`, or `Ctrl+I`.
  - Highlighting text with the mouse copies automatically across Zellij and Windows Terminal (`copyOnSelect`). Press
    `Alt+c` to copy in Neovim, PowerShell, or Zellij scrollback, press `Alt+v` or middle-click to paste anywhere
    (preserving native media paste in `agy`, `claude`, and `codex`), and use `Ctrl+Shift+C` or `Ctrl+Shift+V` in
    Windows Terminal.

## Keyboard ergonomics at a glance

Shortcuts follow three predictable modifier groups so apps and workspace controls stay out of each other's way:

- **App-local shortcuts** (`Ctrl`): Standard shell shortcuts (clear screen, cut line, backspace) and AI CLI shortcuts
  pass through untouched. Inside Neovim, `Ctrl+h/j/k/l` navigate editor splits and `Ctrl+j/k` move through Telescope
  results.
- **Workspace navigation** (`Alt`): `Alt+h/j/k/l` move across splits and panes from any mode, while `Alt+a` (or normal
  `Space a`), `Alt+e`, and `Alt+t` (or normal `Space t`) jump to panes and bounce back. Press `Alt+?`, `Space ?`, `F1`,
  or `Ctrl+b ?` to open the interactive cheatsheet. `Alt+s`, `Alt+m`, and `Alt+Arrow` stay free for AI CLIs and shells,
  while `Alt+g` (`alt+g`) jumps to waiting subagents in `agy` or toggles extended thinking in `claude`.
- **Editor commands** (`Space`): All file explorer, search, refactoring, Markdown, and AI context shortcuts live under
  the `Space` leader key inside Neovim.

For full keybinding tables and CLI syntax, see [docs/reference.md](reference.md). For internal Zellij, `ws-bar`,
Win32 Named Pipe RPC, and AI hook architecture, see [docs/ide-architecture.md](ide-architecture.md).
