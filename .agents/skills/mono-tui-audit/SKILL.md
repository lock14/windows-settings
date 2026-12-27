---
name: mono-tui-audit
description: >-
  Audits `windows-settings` terminal UI code (`bin/ide.{ps1,cmd}`, `cmd/ide/`, `internal/`, `config/zellij/`,
  `plugin/ws-bar/`, `libexec/theme/`, and `config/nvim/lua/solarized/{ide,plugins}.lua`) against
  `.agents/rules/monospace-tui.md`. Use when reviewing TUI changes, checking `80×24` layout and color degradation
  compliance, or diagnosing visual, preview, and keyboard bugs.
---

# Monospace TUI audit skill

Use this skill when auditing or reviewing `bin/ide.{ps1,cmd}`, `cmd/ide/`, `internal/`, `config/zellij/`,
`plugin/ws-bar/`, `libexec/theme/{Generators,Preview}.ps1`, or `config/nvim/lua/solarized/{ide,plugins}.lua` against
`.agents/rules/monospace-tui.md`.

## Audit reference order

1. [monospace-tui.md](../../rules/monospace-tui.md): Native `windows-settings` Monospace TUI specification.
2. [AGENTS.md](../../../AGENTS.md): Repository-wide glyph hygiene, line endings, path hygiene, and test invariants.

## Step-by-step audit checklist

1. **Glyph, theme, and color capability degradation**:
   - Confirm zero decorative emojis appear in classic daily-driver themes.
   - Confirm `IDE_NERD_FONTS=0` and `TERM=dumb` omit PUA icons cleanly across `ide list`, `ide -s`, `ide keys`, and
     `theme --preview`.
   - Confirm `internal/theme/theme.go` and `libexec/theme/Preview.ps1` honor TrueColor, 256-color, 16-color, and
     monochrome or `NO_COLOR` degradation.
   - Confirm status colors always pair with non-color text or symbol indicators.
2. **Container framing and focused-surface cues**:
   - Confirm workspace splits, `fzf` pickers, and Neovim `WinSeparator` stay unified in calm `BASE01`.
   - Confirm rounded `╭╮╰╯` borders distinguish transient modals and pickers from tiled workspace splits.
3. **Width math, 80×24 responsiveness, and footer parity**:
   - Confirm `switcher.go` and `Preview.ps1` stack previews vertically below `90` columns.
   - Confirm `internal/keymap/keymap.go` and `libexec/theme/Preview.ps1` render bottom border labels without clipping
     and use `resize:refresh-preview` in `theme` pickers.
   - Confirm `plugin/ws-bar/src/render.rs` fits exact viewport column widths across all 5 detail levels.
   - Confirm `ide keys` fits inside `<= 104×30` (spacious) and `<= 76×22` (compact `80×24`).
4. **Keyboard layers and fallback behavior**:
   - Confirm zero root `Ctrl+h/j/k/l`, `Alt+s`, `Alt+S`, `Alt+m`, or unshifted `Alt+Arrow` keyboard bindings exist in
     `config/zellij/config.kdl`.
   - Confirm `F1` (`ide keys`) and `F5` (`reload`) work alongside `Alt+?` and `Ctrl+r` inside `ide -s`.
   - Confirm non-TTY `ide keys` exits without raw console reads and missing `fzf` falls back to `ide list`.
5. **Lint and doc parity**:
   - Run `tests/lint/Invoke-KeybindLint.ps1` and `tests/lint/Invoke-DocLint.ps1` to confirm bindings, footers, docs,
     and cheatsheet output stay synchronized.

## Audit report format

Group findings by severity:

- **Blocking violations**: Broken rules in `monospace-tui.md` or `AGENTS.md` with path, line range, and concrete fix.
- **Non-blocking polish**: Minor layout, readability, or test coverage improvements prefixed with `Nit:`.
- **Verified compliant areas**: Summary of audited checks that passed.
