//go:build windows

package launcher

import (
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/keymap"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/zellij"
)

type agentChoice struct {
	label     string
	target    string
	isRestart bool
}

func readPIDFile(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || n <= 0 || n > math.MaxUint32 {
		return 0
	}
	return n
}

func isProcessAlive(pid int) bool {
	if pid <= 0 || pid > math.MaxUint32 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = syscall.CloseHandle(h)
	return true
}

func renderAgentCard(sess, curCLI, curState string, choices []agentChoice, selIdx int, fromSwitcher bool) {
	_, esc, _ := theme.LoadActivePalette(false)
	cols, rows := tty.TerminalSize()
	cols = max(40, cols)
	rows = max(12, rows)
	cardW := min(62, cols-2)
	innerW := cardW - 2
	topRow := max(1, (rows-(len(choices)+6))/2+1)
	leftPad := strings.Repeat(" ", max(0, (cols-cardW)/2))

	ptr := ">"
	if ansi.UseNerdFonts() {
		ptr = "▸"
	}
	stCol := theme.StateColor(curState, esc)
	lines := []string{
		boxBorder("╭", "╮", fmt.Sprintf(" AI Agent · %s ", sess), esc["BLUE"], innerW, esc),
		boxRow("", innerW, esc),
		boxRow(fmt.Sprintf("  %sCurrent:%s %s%s%s   %sState:%s %s%s%s",
			esc["BASE01"], esc["RESET"], esc["YELLOW"], curCLI, esc["RESET"],
			esc["BASE01"], esc["RESET"], stCol, curState, esc["RESET"]), innerW, esc),
		boxRow("", innerW, esc),
	}
	for i, ch := range choices {
		if i == selIdx {
			row := fmt.Sprintf("  %s%s %d. %s%s", esc["GREEN"], ptr, i+1, ch.label, esc["RESET"])
			lines = append(lines, boxRow(row, innerW, esc))
		} else {
			row := fmt.Sprintf("    %s%d.%s %s%s%s",
				esc["BASE01"], i+1, esc["RESET"], esc["BASE0"], ch.label, esc["RESET"])
			lines = append(lines, boxRow(row, innerW, esc))
		}
	}
	lines = append(lines, boxRow("", innerW, esc))
	escHint := "Esc: cancel"
	if fromSwitcher {
		escHint = "Esc: back"
	}
	hints := []string{"Enter: apply", "j k: move", fmt.Sprintf("1-%d: pick", len(choices)), escHint}
	footer := keymap.FormatCardFooter(hints, innerW)
	lines = append(lines, boxBorder("╰", "╯", footer, esc["BASE01"], innerW, esc))

	var sb strings.Builder
	sb.WriteString("\x1b[?25l\x1b[H")
	for r := 1; r < topRow; r++ {
		sb.WriteString("\x1b[K\r\n")
	}
	for _, cl := range lines {
		sb.WriteString(leftPad)
		sb.WriteString(cl)
		sb.WriteString("\x1b[K\r\n")
	}
	sb.WriteString("\x1b[J")
	_, _ = os.Stdout.WriteString(sb.String())
}

// RunAgent switches or restarts the AI CLI agent inside a session without closing Editor/Shell.
func RunAgent(cliArg, sessArg, repoRoot string, stdout, stderr io.Writer) int {
	sess := fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	isLiveZ := zellij.LiveSessionMap()[sess] == "live"
	_, hasPipe := nvimrpc.ListLiveIdePipes()[sess]
	if meta == nil && !isLiveZ && !hasPipe {
		_, _ = fmt.Fprintf(stderr, "Error: No active IDE session named '%s'.\n", sess)
		return 1
	}

	stateDir := envpath.StateDir()
	curCLI := "agy"
	rawSt := "IDLE"
	if meta != nil {
		if meta.AICLI != "" {
			curCLI = meta.AICLI
		}
		if meta.AgentState != "" {
			rawSt = strings.ToUpper(meta.AgentState)
		}
	}
	if envpath.IsFile(filepath.Join(stateDir, sess+".ai-shell")) {
		rawSt = "SHELL"
	}
	if rawSt == "RUNNING" {
		rawSt = "WORKING"
	}
	if rawSt == "APPROVAL" {
		rawSt = "ATTN"
	}

	fromSwitcher := os.Getenv("IDE_FROM_SWITCHER") == "1"
	chosenCLI := ""
	isRestart := false

	if req := strings.TrimSpace(cliArg); req != "" {
		if strings.EqualFold(req, "restart") {
			chosenCLI = curCLI
			if chosenCLI == "shell" {
				chosenCLI = "agy"
			}
			isRestart = true
		} else {
			validated := envpath.ValidateAICLIName(req, true)
			if validated == "" {
				_, _ = fmt.Fprintf(stderr, "Error: Unknown or unavailable AI CLI '%s'.\n", req)
				return 1
			}
			chosenCLI = validated
			isRestart = strings.EqualFold(chosenCLI, curCLI)
		}
	} else {
		restartTarget := curCLI
		if restartTarget == "shell" {
			restartTarget = "agy"
		}
		choices := []agentChoice{{label: "Restart " + restartTarget, target: restartTarget, isRestart: true}}
		for _, c := range agentCandidates(curCLI) {
			if !strings.EqualFold(c, restartTarget) {
				choices = append(choices, agentChoice{label: "Switch to " + c, target: c})
			}
		}
		selIdx := 0
		if rawSt == "QUOTA" && len(choices) > 1 {
			selIdx = 1
		}

		if inp, ok := os.LookupEnv("WS_IDE_AGENT_INPUT"); ok {
			for _, ch := range inp {
				if ch == 27 || ch == 'q' || ch == 'Q' {
					return 0
				}
				if ch == 'j' || ch == 'J' || ch == '\t' {
					selIdx = (selIdx + 1) % len(choices)
					continue
				}
				if ch == 'k' || ch == 'K' {
					selIdx = (selIdx - 1 + len(choices)) % len(choices)
					continue
				}
				if ch >= '1' && ch <= '9' {
					if idx := int(ch - '1'); idx < len(choices) {
						selIdx = idx
						break
					}
				}
				if ch == '\r' || ch == '\n' {
					break
				}
			}
			chosenCLI = choices[selIdx].target
			isRestart = choices[selIdx].isRestart
		} else if !tty.IsStdioTTY() {
			_, _ = fmt.Fprintln(stderr, "Error: 'ide agent' without a CLI argument requires an interactive terminal.")
			return 1
		} else {
			rc, err := tty.OpenRawConsole()
			if err != nil {
				return 1
			}
			_, _ = os.Stdout.WriteString("\x1b[?1049h")
			cancelled := false
			for {
				renderAgentCard(sess, curCLI, rawSt, choices, selIdx, fromSwitcher)
				ev := rc.ReadKeyEvent()
				switch {
				case ev.Kind == "resize":
					continue
				case ev.Kind == "eof", ev.Kind == "esc", (ev.Kind == "char" && (ev.Rune == 'q' || ev.Rune == 'Q')):
					cancelled = true
					goto doneCard
				case ev.Kind == "down", (ev.Kind == "char" && (ev.Rune == 'j' || ev.Rune == 'J')):
					selIdx = (selIdx + 1) % len(choices)
				case ev.Kind == "up", (ev.Kind == "char" && (ev.Rune == 'k' || ev.Rune == 'K')):
					selIdx = (selIdx - 1 + len(choices)) % len(choices)
				case ev.Kind == "tab":
					if ev.Shift {
						selIdx = (selIdx - 1 + len(choices)) % len(choices)
					} else {
						selIdx = (selIdx + 1) % len(choices)
					}
				case ev.Kind == "char" && ev.Rune >= '1' && ev.Rune <= '9':
					if idx := int(ev.Rune - '1'); idx < len(choices) {
						selIdx = idx
						goto doneCard
					}
				case ev.Kind == "enter":
					goto doneCard
				}
			}
		doneCard:
			_, _ = os.Stdout.WriteString("\x1b[?25h\x1b[?1049l")
			rc.Close()
			if cancelled {
				if fromSwitcher {
					_ = os.Unsetenv("IDE_FROM_SWITCHER")
					return RunSwitcher(SwitchOpts{RepoRoot: repoRoot}, stdout, stderr)
				}
				return 0
			}
			chosenCLI = choices[selIdx].target
			isRestart = choices[selIdx].isRestart
		}
	}

	now := time.Now().UTC().Unix()
	if meta == nil {
		meta = fleet.NewSessionRecord(sess)
	}
	meta.AICLI = chosenCLI
	meta.AgentState = "idle"
	meta.AgentMessage = ""
	meta.StateTS = now
	meta.AttnTS = 0
	_ = fleet.SaveSessionState(meta)

	if isLiveZ {
		switchPath := filepath.Join(stateDir, sess+".ai-switch")
		_ = envpath.WriteFileAtomic(switchPath, []byte(chosenCLI+"\n"))
		supPID := readPIDFile(filepath.Join(stateDir, sess+".ai-supervisor"))
		actPID := readPIDFile(filepath.Join(stateDir, sess+".ai-active"))
		shPID := readPIDFile(filepath.Join(stateDir, sess+".ai-shell"))
		supAlive := isProcessAlive(supPID)
		childPID := 0
		if isProcessAlive(actPID) {
			childPID = actPID
		} else if isProcessAlive(shPID) {
			childPID = shPID
		}
		if supAlive && childPID > 0 && childPID != supPID {
			cmd := exec.Command("taskkill.exe", "/PID", strconv.Itoa(childPID), "/T", "/F")
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			_ = cmd.Run()
		} else if !supAlive && childPID == 0 {
			_ = os.Remove(switchPath)
			respawned := false
			if envpath.WasmBarDeployed() {
				respawned = zellij.Pipe(sess, "ws-ide-role", "respawn:ai", 1500*time.Millisecond)
			}
			if !respawned {
				if aiPane := zellij.GetRolePaneID(sess, "ai"); aiPane != "" {
					exe, _ := os.Executable()
					_, _ = zellij.SessionAction(sess, 1500*time.Millisecond,
						"new-pane", "--in-place", "--close-replaced-pane", "--pane-id", aiPane,
						"--", exe, "_internal", "pane-init", "ai")
				}
			}
		}
		if zellij.IsCurrentSession(sess) && !fromSwitcher {
			zellij.SelectRolePane(sess, "ai", true)
		}
	}

	if cliArg != "" && !fromSwitcher {
		if isRestart {
			_, _ = fmt.Fprintf(stdout, "Restarted AI agent (%s) in session '%s'.\n", chosenCLI, sess)
		} else {
			_, _ = fmt.Fprintf(stdout, "Switched AI agent in session '%s' to %s.\n", sess, chosenCLI)
		}
	}
	return 0
}
