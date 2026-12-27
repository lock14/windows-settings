//go:build windows

package launcher

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/keymap"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/workspace"
	"github.com/lock14/windows-settings/internal/zellij"
)

// SwitchOpts configures `ide switch`.
type SwitchOpts struct {
	SessionArg       string
	Layout           string
	RequestedAI      string
	AIFromFlag       bool
	Detach           bool
	Desktop          bool
	NewWindow        bool
	RequestedBackend string
	RepoRoot         string
}

// SwitchOrAttach attaches to or switches focus into targetSess.
func SwitchOrAttach(targetSess, focusRole string, opts SwitchOpts, stdout, stderr io.Writer) int {
	zBin := envpath.ResolveZellij()
	meta := fleet.ReadSessionState(targetSess)
	liveZ := zellij.LiveSessionMap()

	if opts.AIFromFlag && opts.RequestedAI != "" {
		RunAgent(opts.RequestedAI, targetSess, opts.RepoRoot, stdout, stderr)
		meta = fleet.ReadSessionState(targetSess)
	}
	if zellij.IsCurrentSession(targetSess) {
		if focusRole != "" {
			zellij.SelectRolePane(targetSess, focusRole, true)
		}
		return 0
	}
	if zBin == "" || opts.RequestedBackend == "wt" {
		wd := envpath.SafeGetwd()
		lay := opts.Layout
		if meta != nil {
			if meta.Workdir != "" {
				wd = meta.Workdir
			}
			if lay == "" {
				lay = meta.Layout
			}
		}
		if lay == "" {
			lay = "3pane"
		}
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg: wd, Layout: lay, RequestedBackend: opts.RequestedBackend,
			RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			RepoRoot: opts.RepoRoot,
		}, stdout, stderr)
	}

	_ = os.Setenv("ZELLIJ_CONFIG_DIR", envpath.ZellijConfigDir(opts.RepoRoot))
	wdir := envpath.SafeGetwd()
	effLay := opts.Layout
	if meta != nil {
		if envpath.IsDir(meta.Workdir) {
			wdir = meta.Workdir
		} else if envpath.IsDir(meta.Root) {
			wdir = meta.Root
		}
		if effLay == "" {
			effLay = meta.Layout
		}
	}
	if effLay == "" {
		effLay = "3pane"
	}
	zLay := "ide-3pane"
	if effLay == "2pane" {
		zLay = "ide-2pane"
	}
	if liveZ[targetSess] == "exited" {
		_ = exec.Command(zBin, "delete-session", targetSess).Run()
	}
	if focusRole != "" && liveZ[targetSess] == "live" {
		zellij.SelectRolePane(targetSess, focusRole, true)
	}
	if opts.Detach {
		if liveZ[targetSess] != "live" {
			cmd := exec.Command(zBin, "attach", "--create-background", targetSess,
				"options", "--default-layout", zLay, "--default-cwd", wdir)
			cmd.Dir = wdir
			_ = cmd.Run()
		}
		return 0
	}
	if opts.Desktop {
		cmd := exec.Command(zBin, "terminal", "--standalone", "--create",
			"--working-directory", wdir, targetSess, "options", "--default-layout", zLay)
		cmd.Dir = wdir
		_ = cmd.Start()
		return 0
	}
	var cmd *exec.Cmd
	if os.Getenv("ZELLIJ") != "" && !opts.NewWindow {
		cmd = exec.Command(zBin, "action", "switch-session", "--layout", zLay, "--cwd", wdir, targetSess)
	} else {
		cmd = exec.Command(zBin, "attach", "--create", targetSess,
			"options", "--default-layout", zLay, "--default-cwd", wdir)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

// RunSwitcher executes the interactive fzf IDE Fleet Switcher or attaches directly to SessionArg.
func RunSwitcher(opts SwitchOpts, stdout, stderr io.Writer) int {
	if cand := strings.TrimSpace(opts.SessionArg); cand != "" {
		liveZ := zellij.LiveSessionMap()
		_, hasPipe := nvimrpc.ListLiveIdePipes()[cand]
		if fleet.ReadSessionState(cand) != nil || liveZ[cand] != "" || hasPipe {
			return SwitchOrAttach(cand, "", opts, stdout, stderr)
		}
		lay := opts.Layout
		if lay == "" {
			lay = "3pane"
		}
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg: cand, Layout: lay, RequestedBackend: opts.RequestedBackend,
			RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			RepoRoot: opts.RepoRoot,
			OnSwitchAgent: func(cli, sess string) int {
				return RunAgent(cli, sess, opts.RepoRoot, stdout, stderr)
			},
		}, stdout, stderr)
	}

	if zBin := envpath.ResolveZellij(); zBin != "" && os.Getenv("ZELLIJ") != "" &&
		os.Getenv("IDE_NATIVE_ZELLIJ_SESSIONS") == "1" {
		_ = exec.Command(zBin, "action", "launch-or-focus-plugin", "--floating",
			"--move-to-focused-tab", "zellij:session-manager").Run()
		return 0
	}

	fzfBin := envpath.ResolveFzf()
	if fzfBin == "" || !tty.IsStdioTTY() {
		return fleet.PrintList(stdout, false, false, tty.IsCharTTY(os.Stdout))
	}

	exe, _ := os.Executable()
	for {
		hexMap, _, tier := theme.LoadActivePalette(false)
		entries := fleet.ClassifyFleet(true)
		if len(entries) == 0 {
			_ = os.Unsetenv("IDE_FROM_SWITCHER")
			lay := opts.Layout
			if lay == "" {
				lay = "3pane"
			}
			return RunDir(DirOpts{
				Layout: lay, RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
				Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
				RequestedBackend: opts.RequestedBackend, RepoRoot: opts.RepoRoot,
			}, stdout, stderr)
		}

		cols, _ := tty.TerminalSize()
		previewWin := "right:56%:wrap:noinfo"
		listCols := max(36, int(float64(cols)*0.44)-4)
		if cols < 90 {
			previewWin = "down:50%:wrap:noinfo"
			listCols = max(36, cols-6)
		}
		cw := fleet.MeasureColumnWidths(entries, listCols)
		rows := fleet.FormatFzfSessionRows(entries, cw)
		hdr := fleet.FormatTableHeader(cw)
		footer := keymap.FormatSessionsFooter(cols)
		heightArg := "--height=80%"
		if os.Getenv("IDE_SESSIONS_MODAL") == "1" || os.Getenv("ZELLIJ") != "" {
			heightArg = "--height=100%"
		}

		qExe := `"` + exe + `"`
		reloadCmd := qExe + " _internal sessions-lines"
		previewCmd := qExe + " _internal session-preview --follow {1}"
		fzfArgs := []string{
			"--ansi", "--delimiter=\t", "--with-nth=2..", "--multi", "--layout=reverse", heightArg,
			"--header=" + hdr, "--info=inline-right", "--prompt=" + keymap.SessionsPrompt,
			"--border=rounded", "--border-label=" + footer, "--border-label-pos=bottom",
			"--preview=" + previewCmd, "--preview-window=" + previewWin,
			"--expect=" + keymap.SessionsExpectSpec(),
			"--bind=" + keymap.SwitcherAbortKey + ":abort",
			"--bind=ctrl-r:reload(" + reloadCmd + "),f5:reload(" + reloadCmd + ")",
			"--bind=ctrl-y:execute-silent(" + qExe + " ack {+1})+reload(" + reloadCmd + ")",
			"--bind=ctrl-o:execute-silent(" + qExe + " pr {1})",
			"--bind=ctrl-x:execute-silent(" + qExe + " quit {+1})+reload(" + reloadCmd + ")",
			"--bind=f1:execute(" + qExe + " keys),alt-?:execute(" + qExe + " keys)",
			theme.FormatFzfColorFlag(hexMap, tier),
		}

		prevWhile := os.Getenv("IDE_PREVIEW_WHILE_WORKING")
		_ = os.Setenv("IDE_PREVIEW_WHILE_WORKING", "1")
		cmd := exec.Command(fzfBin, fzfArgs...)
		cmd.Stdin = strings.NewReader(strings.Join(rows, "\n") + "\n")
		cmd.Stderr = os.Stderr
		var outBuf bytes.Buffer
		cmd.Stdout = &outBuf
		err := cmd.Run()
		if prevWhile == "" {
			_ = os.Unsetenv("IDE_PREVIEW_WHILE_WORKING")
		} else {
			_ = os.Setenv("IDE_PREVIEW_WHILE_WORKING", prevWhile)
		}
		if err != nil {
			return 0
		}

		lines := strings.Split(strings.TrimRight(outBuf.String(), "\r\n"), "\n")
		if len(lines) == 0 {
			return 0
		}
		pressed := strings.TrimSpace(lines[0])
		chosen := ""
		if len(lines) >= 2 {
			chosen = strings.TrimSpace(strings.Split(lines[1], "\t")[0])
		}
		effLay := opts.Layout
		if effLay == "" {
			effLay = "3pane"
		}
		switch pressed {
		case "ctrl-n", "alt-n":
			_ = os.Setenv("IDE_FROM_SWITCHER", "1")
			return RunNew(NewCardOpts{
				Layout: effLay, RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
				Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
				RequestedBackend: opts.RequestedBackend, RepoRoot: opts.RepoRoot,
			}, stdout, stderr)
		case "alt-o":
			_ = os.Setenv("IDE_FROM_SWITCHER", "1")
			return RunDir(DirOpts{
				Layout: effLay, RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
				Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
				RequestedBackend: opts.RequestedBackend, RepoRoot: opts.RepoRoot,
			}, stdout, stderr)
		case "alt-r":
			if chosen != "" {
				_ = os.Setenv("IDE_FROM_SWITCHER", "1")
				RunAgent("", chosen, opts.RepoRoot, stdout, stderr)
				_ = os.Unsetenv("IDE_FROM_SWITCHER")
			}
			continue
		}
		if chosen != "" {
			role := ""
			switch pressed {
			case "ctrl-a", "alt-a":
				role = "ai"
			case "ctrl-e", "alt-e":
				role = "editor"
			case "ctrl-t", "alt-t":
				role = "shell"
			}
			return SwitchOrAttach(chosen, role, opts, stdout, stderr)
		}
		return 0
	}
}
