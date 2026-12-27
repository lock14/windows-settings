---
trigger: glob
description: Enforce native windows-settings Monospace TUI layout, focus, border, color, and keyboard rules for IDE and theme surfaces.
globs: "bin/ide.{ps1,cmd}, cmd/ide/**/*.go, internal/**/*.go, libexec/theme/{Generators,Preview}.ps1, config/zellij/**/*.kdl, plugin/ws-bar/src/**/*.rs, config/nvim/lua/solarized/{ide,plugins}.lua"
---

# Monospace TUI design standard and project rules

Apply this self-contained specification whenever designing, refactoring, or reviewing terminal UI surfaces across
`bin/ide.{ps1,cmd}`, `cmd/ide/`, `internal/`, `libexec/theme/{Generators,Preview}.ps1`, `config/zellij/`,
`plugin/ws-bar/`, and `config/nvim/lua/solarized/{ide,plugins}.lua`.

## Screen and workflow archetypes

- **Workspace multiplexer shell** (`config/zellij/` and `plugin/ws-bar/`): Frameless 1-row top operational cockpit
  (`compact-bar`) with `▸` role pills for `AI`, `Editor`, and `Shell`, mode-contextual hints, seasonal holiday emblems,
  and clickable fleet counters in 3-pane Inverted-T (default) or 2-pane side-by-side (`--2pane`) geometry.
- **Multi-session workspace switcher** (`ide -s` or `ide switch` in `internal/launcher/switcher.go` and
  `internal/fleet/`): Fuzzy finder paired with a responsive preview split:
  - At `90` columns or wider, the left pane renders the urgency-ordered `fzf` list while the right pane streams a
    read-only ANSI viewport (`--follow`).
  - Below `90` columns (`80×24`), the preview stacks vertically (`down:50%:wrap:noinfo`).
  - `Alt+n` (`ide new`) opens the `New IDE >` creation card (`Tab` agent cycle and `Alt+2` layout toggle), `Alt+o`
    (`ide dir`) opens `Open IDE >` with directory and VCS previews, and `Alt+r` (`ide agent`) switches or restarts the
    AI CLI in place.
- **Keybinding cheatsheet and fleet status table** (`ide keys` in `internal/keys/` and `ide list` in
  `internal/fleet/`): Two-column modal (`Alt+?`, `Space ?`, `Ctrl+b ?`, or `F1`) at `108×34` (`<= 104×30` inner) with
  an `80×24` (`<= 76×22`) compact fallback. `ide list` pairs status colors with non-color markers.

## Borders, titles, and elevation

- **Calm single-line workspace borders**: Main splits, `fzf` pickers (`--border=rounded`), and Neovim `WinSeparator`
  stay in calm `BASE01` to avoid two-tone seams.
- **Rounded overlay frames**: Floating Zellij modals and `fzf` pickers use rounded `╭╮╰╯` corners to distinguish
  transient overlays from workspace splits.
- **No drop shadows or scrims**: Omit character-cell drop shadows and never dim background pane buffers behind modals.

## Responsive breakpoints and width-fitted footers

- **90-column side-by-side breakpoint**: `internal/launcher/switcher.go` and `libexec/theme/Preview.ps1` stack previews
  vertically below `90` columns (`down:50%:wrap:noinfo` for `ide switch` and `down:58%:nowrap:noinfo` for `theme`).
- **Neovim split adaptation**: Telescope flips vertically below `110` columns (`layout_strategy = "flex"`), and
  `mini.files` scales column widths inside narrow split panes.
- **Top bar tiers**: `plugin/ws-bar/src/render.rs` degrades cleanly across `Full`, `NoMonitor`, `NoKeyHints`,
  `CompactPills`, and `Minimal` detail levels.
- **Width-fitted picker footers**: Bottom border labels in `internal/keymap/keymap.go` and `libexec/theme/Preview.ps1`
  join hints with `" · "` (`" | "` on monochrome or ASCII terminals) fitted to pane width, using `resize:refresh-preview`
  in `theme` pickers.
- **Viewport clamping**: `ide keys` clamps strictly to `<= 104×30` (spacious) and `<= 76×22` (compact). Interactive
  TTY previews fit to viewport width while piped output stays untruncated.

## Keyboard layers and focus ergonomics

- **Four-layer isolation**: Unmodified printable keys and `Ctrl+h/j/k/l` belong strictly to foreground apps. `Alt`
  chords (`Alt+h/j/k/l`, `Alt+a/e/t`, `Alt+w`, `Alt+q`, `Alt+?`) govern workspace navigation; `Shift`-distinct chords
  (`Alt+Shift+H/J/K/L`, `Alt+Shift+A/E/T`, `Alt+Shift+W`, `Alt+Shift+M`, `Alt+Shift+Arrow`, `Alt+Shift+Q`) swap, park,
  jump to attention, monitor, resize, or force-quit.
- **Switcher dual-key discovery**: Inside `ide -s`, printable keys filter `fzf`, `Tab` toggles multi-select for batch
  `Ctrl+y` ack and `Ctrl+x` quit, `F5` and `Ctrl+r` reload, `F1` or `Alt+?` opens `ide keys`, and `Alt+w` closes.
- **Zero-bold focus markers**: UI labels and status pills keep `bold = false` on TrueColor and 256-color terminals,
  marking focus with `▸` (`U+25B8`) and `BASE1` on `BASE02`.

## Color tiers, glyphs, width math, and runtime fallbacks

- **Active theme and 4-tier degradation**: All `ide` and Zellij colors load from the active `.theme` palette
  (`internal/theme/theme.go` and `libexec/theme/Preview.ps1`). Degradation covers TrueColor, 256-color, 16-color, and
  monochrome or `NO_COLOR`.
- **Nerd Font hygiene and ASCII fallback**: Classic daily-driver themes never emit color emojis. `ansi.UseNerdFonts()`
  (`internal/ansi/ansi.go`) and `Test-UseNerdFont` (`libexec/theme/Preview.ps1`) omit PUA icons under
  `IDE_NERD_FONTS=0`, `IDE_ASCII=1`, or `TERM=dumb`.
- **Width and truncation helpers**: Use `VisibleWidth`, `TruncVisible`, and `PadVisible` (`internal/ansi/ansi.go`),
  plus `Get-VisibleLength` and `Limit-AnsiLine` (`libexec/theme/Preview.ps1`), using `…` (`U+2026`) truncation and
  trailing `\x1b[0m` resets.
- **Graceful non-TTY and missing-tool fallbacks**: Without `fzf`, `ide switch` falls back to `ide list`. Non-TTY
  `ide keys` prints directly to `stdout` without raw console reads. Without `btop4win`, `ide monitor` falls back to its
  built-in Win32 process and memory monitor.
