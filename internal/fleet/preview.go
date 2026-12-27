//go:build windows

package fleet

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/vcs"
	"github.com/lock14/windows-settings/internal/zellij"
)

// PreviewFrame holds one rendered session preview snapshot.
type PreviewFrame struct {
	State string
	Live  bool
	Text  string
}

// RenderSessionPreviewFrame builds a single ANSI session preview snapshot.
func RenderSessionPreviewFrame(sess string) PreviewFrame {
	meta := ReadSessionState(sess)
	liveZ := zellij.LiveSessionMap()
	_, esc, _ := theme.LoadActivePalette(false)
	nf := ansi.UseNerdFonts()
	isLive := liveZ[sess] == "live"
	isCur := isLive && zellij.IsCurrentSession(sess)

	statusTag := esc["BASE01"] + "SAVED (stopped)" + esc["RESET"]
	if isCur {
		statusTag = esc["CYAN"] + "LIVE (current)" + esc["RESET"]
	} else if isLive {
		statusTag = esc["GREEN"] + "LIVE" + esc["RESET"]
	}

	workDir, initRoot, aiCLI, layout := "", "", "agy", "3pane"
	agentMsg, quitErr := "", ""
	rawSt := "IDLE"
	if meta != nil {
		workDir = meta.Workdir
		if workDir == "" {
			workDir = meta.Root
		}
		initRoot = meta.Root
		if initRoot == "" {
			initRoot = workDir
		}
		if meta.AICLI != "" {
			aiCLI = meta.AICLI
		}
		if meta.Layout != "" {
			layout = meta.Layout
		}
		if meta.AgentState != "" {
			rawSt = strings.ToUpper(meta.AgentState)
		}
		agentMsg = meta.AgentMessage
		quitErr = meta.QuitError
	}
	if isLive && envpath.IsFile(envpath.StateDir()+`\`+sess+".ai-shell") {
		rawSt = "SHELL"
	}
	if rawSt == "RUNNING" {
		rawSt = "WORKING"
	}
	if rawSt == "APPROVAL" {
		rawSt = "ATTN"
	}
	cSt := theme.StateColor(rawSt, esc)

	cols := 64
	if c, err := strconv.Atoi(strings.TrimSpace(os.Getenv("FZF_PREVIEW_COLUMNS"))); err == nil && c > 0 {
		cols = max(36, c-2)
	}
	rows := 28
	if r, err := strconv.Atoi(strings.TrimSpace(os.Getenv("FZF_PREVIEW_LINES"))); err == nil && r > 0 {
		rows = max(10, r)
	}

	hdrIco := ""
	if nf {
		hdrIco = "\uEBC8 "
	}
	lines := []string{
		fmt.Sprintf(" %s%s%s%s  %s  %s·%s  %s%s%s  %s·%s  %s%s%s (%s%s%s)",
			esc["BLUE"], hdrIco, sess, esc["RESET"], statusTag,
			esc["BASE01"], esc["RESET"], esc["BASE0"], layout, esc["RESET"],
			esc["BASE01"], esc["RESET"], esc["YELLOW"], aiCLI, esc["RESET"],
			cSt, rawSt, esc["RESET"],
		),
	}
	if workDir != "" {
		divNote := ""
		if initRoot != "" && !strings.EqualFold(strings.TrimRight(initRoot, `\/`), strings.TrimRight(workDir, `\/`)) {
			divNote = fmt.Sprintf(" %s(root: %s)%s", esc["BASE01"], envpath.ShortenHome(initRoot), esc["RESET"])
		}
		lines = append(lines, fmt.Sprintf(" %sDir   :%s %s%s%s%s",
			esc["BASE01"], esc["RESET"], esc["BASE0"], envpath.ShortenHome(workDir), esc["RESET"], divNote))
	}
	var git vcs.SummaryResult
	if workDir != "" {
		git = vcs.Summary(workDir)
	}
	if git.Branch != "" {
		gitCol := esc["GREEN"]
		if git.Dirty {
			gitCol = esc["YELLOW"]
		}
		prLink := ""
		if git.PRURL != "" {
			prLink = fmt.Sprintf(" %s(%s)%s", esc["BASE01"], git.PRURL, esc["RESET"])
		}
		lines = append(lines, fmt.Sprintf(" %sBranch:%s %s%s%s%s",
			esc["BASE01"], esc["RESET"], gitCol, git.Detail, esc["RESET"], prLink))
	}
	if agentMsg != "" {
		lines = append(lines, fmt.Sprintf(" %sNote  :%s %s%s%s",
			esc["BASE01"], esc["RESET"], esc["BASE0"], agentMsg, esc["RESET"]))
	}
	if quitErr != "" {
		lines = append(lines, fmt.Sprintf(" %sGuard : %s%s", esc["RED"], quitErr, esc["RESET"]))
	}
	lines = append(lines, fmt.Sprintf(" %s%s%s", esc["BASE01"], strings.Repeat("─", max(20, cols)), esc["RESET"]))

	hdrWrapped := 0
	for _, hl := range lines {
		hdrWrapped += ansi.WrappedRowCount(hl, cols)
	}
	availBody := max(4, rows-hdrWrapped-1)

	if isLive {
		aiPane := zellij.GetRolePaneID(sess, "ai")
		if aiPane == "" {
			aiPane = "terminal_0"
		}
		dumpRaw := zellij.DumpScreen(sess, aiPane, 1200*time.Millisecond)
		captured := false
		if dumpRaw != "" {
			rawLines := strings.Split(strings.ReplaceAll(dumpRaw, "\r\n", "\n"), "\n")
			last := len(rawLines) - 1
			for last >= 0 {
				if strings.TrimSpace(ansi.StripANSI(rawLines[last])) != "" {
					break
				}
				last--
			}
			if last >= 0 {
				tail := ansi.SelectPreviewTail(rawLines[:last+1], availBody, cols)
				for _, dl := range tail {
					lines = append(lines, dl+esc["RESET"])
				}
				captured = true
			}
		}
		if !captured {
			lines = append(lines, fmt.Sprintf(" %s(Live AI pane buffer is empty)%s", esc["BASE01"], esc["RESET"]))
		}
	} else if envpath.IsDir(workDir) {
		if git.Branch != "" {
			lines = append(lines, fmt.Sprintf(
				" %sRecent commits (press Enter to launch workspace):%s", esc["BASE01"], esc["RESET"]))
			if gitBin := envpath.ResolveGit(); gitBin != "" {
				ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
				cmd := exec.CommandContext(ctx, gitBin, "-C", workDir, "log",
					"-n", strconv.Itoa(max(4, availBody-2)),
					"--color=always", "--pretty=format: %C(yellow)%h%Creset %s %C(cyan)(%cr)%Creset")
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				var buf bytes.Buffer
				cmd.Stdout = &buf
				if cmd.Run() == nil {
					for _, ln := range strings.Split(strings.TrimRight(buf.String(), "\r\n"), "\n") {
						if ln != "" {
							lines = append(lines, ln)
						}
					}
				}
				cancel()
			}
		} else {
			lines = append(lines, fmt.Sprintf(
				" %sWorkspace files (press Enter to launch workspace):%s", esc["BASE01"], esc["RESET"]))
			dirIco := "+ "
			if nf {
				dirIco = "\U000F024B "
			}
			if des, err := os.ReadDir(workDir); err == nil {
				limit := max(4, availBody-2)
				for i, de := range des {
					if i >= limit {
						break
					}
					pfx := esc["BASE0"] + "  "
					if de.IsDir() {
						pfx = esc["BLUE"] + dirIco
					}
					lines = append(lines, " "+pfx+de.Name()+esc["RESET"])
				}
			}
		}
	}

	return PreviewFrame{State: rawSt, Live: isLive, Text: strings.Join(lines, "\n")}
}

// RunSessionPreview prints one or streaming deduplicated session preview frames.
func RunSessionPreview(sess string, follow bool, maxFrames int) int {
	if !follow || ansi.ReduceMotion() {
		fmt.Println(RenderSessionPreviewFrame(sess).Text)
		return 0
	}
	interval := 250 * time.Millisecond
	if raw := strings.TrimSpace(os.Getenv("IDE_PREVIEW_INTERVAL")); raw != "" {
		if sec, err := strconv.ParseFloat(raw, 64); err == nil {
			if sec < 0.1 {
				sec = 0.1
			}
			if sec > 2.0 {
				sec = 2.0
			}
			interval = time.Duration(sec * float64(time.Second))
		}
	}
	whileWorkingOnly := os.Getenv("IDE_PREVIEW_WHILE_WORKING") == "1"
	lastText := ""
	rendered := 0
	for tick := 0; tick < 720; tick++ {
		snap := RenderSessionPreviewFrame(sess)
		if snap.Text != lastText {
			if rendered > 0 {
				_, _ = os.Stdout.WriteString("\x1b[H\x1b[2J")
			}
			_, _ = fmt.Fprintln(os.Stdout, snap.Text)
			lastText = snap.Text
			rendered++
		}
		if (maxFrames > 0 && rendered >= maxFrames) || !snap.Live || (whileWorkingOnly && snap.State != "WORKING") {
			return 0
		}
		time.Sleep(interval)
	}
	return 0
}
