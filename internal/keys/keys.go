// Package keys renders the responsive 2-tier IDE keybinding cheatsheet
// and manages the cached UTF-16LE cheatsheet and OSC 7501 binary files.
package keys

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
)

type keyRow struct {
	lKey, lDesc string
	rKey, rDesc string
}

var compactPaneRows = []keyRow{
	{"Alt+a / e / t", "Focus AI/Ed/Shell", "Alt+w / Ctrl+b s", "Switch IDE session"},
	{"Alt+h / j / k / l", "Move pane focus", "Alt+n / Alt+o", "New WS / open dir"},
	{"Alt+Shift+H/J/K/L", "Swap active pane", "Ctrl+y/o / Alt+r", "Ack, PR, or agent"},
	{"Alt+Shift+Arrows", "Resize pane", "Alt+Shift+W", "Jump to waiting AI"},
	{"Alt+Shift+A/E/T", "Park AI/Ed/Shell", "Alt+Shift+M", "Open sys monitor"},
	{"Alt+u / Ctrl+b v", "Scrollback mode", "Click top bar", "Focus, Help, menu"},
	{"Alt+z / Alt+f", "Zoom / float pane", "v <f> / icd [dir]", "Edit / workspace cd"},
	{"Ctrl+b b / r", "Top bar / refresh", ":Q / Alt+q", "Quit (+Shift force)"},
}

var compactEdRows = []keyRow{
	{"Space ff / fg", "Find file / grep", "Mouse drag / 2x", "Select & copy text"},
	{"Space gs / a / t", "Git / AI / Shell", "Alt+c / Alt+v", "Copy+clear / paste"},
	{"Space m", "Markdown preview", "Ctrl/Alt+Click", "Open link / LSP def"},
	{"H / L  (Normal)", "Prev/next buffer", "Mouse4/5 / Ctrl+o", "Jump back/forward"},
	{"Ctrl+h/j/k/l", "Editor split nav", "Alt+? / F1", "This key cheatsheet"},
}

var compactTreeRows = []keyRow{
	{"Space e / Space E", "Open mini.files", "Space a / A (Vis)", "Send/stage lines"},
	{"h/l or Left/Right", "Parent / open", "Space il / if", "Send line / file"},
	{"Enter  (in tree)", "Open file / dir", "Space ia / id", "Stage file / diags"},
	{"=      (in tree)", "Apply file edits", ":IdeSend[!] [ws]", "Stage to other WS"},
	{"g? / q (in tree)", "Help / close tree", "Alt+g (agy/cld)", "Wait / thinking"},
}

var widePaneRows = []keyRow{
	{"Alt+a / e / t", "Focus AI, Editor, or Shell", "Alt+w / Ctrl+b s", "Open IDE Fleet Switcher"},
	{"Alt+h / j / k / l", "Move focus between panes", "Alt+n / Alt+o", "New workspace or open dir"},
	{"Alt+Shift+H/J/K/L", "Swap active pane", "Alt+Shift+W", "Jump to waiting AI session"},
	{"Alt+Shift+Arrows", "Resize active pane", "Ctrl+y / o (Alt+w)", "Ack attention or open PR"},
	{"Alt+Shift+A/E/T", "Hide or show AI/Editor/Shell", "Alt+r     (Alt+w)", "Switch or restart AI agent"},
	{"Alt+u / Ctrl+b v", "Enter scrollback mode", "Ctrl+x    (Alt+w)", "Close selected workspace"},
	{"Alt+z / Alt+f", "Zoom 100% or floating drawer", "Alt+Shift+M", "System monitor (Ctrl+b m)"},
	{"Ctrl+b | / -", "Split pane right or below", "ide --desktop", "Standalone 1-Hop GPU window"},
	{"Ctrl+b b / r", "Toggle top bar or refresh", "v <file> / icd", "Edit file or workspace cd"},
	{"Right-click bar", "IDE workspace context menu", "Alt+q / Alt+Shift+Q", "Quit or force-quit (:Q)"},
}

var wideEdRows = []keyRow{
	{"Space ff / fb", "Find files or open buffers", "Mouse drag / 2x", "Select and copy text"},
	{"Space fg", "Live grep across workspace", "Alt+c / Alt+v", "Copy selection or paste"},
	{"Space gs / a / t", "Git status, AI, or Shell", "Ctrl / Alt+Click", "Open link or LSP definition"},
	{"Space m", "Toggle Markdown preview", "Mouse4/5 / Ctrl+o/i", "Jump back or forward"},
	{"H / L  (Normal)", "Previous or next buffer", "Click top bar", "Switch role, WS, or menu"},
	{"Ctrl+h / j / k / l", "Navigate Editor splits", "Alt+? / F1", "Key guide (or Ctrl+b ?)"},
}

var wideTreeRows = []keyRow{
	{"Space e / Space E", "Open tree (file or root)", "Space a / A (Vis)", "Send or stage lines to AI"},
	{"h/l or Left/Right", "Parent dir or open entry", "Space il / if", "Send line or file ref"},
	{"Enter  (in tree)", "Confirm and open entry", "Space ia / id", "Stage file or diagnostics"},
	{"=      (in tree)", "Apply pending file edits", ":IdeSend[!] [sess]", "Stage range to target WS"},
	{"g? / q (in tree)", "Tree help or close tree", ":Theme [slug]", "Live-switch color themes"},
	{"Alt+g  (agy)", "Next waiting subagent", "Alt+g  (claude)", "Toggle extended thinking"},
}

// UseCompact determines whether the compact 80x24 cheatsheet tier should be used.
func UseCompact(cols, rows int, forceSpacious bool) bool {
	if forceSpacious {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("IDE_KEYS_STYLE"))) {
	case "compact":
		return true
	case "spacious", "wide":
		return false
	}
	return (cols > 0 && cols < 104) || (rows > 0 && rows < 30)
}

// RenderLines returns the formatted IDE keybinding cheatsheet lines.
func RenderLines(cols, rows int, forceSpacious bool) []string {
	_, esc, _ := theme.LoadActivePalette(false)
	cOrg, cB01, cBlu := esc["ORANGE"], esc["BASE01"], esc["BLUE"]
	cCyn, cB0, cRst := esc["CYAN"], esc["BASE0"], esc["RESET"]
	nf := ansi.UseNerdFonts()
	titleIco := ""
	if nf {
		titleIco = "\uEBC8 "
	}
	rule := "─"
	compact := UseCompact(cols, rows, forceSpacious)
	var lines []string

	if compact {
		hdrPad := "           "
		if nf {
			hdrPad = "         "
		}
		lines = append(lines, fmt.Sprintf(
			" %s%sIDE Workspace & Agent Fleet Keybindings%s%s[q / Esc / F1 to close]%s",
			cOrg, titleIco, cB01, hdrPad, cRst,
		))
		addCompact := func(lTitle string, lBar int, rTitle string, rBar int, rows []keyRow) {
			lines = append(lines, fmt.Sprintf(
				" %s── %s%s %s%s  ── %s%s %s%s%s",
				cB01, cBlu, lTitle, cB01, strings.Repeat(rule, lBar),
				cBlu, rTitle, cB01, strings.Repeat(rule, rBar), cRst,
			))
			for _, r := range rows {
				lines = append(lines, fmt.Sprintf(
					" %s%-17s%s %-17s  %s%-17s%s %s%s",
					cCyn, r.lKey, cB0, r.lDesc, cCyn, r.rKey, cB0, r.rDesc, cRst,
				))
			}
		}
		addCompact("PANES & LAYOUT", 19, "SESSIONS & SWITCHER", 13, compactPaneRows)
		addCompact("EDITOR (Space = Leader)", 10, "CLIPBOARD, LINKS & HELP", 9, compactEdRows)
		addCompact("FILE TREE (mini.files)", 11, "SEND TO AI & THEMES", 13, compactTreeRows)
		return lines
	}

	hdrPad := strings.Repeat(" ", 38)
	if nf {
		hdrPad = strings.Repeat(" ", 36)
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf(
		"  %s%sIDE Workspace & Agent Fleet Keybindings%s%s[q / Esc / F1 to close]%s",
		cOrg, titleIco, cB01, hdrPad, cRst,
	))
	addWide := func(lTitle string, lBar int, rTitle string, rBar int, rows []keyRow) {
		lines = append(lines, "")
		lines = append(lines, fmt.Sprintf(
			"  %s── %s%s %s%s    ── %s%s %s%s%s",
			cB01, cBlu, lTitle, cB01, strings.Repeat(rule, lBar),
			cBlu, rTitle, cB01, strings.Repeat(rule, rBar), cRst,
		))
		for _, r := range rows {
			lines = append(lines, fmt.Sprintf(
				"  %s%-19s%s  %-28s    %s%-19s%s  %s%s",
				cCyn, r.lKey, cB0, r.lDesc, cCyn, r.rKey, cB0, r.rDesc, cRst,
			))
		}
	}
	addWide("PANES & LAYOUT", 31, "SESSIONS & SWITCHER", 26, widePaneRows)
	addWide("EDITOR (Space = Leader)", 22, "CLIPBOARD, LINKS & HELP", 22, wideEdRows)
	addWide("FILE TREE (mini.files)", 23, "SEND TO AI & THEMES", 26, wideTreeRows)
	return lines
}

// Render writes the responsive cheatsheet to w.
func Render(w io.Writer, cols, rows int) {
	for _, ln := range RenderLines(cols, rows, false) {
		_, _ = fmt.Fprintln(w, ln)
	}
}

// WriteKeysCache writes keys-cheatsheet.ans (UTF-16LE with BOM) and OSC 7501 binary cache files.
func WriteKeysCache(stateDir string) error {
	if stateDir == "" {
		stateDir = envpath.StateDir()
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	lines := RenderLines(120, 36, true)
	payload := "\x1b[?25l" + strings.Join(lines, "\r\n")
	u16 := utf16.Encode([]rune(payload))
	buf := make([]byte, 2+len(u16)*2)
	buf[0] = 0xFF
	buf[1] = 0xFE
	for i, v := range u16 {
		buf[2+i*2] = byte(v)
		buf[2+i*2+1] = byte(v >> 8)
	}
	if err := envpath.WriteFileAtomic(filepath.Join(stateDir, "keys-cheatsheet.ans"), buf); err != nil {
		return err
	}
	oscFiles := map[string]string{
		"osc-agy-idle.bin":      "\x1b]7501;state=idle:app=agy\x1b\\",
		"osc-agy-working.bin":   "\x1b]7501;state=working:app=agy\x1b\\",
		"osc-agy-approval.bin":  "\x1b]7501;state=blocked:kind=permission:app=agy\x1b\\",
		"osc-agy-done.bin":      "\x1b]7501;state=done:app=agy\x1b\\",
		"osc-agy-clear.bin":     "\x1b]7501;state=clear:app=agy\x1b\\",
		"osc-agy-error.bin":     "\x1b]7501;state=error:app=agy\x1b\\",
		"osc-state-idle.bin":    "\x1b]7501;state=clear\x1b\\",
		"osc-state-running.bin": "\x1b]7501;state=working\x1b\\",
		"osc-state-done.bin":    "\x1b]7501;state=done\x1b\\",
	}
	for name, data := range oscFiles {
		_ = envpath.WriteFileAtomic(filepath.Join(stateDir, name), []byte(data))
	}
	return nil
}

// Run prints the responsive keybinding cheatsheet and waits for dismissal on interactive TTYs.
func Run() int {
	cols, rows := tty.TerminalSize()
	restoreVT := tty.EnableVTProcessing()
	defer restoreVT()
	Render(os.Stdout, cols, rows)

	if !tty.IsStdioTTY() || os.Getenv("IDE_KEYS_NO_WAIT") == "1" {
		return 0
	}
	rc, err := tty.OpenRawConsole()
	if err != nil {
		return 0
	}
	defer rc.Close()
	for {
		ev := rc.ReadKeyEvent()
		switch ev.Kind {
		case "eof", "esc", "f1", "enter":
			return 0
		case "char":
			if ev.Rune == 'q' || ev.Rune == 'Q' || ev.Rune == '?' || ev.Rune == ' ' || (ev.Ctrl && ev.Rune == 'c') {
				return 0
			}
		}
	}
}
