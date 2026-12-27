---
name: mono-tui-design
description: >-
  Designs and builds terminal user interfaces for `windows-settings` (`bin/ide.{ps1,cmd}`, `cmd/ide/`, `internal/`,
  `config/zellij/`, `plugin/ws-bar/`, and `libexec/theme/`) following `.agents/rules/monospace-tui.md`. Use when
  adding, modifying, or styling IDE views, floating modals, layouts, WASM status bars, themes, or keybindings.
---

# Monospace TUI design skill

Use this skill when designing or refactoring terminal UI views, Zellij chrome, `fzf` pickers, floating modals, and
keyboard interactions across `bin/ide.{ps1,cmd}`, `cmd/ide/`, `internal/`, `libexec/theme/{Generators,Preview}.ps1`,
`config/zellij/`, `plugin/ws-bar/`, and `config/nvim/lua/solarized/{ide,plugins}.lua`.

## Reference reading order

1. [monospace-tui.md](../../rules/monospace-tui.md): Native `windows-settings` Monospace TUI rules for layout,
   borders, color degradation, glyphs, width math, and keyboard isolation.
2. [AGENTS.md](../../../AGENTS.md): Repository-wide architecture, 22-theme palette contract, keybinding layers, and
   verification invariants.

## Design and implementation workflow

1. **Identify the screen archetype**:
   - Top-shelf chrome maps to the 1-row `ws-bar` cockpit (`plugin/ws-bar/src/render.rs`).
   - Fleet switching maps to `internal/launcher/switcher.go` and `internal/fleet/`.
   - Launchers (`Alt+n` `New IDE >` and `Alt+o` `Open IDE >`) and cheatsheets (`ide keys` in `internal/keys/`) map to
     rounded modal overlays.
2. **Apply focus clarity, borders, and glyph hygiene**:
   - Keep workspace and `fzf` borders calm in `BASE01`, using rounded `╭╮╰╯` corners on overlays.
   - Gate Nerd Font PUA icons through `ansi.UseNerdFonts()` (`internal/ansi/ansi.go`) and `Test-UseNerdFont`
     (`libexec/theme/Preview.ps1`), keeping classic themes free of color emojis.
   - Route colors through `internal/theme/theme.go` and `libexec/theme/Preview.ps1`.
3. **Preserve keyboard layers and dual discovery**:
   - Never bind unmodified printable keys or root `Ctrl+h/j/k/l` in `config/zellij/config.kdl`.
   - Bind `F1` (`ide keys`) and `F5` (`reload`) alongside `Alt+?` and `Ctrl+r` inside `ide -s`, and derive modal keys
     from `internal/keymap/keymap.go`.
   - Synchronize user-facing keybinding or CLI changes in `docs/ide-guide.md` and `docs/reference.md`.
4. **Enforce 90-column responsiveness and bounds**:
   - Stack previews vertically below `90` columns in `switcher.go` and `Preview.ps1`.
   - Keep `ide keys` within `<= 104×30` (spacious) and `<= 76×22` (compact `80×24`).
5. **Verify with linters and strict tests**:
   - Run `Invoke-KeybindLint.ps1`, `Invoke-DocLint.ps1`, `gofmt`, `go vet`, `revive -set_exit_status`,
     `go test -race`, `cargo test`, and `STRICT_TESTS=1 test_settings.ps1`.
