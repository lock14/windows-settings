//go:build windows

// Package launcher implements the interactive workspace creator card (new),
// directory picker (dir), AI agent selector card (agent), and fzf fleet switcher (switch).
package launcher

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/hooks"
	"github.com/lock14/windows-settings/internal/keymap"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/workspace"
	"github.com/lock14/windows-settings/internal/zellij"
)

// NewCardOpts configures `ide new`.
type NewCardOpts struct {
	NameArg          string
	Layout           string
	RequestedAI      string
	AIFromFlag       bool
	Detach           bool
	Desktop          bool
	NewWindow        bool
	RequestedBackend string
	DryRun           bool
	RepoRoot         string
}

func agentCandidates(cur string) []string {
	var list []string
	if cur != "" && cur != "shell" && cur != "agy" && cur != "claude" && cur != "codex" {
		list = append(list, cur)
	}
	for _, std := range []string{"agy", "claude", "codex"} {
		found := false
		for _, ex := range list {
			if ex == std {
				found = true
				break
			}
		}
		if !found {
			list = append(list, std)
		}
	}
	return list
}

func boxBorder(left, right, label, labelColor string, innerW int, esc map[string]string) string {
	if label == "" {
		return esc["BASE01"] + left + strings.Repeat("─", innerW) + right + esc["RESET"]
	}
	lblW := ansi.VisibleWidth(label)
	if lblW+2 >= innerW {
		clipped := ansi.TruncVisible(label, max(1, innerW-2), "…")
		rem := max(0, innerW-ansi.VisibleWidth(clipped)-1)
		return esc["BASE01"] + left + "─" + esc["RESET"] + labelColor + clipped + esc["RESET"] +
			esc["BASE01"] + strings.Repeat("─", rem) + right + esc["RESET"]
	}
	rightBars := max(1, innerW-lblW-2)
	return esc["BASE01"] + left + "──" + esc["RESET"] + labelColor + label + esc["RESET"] +
		esc["BASE01"] + strings.Repeat("─", rightBars) + right + esc["RESET"]
}

func boxRow(body string, innerW int, esc map[string]string) string {
	return esc["BASE01"] + "│" + esc["RESET"] + ansi.PadVisible(body, innerW) + esc["BASE01"] + "│" + esc["RESET"]
}

func stepWordBack(runes []rune, pos int) int {
	p := min(max(0, pos), len(runes))
	for p > 0 && unicode.IsSpace(runes[p-1]) {
		p--
	}
	for p > 0 && !unicode.IsSpace(runes[p-1]) && runes[p-1] != '/' && runes[p-1] != '\\' && runes[p-1] != '-' {
		p--
	}
	return p
}

func stepWordFwd(runes []rune, pos int) int {
	p := min(max(0, pos), len(runes))
	for p < len(runes) && unicode.IsSpace(runes[p]) {
		p++
	}
	for p < len(runes) && !unicode.IsSpace(runes[p]) && runes[p] != '/' && runes[p] != '\\' && runes[p] != '-' {
		p++
	}
	return p
}

func renderNewCardFrame(buf []rune, cursor int, agents []string, agentIdx int, layout, errMsg string,
	fromSwitcher bool, liveZ map[string]string) {
	_, esc, _ := theme.LoadActivePalette(false)
	cols, rows := tty.TerminalSize()
	cols = max(44, cols)
	rows = max(13, rows)
	cardW := min(74, cols-2)
	innerW := cardW - 2
	topRow := max(1, (rows-11)/2+1)
	leftCol := max(1, (cols-cardW)/2+1)
	leftPad := strings.Repeat(" ", leftCol-1)

	ptr := "*"
	if ansi.UseNerdFonts() {
		ptr = "▸"
	}
	text := strings.TrimSpace(string(buf))
	sessVal := "(type a workspace name)"
	targetVal := filepath.Join(envpath.ShortenHome(hooks.WorkspaceParent()), "<name>")
	if hooks.HasHook("New-IdeWorkspace") {
		targetVal = "New-IdeWorkspace <name>"
	}
	previewErr := ""
	isEmpty := text == ""
	if !isEmpty {
		if cand, err := hooks.CreateWorkspaceDirectory(text, false, true); err != nil {
			sessVal, targetVal, previewErr = "-", "-", err.Error()
		} else {
			sessVal = shellutil.SanitizeNameToken(filepath.Base(strings.TrimRight(cand, `\/`)))
			if hooks.HasHook("New-IdeWorkspace") {
				targetVal = "New-IdeWorkspace " + text
			} else if envpath.IsDir(cand) {
				targetVal = envpath.ShortenHome(cand) + " (exists)"
			} else {
				targetVal = envpath.ShortenHome(cand) + " (mkdir)"
			}
		}
	}
	effErr := errMsg
	if effErr == "" {
		effErr = previewErr
	}

	const pfx = "  New IDE > "
	fieldBudget := max(8, innerW-len(pfx)-2)
	viewStart := 0
	if cursor >= fieldBudget {
		viewStart = cursor - fieldBudget + 1
	}
	end := min(len(buf), viewStart+fieldBudget)
	vis := string(buf[viewStart:end])
	promptBody := esc["YELLOW"] + pfx + esc["BASE1"] + vis + esc["RESET"]
	if len(buf) == 0 {
		promptBody = esc["YELLOW"] + pfx + esc["BASE01"] + "my-feature" + esc["RESET"]
	}

	pills := make([]string, 0, len(agents))
	for i, a := range agents {
		if i == agentIdx {
			pills = append(pills, esc["GREEN"]+ptr+" "+a+esc["RESET"])
		} else {
			pills = append(pills, esc["BASE01"]+a+esc["RESET"])
		}
	}
	layDesc := "3-pane inverted-T"
	if layout == "2pane" {
		layDesc = "2-pane side-by-side"
	}
	optRow := fmt.Sprintf("  %sAgent  :%s %s    %sLayout:%s %s%s%s",
		esc["BASE01"], esc["RESET"], strings.Join(pills, " "+esc["BASE01"]+"·"+esc["RESET"]+" "),
		esc["BASE01"], esc["RESET"], esc["CYAN"], layDesc, esc["RESET"])

	sessNote := ""
	if !isEmpty && liveZ[sessVal] == "live" {
		sessNote = " " + esc["YELLOW"] + "(active - Enter attaches)" + esc["RESET"]
	}
	sessCol := esc["CYAN"]
	if isEmpty {
		sessCol = esc["BASE01"]
	}
	sessFit := ansi.TruncVisible(sessVal, max(8, innerW-14-ansi.VisibleWidth(sessNote)), "…")
	sessRow := fmt.Sprintf("  %sSession:%s %s%s%s%s",
		esc["BASE01"], esc["RESET"], sessCol, sessFit, esc["RESET"], sessNote)

	tgtCol := esc["BASE0"]
	if isEmpty {
		tgtCol = esc["BASE01"]
	}
	tgtRow := fmt.Sprintf("  %sTarget :%s %s%s%s", esc["BASE01"], esc["RESET"], tgtCol,
		ansi.TruncVisible(targetVal, max(8, innerW-13), "…"), esc["RESET"])
	statusRow := ""
	if effErr != "" {
		statusRow = "  " + esc["RED"] + ansi.TruncVisible(effErr, max(8, innerW-4), "…") + esc["RESET"]
	}
	escHint := "Esc: cancel"
	if fromSwitcher {
		escHint = "Esc: back"
	}
	hints := []string{"Enter: create", "Tab: agent", "Alt+2: layout", "Alt+o: open dir", escHint}
	footer := keymap.FormatCardFooter(hints, innerW)

	cardLines := []string{
		boxBorder("╭", "╮", " New IDE Workspace ", esc["BLUE"], innerW, esc),
		boxRow("", innerW, esc),
		boxRow(promptBody, innerW, esc),
		boxRow("", innerW, esc),
		boxRow(optRow, innerW, esc),
		boxRow(sessRow, innerW, esc),
		boxRow(tgtRow, innerW, esc),
		boxRow(statusRow, innerW, esc),
		boxRow("", innerW, esc),
		boxBorder("╰", "╯", footer, esc["BASE01"], innerW, esc),
	}
	var sb strings.Builder
	sb.WriteString("\x1b[?25l\x1b[H")
	for r := 1; r < topRow; r++ {
		sb.WriteString("\x1b[K\r\n")
	}
	for _, cl := range cardLines {
		sb.WriteString(leftPad)
		sb.WriteString(cl)
		sb.WriteString("\x1b[K\r\n")
	}
	sb.WriteString("\x1b[J")
	cRow := topRow + 2
	cCol := leftCol + 1 + len(pfx) + (cursor - viewStart)
	fmt.Fprintf(&sb, "\x1b[%d;%dH\x1b[?25h", cRow, cCol)
	_, _ = os.Stdout.WriteString(sb.String())
}

// RunNew executes `ide new` with direct arg, scripted replay, pipe, or interactive card.
func RunNew(opts NewCardOpts, stdout, stderr io.Writer) int {
	curLayout := "3pane"
	if opts.Layout == "2pane" {
		curLayout = "2pane"
	}
	validatedAI := envpath.ValidateAICLIName(opts.RequestedAI, opts.AIFromFlag)
	if validatedAI == "" {
		_, _ = fmt.Fprintf(stderr, "Error: Unknown or missing AI agent '%s'.\n", opts.RequestedAI)
		return 1
	}
	agents := agentCandidates(validatedAI)
	agentIdx := 0
	for i, a := range agents {
		if a == validatedAI {
			agentIdx = i
			break
		}
	}
	aiExplicit := opts.AIFromFlag

	completeLaunch := func(rawName string, isTTY bool) int {
		dir, err := hooks.CreateWorkspaceDirectory(rawName, isTTY, opts.DryRun)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "Error: %s\n", err)
			return 1
		}
		_ = os.Setenv("IDE_WORKSPACE_RESOLVED", "1")
		defer func() { _ = os.Unsetenv("IDE_WORKSPACE_RESOLVED") }()
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg:     dir,
			Layout:           curLayout,
			RequestedBackend: opts.RequestedBackend,
			RequestedAI:      agents[agentIdx],
			AIFromFlag:       aiExplicit,
			Detach:           opts.Detach,
			Desktop:          opts.Desktop,
			NewWindow:        opts.NewWindow,
			DryRun:           opts.DryRun,
			RepoRoot:         opts.RepoRoot,
			OnSwitchAgent: func(cli, sess string) int {
				return RunAgent(cli, sess, opts.RepoRoot, stdout, stderr)
			},
		}, stdout, stderr)
	}

	if name := strings.TrimSpace(opts.NameArg); name != "" {
		return completeLaunch(name, tty.IsStdioTTY())
	}

	// Scripted input hook for automated testing.
	if rawKeys, ok := os.LookupEnv("WS_IDE_NEW_INPUT"); ok {
		var buf []rune
		pos := 0
		kr := []rune(rawKeys)
		for k := 0; k < len(kr); k++ {
			ch := kr[k]
			if ch == 27 {
				if k+2 < len(kr) && kr[k+1] == '[' && kr[k+2] == 'Z' {
					agentIdx = (agentIdx - 1 + len(agents)) % len(agents)
					aiExplicit = true
					k += 2
					continue
				}
				if k+1 < len(kr) && kr[k+1] == '2' {
					if curLayout == "2pane" {
						curLayout = "3pane"
					} else {
						curLayout = "2pane"
					}
					k++
					continue
				}
				if k+1 < len(kr) && (kr[k+1] == 'o' || kr[k+1] == 'O') {
					_ = os.Unsetenv("WS_IDE_NEW_INPUT")
					return RunDir(DirOpts{
						QueryArg: strings.TrimSpace(string(buf)), Layout: curLayout,
						RequestedAI: agents[agentIdx], AIFromFlag: aiExplicit,
						Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
						RequestedBackend: opts.RequestedBackend, DryRun: opts.DryRun, RepoRoot: opts.RepoRoot,
					}, stdout, stderr)
				}
				return 0
			}
			switch ch {
			case 3:
				return 0
			case '\t':
				agentIdx = (agentIdx + 1) % len(agents)
				aiExplicit = true
			case 8, 127:
				if pos > 0 {
					buf = append(buf[:pos-1], buf[pos:]...)
					pos--
				}
			case 21:
				buf = buf[pos:]
				pos = 0
			case 23:
				nw := stepWordBack(buf, pos)
				if nw < pos {
					buf = append(buf[:nw], buf[pos:]...)
					pos = nw
				}
			case '\r', '\n':
				if strings.TrimSpace(string(buf)) == "" {
					return 0
				}
				return completeLaunch(strings.TrimSpace(string(buf)), false)
			default:
				if ch >= 32 {
					buf = append(buf[:pos], append([]rune{ch}, buf[pos:]...)...)
					pos++
				}
			}
		}
		if strings.TrimSpace(string(buf)) == "" {
			return 0
		}
		return completeLaunch(strings.TrimSpace(string(buf)), false)
	}

	if !tty.IsStdioTTY() {
		if tty.StdinFileType() == tty.FileTypePipe || tty.StdinFileType() == tty.FileTypeDisk {
			data, _ := io.ReadAll(os.Stdin)
			line := strings.TrimSpace(strings.Split(string(data), "\n")[0])
			if line == "" {
				return 0
			}
			return completeLaunch(line, false)
		}
		_, _ = fmt.Fprintln(stderr, "Error: 'ide new' without a workspace name requires an interactive terminal.")
		return 1
	}

	rc, err := tty.OpenRawConsole()
	if err != nil {
		return 1
	}
	fromSwitcher := os.Getenv("IDE_FROM_SWITCHER") == "1"
	liveZ := zellij.LiveSessionMap()
	var buf []rune
	pos := 0
	errMsg := ""
	action := "cancel"
	createdDir := ""

	_, _ = os.Stdout.WriteString("\x1b[?1049h")
	cleanupScreen := func() {
		_, _ = os.Stdout.WriteString("\x1b[?25h\x1b[?1049l")
		rc.Close()
	}
	flipOpenRune := rune('o')
	if strings.HasPrefix(keymap.CreateWSFlipOpenKey, "alt-") && len(keymap.CreateWSFlipOpenKey) == 5 {
		flipOpenRune = rune(keymap.CreateWSFlipOpenKey[4])
	}
	layoutRune := rune('2')
	if strings.HasPrefix(keymap.CreateWSLayoutKey, "alt-") && len(keymap.CreateWSLayoutKey) == 5 {
		layoutRune = rune(keymap.CreateWSLayoutKey[4])
	}
	abortRune := rune('w')
	if strings.HasPrefix(keymap.SwitcherAbortKey, "alt-") && len(keymap.SwitcherAbortKey) == 5 {
		abortRune = rune(keymap.SwitcherAbortKey[4])
	}
	for {
		renderNewCardFrame(buf, pos, agents, agentIdx, curLayout, errMsg, fromSwitcher, liveZ)
		ev := rc.ReadKeyEvent()
		switch {
		case ev.Kind == "resize":
			continue
		case ev.Kind == "eof", ev.Kind == "esc", (ev.Alt && ev.Rune == abortRune), (ev.Ctrl && ev.Rune == 'c'):
			if fromSwitcher && ev.Kind == "esc" {
				action = "switcher"
			}
			goto done
		case ev.Alt && ev.Rune == flipOpenRune:
			action = "dir"
			goto done
		case ev.Alt && ev.Rune == layoutRune:
			if curLayout == "2pane" {
				curLayout = "3pane"
			} else {
				curLayout = "2pane"
			}
		case ev.Kind == "tab":
			if ev.Shift {
				agentIdx = (agentIdx - 1 + len(agents)) % len(agents)
			} else {
				agentIdx = (agentIdx + 1) % len(agents)
			}
			aiExplicit = true
		case ev.Kind == "enter":
			name := strings.TrimSpace(string(buf))
			if name == "" {
				errMsg = "Enter a workspace name or press Esc to cancel."
				continue
			}
			cleanupScreen()
			dir, cerr := hooks.CreateWorkspaceDirectory(name, true, opts.DryRun)
			if cerr != nil {
				_, _ = fmt.Fprintf(stderr, "Error: %s\n", cerr)
				return 1
			}
			createdDir = dir
			action = "launch"
			goto afterCleanup
		case ev.Kind == "left":
			if ev.Ctrl || ev.Alt {
				pos = stepWordBack(buf, pos)
			} else if pos > 0 {
				pos--
			}
		case ev.Kind == "right":
			if ev.Ctrl || ev.Alt {
				pos = stepWordFwd(buf, pos)
			} else if pos < len(buf) {
				pos++
			}
		case ev.Kind == "home", (ev.Ctrl && ev.Rune == 'a'):
			pos = 0
		case ev.Kind == "end", (ev.Ctrl && ev.Rune == 'e'):
			pos = len(buf)
		case ev.Kind == "backspace":
			if ev.Alt || ev.Ctrl {
				nw := stepWordBack(buf, pos)
				if nw < pos {
					buf = append(buf[:nw], buf[pos:]...)
					pos = nw
					errMsg = ""
				}
			} else if pos > 0 {
				buf = append(buf[:pos-1], buf[pos:]...)
				pos--
				errMsg = ""
			}
		case ev.Kind == "delete", (ev.Ctrl && ev.Rune == 'd'):
			if pos < len(buf) {
				buf = append(buf[:pos], buf[pos+1:]...)
				errMsg = ""
			}
		case ev.Ctrl && ev.Rune == 'w':
			nw := stepWordBack(buf, pos)
			if nw < pos {
				buf = append(buf[:nw], buf[pos:]...)
				pos = nw
				errMsg = ""
			}
		case ev.Ctrl && ev.Rune == 'u':
			buf = buf[pos:]
			pos = 0
			errMsg = ""
		case ev.Ctrl && ev.Rune == 'k':
			buf = buf[:pos]
			errMsg = ""
		case ev.Kind == "char" && !ev.Alt && !ev.Ctrl && ev.Rune >= 32:
			buf = append(buf[:pos], append([]rune{ev.Rune}, buf[pos:]...)...)
			pos++
			errMsg = ""
		}
	}
done:
	cleanupScreen()
afterCleanup:
	switch action {
	case "launch":
		_ = os.Setenv("IDE_WORKSPACE_RESOLVED", "1")
		defer func() { _ = os.Unsetenv("IDE_WORKSPACE_RESOLVED") }()
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg: createdDir, Layout: curLayout, RequestedBackend: opts.RequestedBackend,
			RequestedAI: agents[agentIdx], AIFromFlag: aiExplicit,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			DryRun: opts.DryRun, RepoRoot: opts.RepoRoot,
			OnSwitchAgent: func(cli, sess string) int {
				return RunAgent(cli, sess, opts.RepoRoot, stdout, stderr)
			},
		}, stdout, stderr)
	case "dir":
		return RunDir(DirOpts{
			QueryArg: strings.TrimSpace(string(buf)), Layout: curLayout,
			RequestedAI: agents[agentIdx], AIFromFlag: aiExplicit,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			RequestedBackend: opts.RequestedBackend, DryRun: opts.DryRun, RepoRoot: opts.RepoRoot,
		}, stdout, stderr)
	case "switcher":
		_ = os.Unsetenv("IDE_FROM_SWITCHER")
		return RunSwitcher(SwitchOpts{
			Layout: curLayout, RequestedAI: agents[agentIdx], AIFromFlag: aiExplicit,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			RequestedBackend: opts.RequestedBackend, RepoRoot: opts.RepoRoot,
		}, stdout, stderr)
	}
	return 0
}
