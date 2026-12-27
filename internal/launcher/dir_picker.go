//go:build windows

package launcher

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/hooks"
	"github.com/lock14/windows-settings/internal/keymap"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/vcs"
	"github.com/lock14/windows-settings/internal/workspace"
	"github.com/lock14/windows-settings/internal/zellij"
)

// DirOpts configures `ide dir`.
type DirOpts struct {
	QueryArg         string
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

// ListLauncherDirs gathers project directories from zoxide, configured workspace roots, parent, and home.
func ListLauncherDirs() []string {
	wsInfo := hooks.ConfiguredWorkspaceRoots(true)
	var results []string
	seen := map[string]bool{}
	add := func(raw string) {
		cand := strings.TrimRight(envpath.ExpandUser(raw), `\/`)
		if cand == "" || !envpath.IsDir(cand) {
			return
		}
		key := strings.ToLower(cand)
		if seen[key] {
			return
		}
		seen[key] = true
		results = append(results, cand)
	}

	if zoxBin := envpath.ResolveZoxide(); zoxBin != "" {
		cmd := exec.Command(zoxBin, "query", "-l", "--all")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		var buf bytes.Buffer
		cmd.Stdout = &buf
		if cmd.Run() != nil || buf.Len() == 0 {
			buf.Reset()
			c2 := exec.Command(zoxBin, "query", "-l")
			c2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			c2.Stdout = &buf
			_ = c2.Run()
		}
		for _, ln := range strings.Split(buf.String(), "\n") {
			raw := strings.TrimSpace(ln)
			if raw == "" {
				continue
			}
			cand := strings.TrimRight(envpath.ExpandUser(raw), `\/`)
			lowC := strings.ToLower(cand)
			for _, wr := range wsInfo.Roots {
				lowWr := strings.ToLower(wr)
				if lowC == lowWr || strings.HasPrefix(lowC, lowWr+`\`) {
					cand = wr
					break
				}
			}
			add(cand)
		}
	}

	for _, wr := range wsInfo.Roots {
		add(wr)
	}

	wsParent := strings.TrimRight(hooks.WorkspaceParent(), `\/`)
	homeDir := strings.TrimRight(envpath.UserHomeDir(), `\/`)
	scanParents := []string{wsParent}
	if homeDir != "" && !strings.EqualFold(homeDir, wsParent) {
		scanParents = append(scanParents, homeDir)
	}
	for _, sp := range scanParents {
		des, err := os.ReadDir(sp)
		if err != nil {
			continue
		}
		var names []string
		for _, de := range des {
			if de.IsDir() && !strings.HasPrefix(de.Name(), ".") {
				names = append(names, de.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			add(filepath.Join(sp, n))
		}
	}
	return results
}

// RenderDirPreview prints a TrueColor VCS and contents preview for rawDir.
func RenderDirPreview(rawDir, currentSess string, w io.Writer) int {
	clean := strings.TrimSpace(rawDir)
	if clean == "" {
		return 0
	}
	_, esc, _ := theme.LoadActivePalette(false)
	nf := ansi.UseNerdFonts()

	resolved := hooks.ResolveWorkspace(clean)
	target := envpath.ExpandUser(clean)
	if resolved != "" {
		target = resolved
	}
	sess := envpath.SanitizeSessionFromDir(target)
	if custom := hooks.GetSessionName(target); custom != "" {
		sess = shellutil.SanitizeNameToken(custom)
	}
	meta := fleet.ReadSessionState(sess)
	isLive := zellij.LiveSessionMap()[sess] == "live" || nvimrpc.ListLiveIdePipes()[sess] != ""

	badge := esc["BASE01"] + "(not running)" + esc["RESET"]
	if isLive {
		aiCLI, rawSt := "agy", "IDLE"
		if meta != nil {
			aiCLI = shellutil.FirstNonEmpty(meta.AICLI, aiCLI)
			rawSt = strings.ToUpper(shellutil.FirstNonEmpty(meta.AgentState, rawSt))
		}
		if rawSt == "RUNNING" {
			rawSt = "WORKING"
		}
		if rawSt == "APPROVAL" {
			rawSt = "ATTN"
		}
		curTag := ""
		if currentSess != "" && strings.EqualFold(sess, currentSess) {
			curTag = "current, "
		}
		badge = fmt.Sprintf("%s(%sactive: %s%s%s · %s%s%s)%s",
			esc["BASE01"], curTag, esc["YELLOW"], aiCLI, esc["BASE01"],
			theme.StateColor(rawSt, esc), rawSt, esc["BASE01"], esc["RESET"])
	}
	ico := ""
	if nf {
		ico = "\U000F024B "
	}
	_, _ = fmt.Fprintf(w, " %s%s%s%s  %s\n", esc["BLUE"], ico, sess, esc["RESET"], badge)
	_, _ = fmt.Fprintf(w, " %sPath  :%s %s%s%s\n",
		esc["BASE01"], esc["RESET"], esc["BASE0"], envpath.ShortenHome(clean), esc["RESET"])
	if !strings.EqualFold(strings.TrimRight(clean, `\/`), strings.TrimRight(target, `\/`)) {
		_, _ = fmt.Fprintf(w, " %sTarget:%s %s%s%s\n",
			esc["BASE01"], esc["RESET"], esc["CYAN"], envpath.ShortenHome(target), esc["RESET"])
	}

	if !envpath.IsDir(target) {
		_, _ = fmt.Fprintf(w, " %s(directory not available)%s\n", esc["RED"], esc["RESET"])
		return 0
	}
	git := vcs.Summary(target)
	if git.Branch != "" {
		col := esc["GREEN"]
		if git.Dirty {
			col = esc["YELLOW"]
		}
		_, _ = fmt.Fprintf(w, " %sVCS   :%s %s%s%s\n", esc["BASE01"], esc["RESET"], col, git.Detail, esc["RESET"])
	}
	_, _ = fmt.Fprintf(w, "\n %s── Contents ──%s\n", esc["BASE01"], esc["RESET"])
	des, err := os.ReadDir(target)
	if err != nil || len(des) == 0 {
		_, _ = fmt.Fprintf(w, "   %s(empty directory)%s\n", esc["BASE01"], esc["RESET"])
		return 0
	}
	var dirs, files []string
	for _, de := range des {
		if de.Name() == ".git" {
			continue
		}
		if de.IsDir() {
			dirs = append(dirs, de.Name())
		} else {
			files = append(files, de.Name())
		}
	}
	sort.Strings(dirs)
	sort.Strings(files)
	shown := 0
	for _, d := range dirs {
		if shown >= 240 {
			break
		}
		_, _ = fmt.Fprintf(w, "   %s%s/%s\n", esc["BLUE"], d, esc["RESET"])
		shown++
	}
	for _, f := range files {
		if shown >= 240 {
			break
		}
		_, _ = fmt.Fprintf(w, "   %s%s%s\n", esc["BASE0"], f, esc["RESET"])
		shown++
	}
	if total := len(dirs) + len(files); total > shown {
		_, _ = fmt.Fprintf(w, "   %s… +%d more%s\n", esc["BASE01"], total-shown, esc["RESET"])
	}
	return 0
}

// RunDir executes `ide dir` using fzf with live VCS/directory previews.
func RunDir(opts DirOpts, stdout, stderr io.Writer) int {
	launchDir := func(picked string) int {
		target := hooks.ResolveWorkspace(picked)
		if target == "" {
			target = envpath.ExpandUser(picked)
		}
		_ = os.Setenv("IDE_WORKSPACE_RESOLVED", "1")
		defer func() { _ = os.Unsetenv("IDE_WORKSPACE_RESOLVED") }()
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg: target, Layout: opts.Layout, RequestedBackend: opts.RequestedBackend,
			RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			DryRun: opts.DryRun, RepoRoot: opts.RepoRoot,
			OnSwitchAgent: func(cli, sess string) int {
				return RunAgent(cli, sess, opts.RepoRoot, stdout, stderr)
			},
		}, stdout, stderr)
	}

	if picked := strings.TrimSpace(os.Getenv("WS_IDE_DIR_PICK")); picked != "" {
		return launchDir(picked)
	}
	if !tty.IsStdioTTY() {
		_, _ = fmt.Fprintln(stderr, "Error: 'ide dir' requires an interactive terminal.")
		return 1
	}
	fzfBin := envpath.ResolveFzf()
	if fzfBin == "" {
		_, _ = fmt.Fprintln(stderr,
			"Error: 'fzf' is required for 'ide dir'. Run '.\\setup.ps1' or 'mise install fzf@latest'.")
		return 1
	}

	fromSwitcher := os.Getenv("IDE_FROM_SWITCHER") == "1"
	hexMap, esc, tier := theme.LoadActivePalette(false)
	ptr := "*"
	if ansi.UseNerdFonts() {
		ptr = "▸"
	}
	const us = "\x1f"
	cands := ListLauncherDirs()
	if len(cands) == 0 {
		cands = []string{envpath.UserHomeDir()}
	}
	entries := fleet.ClassifyFleet(false)
	byWd := map[string]fleet.Entry{}
	for _, e := range entries {
		if e.Status == "live" && e.RawWorkdir != "" {
			byWd[strings.ToLower(strings.TrimRight(e.RawWorkdir, `\/`))] = e
		}
	}
	var rows []string
	for _, cand := range cands {
		short := envpath.ShortenHome(cand)
		key := strings.ToLower(strings.TrimRight(cand, `\/`))
		if m, ok := byWd[key]; ok {
			lead := "  "
			if m.IsCurrent {
				lead = esc["CYAN"] + ptr + esc["RESET"] + " "
			}
			badge := fmt.Sprintf("  %s[%s%s%s · %s%s%s]%s",
				esc["BASE01"], esc["CYAN"], m.Session, esc["BASE01"],
				theme.StateColor(m.State, esc), m.State, esc["BASE01"], esc["RESET"])
			rows = append(rows, cand+us+lead+esc["BASE1"]+short+esc["RESET"]+badge)
		} else {
			rows = append(rows, cand+us+"  "+esc["BASE0"]+short+esc["RESET"])
		}
	}

	cols, _ := tty.TerminalSize()
	previewWin := "right:50%:wrap:noinfo"
	if cols < 90 {
		previewWin = "down:45%:wrap:noinfo"
	}
	heightArg := "--height=80%"
	if os.Getenv("ZELLIJ") != "" {
		heightArg = "--height=100%"
	}
	exe, _ := os.Executable()
	curSess := fleet.ResolveTargetSession("")
	previewCmd := fmt.Sprintf(`"%s" _internal dir-preview --session "%s" -- {1}`, exe, curSess)
	fzfArgs := []string{
		"--ansi", "--delimiter=" + us, "--with-nth=2..", "--layout=reverse", heightArg,
		"--info=inline-right", "--prompt=" + keymap.OpenDirPrompt, "--border=rounded",
		"--border-label=" + keymap.FormatDirPickerFooter(cols, fromSwitcher),
		"--border-label-pos=bottom",
		"--preview=" + previewCmd, "--preview-window=" + previewWin,
		"--expect=" + keymap.DirPickerFlipNewKey,
		"--bind=" + keymap.SwitcherAbortKey + ":abort",
		theme.FormatFzfColorFlag(hexMap, tier),
	}
	if opts.QueryArg != "" {
		fzfArgs = append(fzfArgs, "--query="+opts.QueryArg)
	}

	cmd := exec.Command(fzfBin, fzfArgs...)
	cmd.Stdin = strings.NewReader(strings.Join(rows, "\n") + "\n")
	cmd.Stderr = os.Stderr
	var outBuf bytes.Buffer
	cmd.Stdout = &outBuf
	err := cmd.Run()
	if err != nil {
		if fromSwitcher {
			_ = os.Unsetenv("IDE_FROM_SWITCHER")
			return RunSwitcher(SwitchOpts{
				Layout: opts.Layout, RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
				Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
				RequestedBackend: opts.RequestedBackend, RepoRoot: opts.RepoRoot,
			}, stdout, stderr)
		}
		return 0
	}
	lines := strings.Split(strings.TrimRight(outBuf.String(), "\r\n"), "\n")
	if len(lines) == 0 {
		return 0
	}
	if strings.TrimSpace(lines[0]) == keymap.DirPickerFlipNewKey {
		return RunNew(NewCardOpts{
			Layout: opts.Layout, RequestedAI: opts.RequestedAI, AIFromFlag: opts.AIFromFlag,
			Detach: opts.Detach, Desktop: opts.Desktop, NewWindow: opts.NewWindow,
			RequestedBackend: opts.RequestedBackend, DryRun: opts.DryRun, RepoRoot: opts.RepoRoot,
		}, stdout, stderr)
	}
	if len(lines) >= 2 {
		picked := strings.TrimSpace(strings.Split(lines[1], us)[0])
		if picked != "" {
			return launchDir(picked)
		}
	}
	return 0
}
