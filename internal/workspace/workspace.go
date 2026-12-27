//go:build windows

// Package workspace handles supervised pane initialization, role routing,
// Zellij/WT workspace launching, theme refresh, unsaved-buffer-safe quit,
// workspace directory changes, editor opens, and AI prompt dispatch.
package workspace

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/hooks"
	"github.com/lock14/windows-settings/internal/keys"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/zellij"
)

// LaunchConfig configures a workspace launch or attach operation.
type LaunchConfig struct {
	TargetDirArg     string
	Layout           string
	RequestedBackend string
	RequestedAI      string
	AIFromFlag       bool
	Detach           bool
	Desktop          bool
	NewWindow        bool
	DryRun           bool
	RepoRoot         string
	OnSwitchAgent    func(cli, sess string) int
}

// InitialEditorFile returns README.md (or fallback README*) inside dir, or "".
func InitialEditorFile(dir string) string {
	if !envpath.IsDir(dir) {
		return ""
	}
	for _, name := range []string{"README.md", "README.markdown", "README.rst", "README.txt", "README"} {
		cand := filepath.Join(dir, name)
		if envpath.IsFile(cand) {
			if abs, err := filepath.Abs(cand); err == nil {
				return abs
			}
			return cand
		}
	}
	return ""
}

// ToggleMainPane toggles focus between AI and Editor panes.
func ToggleMainPane(sessArg string) int {
	if os.Getenv("ZELLIJ") == "" && sessArg == "" {
		return 0
	}
	sess := fleet.ResolveTargetSession(sessArg)
	if envpath.WasmBarDeployed() && zellij.Pipe(sess, "ws-ide-role", "focus:ai", 1500*time.Millisecond) {
		return 0
	}
	curID := zellij.NormalizePaneID(os.Getenv("ZELLIJ_PANE_ID"))
	aiID := zellij.GetRolePaneID(sess, "ai")
	if curID != "" && aiID != "" && curID == aiID {
		zellij.SelectRolePane(sess, "editor", true)
	} else {
		zellij.SelectRolePane(sess, "ai", false)
	}
	return 0
}

// FocusRole focuses the specified IDE role pane (ai, editor, or term).
func FocusRole(role, sessArg string) int {
	if os.Getenv("ZELLIJ") == "" && sessArg == "" {
		return 0
	}
	zellij.SelectRolePane(fleet.ResolveTargetSession(sessArg), role, false)
	return 0
}

// ToggleRole parks or restores the specified IDE role pane via ws-ide-role pipe.
func ToggleRole(role, sessArg string) int {
	if envpath.ResolveZellij() == "" {
		return 0
	}
	spec := constants.CanonicalRole(role)
	zellij.Pipe(fleet.ResolveTargetSession(sessArg), "ws-ide-role", "toggle:"+spec.Pipe, 1500*time.Millisecond)
	return 0
}

// SwapPane moves the active Zellij pane in direction (left, down, up, right).
func SwapPane(direction, sessArg string, stderr io.Writer) int {
	dir := strings.ToLower(strings.TrimSpace(direction))
	switch dir {
	case "left", "down", "up", "right":
	default:
		_, _ = fmt.Fprintf(stderr,
			"Error: Invalid swap direction '%s'. Expected: left, down, up, or right.\n", direction)
		return 1
	}
	_, _ = zellij.SessionAction(fleet.ResolveTargetSession(sessArg), 1500*time.Millisecond, "move-pane", dir)
	return 0
}

func startSupervisedProcess(exePath string, args []string, workDir string) (*exec.Cmd, error) {
	ext := strings.ToLower(filepath.Ext(exePath))
	launchExe := exePath
	var launchArgs []string
	switch ext {
	case ".ps1":
		launchExe = envpath.ResolvePwsh()
		launchArgs = append(launchArgs, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", exePath)
	case ".cmd", ".bat":
		launchExe = "cmd.exe"
		launchArgs = append(launchArgs, "/d", "/c", exePath)
	}
	launchArgs = append(launchArgs, args...)

	cmd := exec.Command(launchExe, launchArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if envpath.IsDir(workDir) {
		cmd.Dir = workDir
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// RunPaneInit executes the supervised pane entrypoint for ai, editor, or term panes.
func RunPaneInit(role string) int {
	spec := constants.CanonicalRole(role)
	sess := fleet.ResolveTargetSession("")
	meta := fleet.ReadSessionState(sess)
	cwdNow := envpath.SafeGetwd()
	initRoot := cwdNow
	workDir := cwdNow
	pipePath := envpath.SessionPipePath(sess)
	aiName := shellutil.FirstNonEmpty(strings.TrimSpace(os.Getenv("IDE_AI_CLI")), "agy")
	if meta != nil {
		initRoot = shellutil.FirstNonEmpty(meta.Root, initRoot)
		workDir = shellutil.FirstNonEmpty(meta.Workdir, initRoot)
		pipePath = shellutil.FirstNonEmpty(meta.Pipe, pipePath)
		aiName = shellutil.FirstNonEmpty(meta.AICLI, aiName)
	} else {
		initRoot = shellutil.FirstNonEmpty(strings.TrimSpace(os.Getenv("IDE_INITIAL_ROOT")), cwdNow)
		workDir = shellutil.FirstNonEmpty(strings.TrimSpace(os.Getenv("IDE_WORKDIR")), initRoot)
	}

	paneID := zellij.NormalizePaneID(os.Getenv("ZELLIJ_PANE_ID"))
	if paneID != "" {
		zellij.SaveRolePaneID(sess, spec.Internal, paneID)
	}
	_ = os.Setenv("IDE_SESSION", sess)
	_ = os.Setenv("IDE_ROLE", spec.Internal)
	_ = os.Setenv("IDE_INITIAL_ROOT", initRoot)
	_ = os.Setenv("IDE_WORKDIR", workDir)
	_ = os.Setenv("NVIM_IDE_SOCKET", pipePath)
	_ = os.Setenv("IDE_AI_CLI", aiName)
	if envpath.IsDir(workDir) {
		_ = os.Chdir(workDir)
	}

	pwshBin := envpath.ResolvePwsh()
	switch spec.Internal {
	case "editor":
		tty.SetConsoleTitle(sess + " [Editor]")
		if os.Getenv("ZELLIJ") != "" && paneID != "" {
			if rawID, err := strconv.Atoi(strings.TrimPrefix(paneID, "terminal_")); err == nil {
				for _, p := range zellij.ListPanes("", 1200*time.Millisecond) {
					if !p.IsPlugin && p.ID == rawID && p.Attention.Muted == nil {
						_, _ = zellij.SessionAction("", 1000*time.Millisecond, "mute-pane", "--pane-id", paneID)
						break
					}
				}
			}
		}
		if nvimBin := envpath.ResolveNvim(); nvimBin != "" {
			args := []string{"--listen", pipePath}
			if doc := InitialEditorFile(workDir); doc != "" {
				args = append(args, doc)
			}
			cmd := exec.Command(nvimBin, args...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			_ = cmd.Run()
		} else {
			fmt.Println("Neovim (nvim) not found on PATH; dropping to interactive shell.")
		}
		sh := exec.Command(pwshBin, "-NoLogo")
		sh.Stdin, sh.Stdout, sh.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := sh.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			return 1
		}
		return 0

	case "ai":
		stateDir := envpath.StateDir()
		supPath := filepath.Join(stateDir, sess+".ai-supervisor")
		actPath := filepath.Join(stateDir, sess+".ai-active")
		shPath := filepath.Join(stateDir, sess+".ai-shell")
		swPath := filepath.Join(stateDir, sess+".ai-switch")
		_ = envpath.WriteFileAtomic(supPath, []byte(strconv.Itoa(os.Getpid())+"\n"))
		defer func() {
			_ = os.Remove(supPath)
			_ = os.Remove(actPath)
			_ = os.Remove(shPath)
		}()

		finalRC := 0
		for {
			fresh := fleet.ReadSessionState(sess)
			wd := workDir
			if fresh != nil {
				if envpath.IsDir(fresh.Workdir) {
					wd = fresh.Workdir
				} else if envpath.IsDir(fresh.Root) {
					wd = fresh.Root
				}
				if fresh.AICLI != "" {
					aiName = fresh.AICLI
				}
			}
			_ = os.Remove(swPath)
			_ = os.Remove(shPath)

			info := envpath.ResolveAIExecutable(aiName, fresh == nil)
			_ = os.Setenv("IDE_AI_CLI", info.Name)
			_ = os.Setenv("IDE_WORKDIR", wd)
			if envpath.IsDir(wd) {
				_ = os.Chdir(wd)
			}

			if info.Path != "" {
				tty.SetConsoleTitle(fmt.Sprintf("%s [AI: %s]", sess, info.Name))
				if paneID != "" {
					_, _ = zellij.SessionAction("", 1000*time.Millisecond,
						"rename-pane", "--pane-id", paneID, "AI ("+info.Name+")")
				}
				if proc, err := startSupervisedProcess(info.Path, nil, wd); err == nil {
					_ = envpath.WriteFileAtomic(actPath, []byte(strconv.Itoa(proc.Process.Pid)+"\n"))
					_ = proc.Wait()
					_ = os.Remove(actPath)
				} else {
					fmt.Fprintf(os.Stderr, "Failed to launch '%s': %v\n", info.Name, err)
				}
			} else if info.Name != "shell" {
				fmt.Printf("IDE session '%s' ready (install '%s' or run 'ide agent <cli>').\n", sess, info.Name)
			}

			if rawSw, err := os.ReadFile(swPath); err == nil {
				_ = os.Remove(swPath)
				if next := strings.TrimSpace(string(rawSw)); next != "" {
					aiName = next
				}
				continue
			}

			tty.SetConsoleTitle(sess + " [AI: shell]")
			if paneID != "" {
				_, _ = zellij.SessionAction("", 1000*time.Millisecond, "rename-pane", "--pane-id", paneID, "AI (shell)")
			}
			if shProc, err := startSupervisedProcess(pwshBin, []string{"-NoLogo"}, wd); err == nil {
				_ = envpath.WriteFileAtomic(shPath, []byte(strconv.Itoa(shProc.Process.Pid)+"\n"))
				if werr := shProc.Wait(); werr != nil {
					if ee, ok := werr.(*exec.ExitError); ok {
						finalRC = ee.ExitCode()
					}
				}
				_ = os.Remove(shPath)
			}
			if rawSw, err := os.ReadFile(swPath); err == nil {
				_ = os.Remove(swPath)
				if next := strings.TrimSpace(string(rawSw)); next != "" {
					aiName = next
				}
				continue
			}
			break
		}
		return finalRC

	default:
		tty.SetConsoleTitle(sess + " [Shell]")
		sh := exec.Command(pwshBin, "-NoLogo")
		sh.Stdin, sh.Stdout, sh.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := sh.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			return 1
		}
		return 0
	}
}

func writeWtPaneScripts(
	sess, root, workDir, pipePath string, aiInfo envpath.AIExecInfo, nvimBin string,
) (aiS, edS, tmS string) {
	stateDir := envpath.StateDir()
	_ = os.MkdirAll(stateDir, 0o755)
	hdr := strings.Join([]string{
		"$env:IDE_SESSION = " + shellutil.QuotePwshSingle(sess),
		"$env:IDE_INITIAL_ROOT = " + shellutil.QuotePwshSingle(root),
		"$env:IDE_WORKDIR = " + shellutil.QuotePwshSingle(workDir),
		"$env:NVIM_IDE_SOCKET = " + shellutil.QuotePwshSingle(pipePath),
		"$env:IDE_AI_CLI = " + shellutil.QuotePwshSingle(aiInfo.Name),
		"if (Test-Path -LiteralPath $env:IDE_WORKDIR) { Set-Location -LiteralPath $env:IDE_WORKDIR }",
	}, "\n")

	aiBody := "$env:IDE_ROLE = 'ai'\n" + hdr + "\n"
	if aiInfo.Path != "" {
		aiBody += fmt.Sprintf("$Host.UI.RawUI.WindowTitle = %s\n& %s\n",
			shellutil.QuotePwshSingle(fmt.Sprintf("%s [AI: %s]", sess, aiInfo.Name)),
			shellutil.QuotePwshSingle(aiInfo.Path))
	} else {
		readyMsg := fmt.Sprintf("IDE session '%s' ready (install '%s' or set $env:IDE_AI_CLI).", sess, aiInfo.Name)
		aiBody += fmt.Sprintf("$Host.UI.RawUI.WindowTitle = %s\nWrite-Host %s -ForegroundColor Cyan\n",
			shellutil.QuotePwshSingle(sess+" [AI]"), shellutil.QuotePwshSingle(readyMsg))
	}
	edLine := "& " + shellutil.QuotePwshSingle(nvimBin) + " --listen $env:NVIM_IDE_SOCKET"
	if doc := InitialEditorFile(workDir); doc != "" {
		edLine += " " + shellutil.QuotePwshSingle(doc)
	}
	edBody := "$env:IDE_ROLE = 'editor'\n" + hdr + "\n$Host.UI.RawUI.WindowTitle = " +
		shellutil.QuotePwshSingle(sess+" [Editor]") + "\n" + edLine + "\n"
	tmBody := "$env:IDE_ROLE = 'term'\n" + hdr + "\n$Host.UI.RawUI.WindowTitle = " +
		shellutil.QuotePwshSingle(sess+" [Shell]") + "\n"

	aiS = filepath.Join(stateDir, "launch-"+sess+"-ai.ps1")
	edS = filepath.Join(stateDir, "launch-"+sess+"-editor.ps1")
	tmS = filepath.Join(stateDir, "launch-"+sess+"-term.ps1")
	_ = envpath.WriteFileAtomic(aiS, []byte(aiBody))
	_ = envpath.WriteFileAtomic(edS, []byte(edBody))
	_ = envpath.WriteFileAtomic(tmS, []byte(tmBody))
	return aiS, edS, tmS
}

// LaunchWorkspace resolves target directory/session and launches via Zellij or Windows Terminal.
func LaunchWorkspace(cfg LaunchConfig, stdout, stderr io.Writer) int {
	if cfg.Layout == "" {
		cfg.Layout = "3pane"
	}
	if cfg.RequestedAI == "" {
		cfg.RequestedAI = "agy"
	}
	if cfg.AIFromFlag {
		checked := envpath.ValidateAICLIName(cfg.RequestedAI, true)
		if checked == "" {
			_, _ = fmt.Fprintf(stderr, "Error: Unknown or unavailable AI CLI '%s'.\n", cfg.RequestedAI)
			return 1
		}
		cfg.RequestedAI = checked
	}

	explicitSess := ""
	resolvedRoot := ""
	if cfg.TargetDirArg == "" {
		resolvedRoot = envpath.SafeGetwd()
	} else {
		trimmed := strings.TrimSpace(cfg.TargetDirArg)
		isRel := trimmed == "." || trimmed == ".." ||
			strings.HasPrefix(trimmed, `.\`) || strings.HasPrefix(trimmed, "./") ||
			strings.HasPrefix(trimmed, `..\`) || strings.HasPrefix(trimmed, "../") ||
			strings.HasPrefix(trimmed, "~")
		if os.Getenv("IDE_WORKSPACE_RESOLVED") != "1" && !isRel && !strings.ContainsAny(trimmed, `\/`) {
			localCand := filepath.Join(envpath.SafeGetwd(), trimmed)
			if !envpath.IsDir(localCand) {
				liveZ := zellij.LiveSessionMap()
				liveP := nvimrpc.ListLiveIdePipes()
				meta := fleet.ReadSessionState(trimmed)
				if liveZ[trimmed] == "live" || liveP[trimmed] != "" || meta != nil {
					explicitSess = trimmed
					if meta != nil && envpath.IsDir(meta.Workdir) {
						resolvedRoot = meta.Workdir
					} else if meta != nil && envpath.IsDir(meta.Root) {
						resolvedRoot = meta.Root
					} else {
						resolvedRoot = envpath.SafeGetwd()
					}
				}
			}
		}
		if resolvedRoot == "" {
			fsCand := envpath.ExpandUser(trimmed)
			if envpath.IsDir(fsCand) {
				resolvedRoot = fsCand
			} else if cfg.DryRun && os.Getenv("IDE_WORKSPACE_RESOLVED") == "1" {
				resolvedRoot = fsCand
			} else if ws := hooks.ResolveWorkspace(trimmed); envpath.IsDir(ws) {
				resolvedRoot = ws
			} else {
				_, _ = fmt.Fprintf(stderr,
					"Error: Target directory or active session does not exist: %s\n", cfg.TargetDirArg)
				return 1
			}
		}
	}

	sessName := explicitSess
	if sessName == "" {
		if custom := hooks.GetSessionName(resolvedRoot); custom != "" {
			sessName = shellutil.SanitizeNameToken(custom)
		} else {
			sessName = envpath.SanitizeSessionFromDir(resolvedRoot)
		}
	}
	pipePath := envpath.SessionPipePath(sessName)
	aiInfo := envpath.ResolveAIExecutable(cfg.RequestedAI, !cfg.AIFromFlag)
	nvimBin := shellutil.FirstNonEmpty(envpath.ResolveNvim(), "nvim")
	zellijBin := envpath.ResolveZellij()

	backend := cfg.RequestedBackend
	if backend != "zellij" && backend != "wt" {
		if zellijBin != "" {
			backend = "zellij"
		} else {
			backend = "wt"
		}
	}

	if backend == "zellij" {
		return launchZellij(cfg, sessName, resolvedRoot, pipePath, aiInfo, nvimBin, zellijBin, stdout, stderr)
	}
	return launchWT(cfg, sessName, resolvedRoot, pipePath, aiInfo, nvimBin, stdout, stderr)
}

func launchZellij(cfg LaunchConfig, sess, root, pipe string, aiInfo envpath.AIExecInfo,
	nvimBin, zellijBin string, stdout, stderr io.Writer) int {
	zCfg := envpath.ZellijConfigDir(cfg.RepoRoot)
	zLayout := "ide-3pane"
	if cfg.Layout == "2pane" {
		zLayout = "ide-2pane"
	}
	previewCmd := fmt.Sprintf(
		"zellij attach --create %s options --default-layout %s --default-cwd %q", sess, zLayout, root)
	switch {
	case cfg.Detach:
		previewCmd = fmt.Sprintf("zellij attach --create-background %s options --default-layout %s --default-cwd %q",
			sess, zLayout, root)
	case cfg.Desktop:
		previewCmd = fmt.Sprintf(
			"zellij terminal --standalone --create --working-directory %q %s options --default-layout %s",
			root, sess, zLayout)
	case os.Getenv("ZELLIJ") != "" && !cfg.NewWindow:
		previewCmd = fmt.Sprintf("zellij action switch-session --layout %s --cwd %q %s", zLayout, root, sess)
	}

	if cfg.DryRun {
		_, _ = fmt.Fprintf(stdout, "IDE Session : %s\n", sess)
		_, _ = fmt.Fprintln(stdout, "Backend     : zellij")
		_, _ = fmt.Fprintf(stdout, "Layout      : %s (%s)\n", cfg.Layout, zLayout)
		_, _ = fmt.Fprintf(stdout, "Workdir     : %s\n", root)
		_, _ = fmt.Fprintf(stdout, "Named Pipe  : %s\n", pipe)
		_, _ = fmt.Fprintf(stdout, "AI Agent    : %s\n", aiInfo.Name)
		_, _ = fmt.Fprintf(stdout, "Editor      : %s\n", nvimBin)
		if doc := InitialEditorFile(root); doc != "" {
			_, _ = fmt.Fprintf(stdout, "Initial Doc : %s\n", doc)
		}
		_, _ = fmt.Fprintf(stdout, "Config Dir  : %s\n", zCfg)
		_, _ = fmt.Fprintf(stdout, "Command     : %s\n", previewCmd)
		return 0
	}

	if zellijBin == "" {
		_, _ = fmt.Fprintln(stderr,
			"Error: Zellij ('zellij') was not found on PATH. Run '.\\setup.ps1' or 'mise install zellij@latest'.")
		return 1
	}
	_ = os.Setenv("ZELLIJ_CONFIG_DIR", zCfg)
	_ = os.Setenv("WINDOWS_SETTINGS_THEME", theme.ActiveThemeSlug())

	liveZ := zellij.LiveSessionMap()
	existing := fleet.ReadSessionState(sess)
	effAI := aiInfo.Name
	if !cfg.AIFromFlag && existing != nil && existing.AICLI != "" {
		effAI = existing.AICLI
	}
	_ = os.Setenv("IDE_SESSION", sess)
	_ = os.Setenv("IDE_INITIAL_ROOT", root)
	_ = os.Setenv("IDE_WORKDIR", root)
	_ = os.Setenv("NVIM_IDE_SOCKET", pipe)
	_ = os.Setenv("IDE_AI_CLI", effAI)

	if cfg.AIFromFlag && liveZ[sess] == "live" && existing != nil &&
		existing.AICLI != aiInfo.Name && cfg.OnSwitchAgent != nil {
		cfg.OnSwitchAgent(aiInfo.Name, sess)
		existing = fleet.ReadSessionState(sess)
	}

	rec := fleet.NewSessionRecord(sess)
	rec.Root = root
	rec.Workdir = root
	rec.Pipe = pipe
	rec.Layout = cfg.Layout
	rec.Backend = "zellij"
	rec.AICLI = effAI
	rec.StateTS = time.Now().UTC().Unix()
	if existing != nil {
		rec.Root = shellutil.FirstNonEmpty(existing.Root, root)
		if liveZ[sess] == "live" && existing.Workdir != "" {
			rec.Workdir = existing.Workdir
		}
		rec.PrevWorkdir = existing.PrevWorkdir
		rec.AgentState = shellutil.FirstNonEmpty(existing.AgentState, "idle")
		rec.AgentMessage = existing.AgentMessage
		if existing.StateTS > 0 {
			rec.StateTS = existing.StateTS
		}
		rec.AttnTS = existing.AttnTS
		rec.CreatedAt = existing.CreatedAt
	}
	_ = fleet.SaveSessionState(rec)

	if liveZ[sess] == "exited" {
		_ = exec.Command(zellijBin, "delete-session", sess).Run()
	}
	if cfg.Detach {
		if liveZ[sess] == "live" {
			_, _ = fmt.Fprintf(stdout, "IDE session '%s' is already running in background.\n", sess)
			return 0
		}
		cmd := exec.Command(zellijBin, "attach", "--create-background", sess,
			"options", "--default-layout", zLayout, "--default-cwd", root)
		cmd.Dir = root
		_ = cmd.Run()
		_, _ = fmt.Fprintf(stdout, "Started detached IDE session '%s' (%s) in %s\n", sess, cfg.Layout, root)
		return 0
	}
	if cfg.Desktop {
		cmd := exec.Command(zellijBin, "terminal", "--standalone", "--create",
			"--working-directory", root, sess, "options", "--default-layout", zLayout)
		cmd.Dir = root
		_ = cmd.Start()
		_, _ = fmt.Fprintf(stdout, "Opened standalone Zellij desktop IDE window for '%s' (%s)\n", sess, cfg.Layout)
		return 0
	}
	if zellij.IsCurrentSession(sess) {
		return 0
	}
	if os.Getenv("ZELLIJ") != "" && !cfg.NewWindow {
		cmd := exec.Command(zellijBin, "action", "switch-session", "--layout", zLayout, "--cwd", root, sess)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			return 1
		}
		return 0
	}
	if cfg.NewWindow {
		if wtBin, err := exec.LookPath("wt.exe"); err == nil {
			cmd := exec.Command(wtBin, "-w", "new", "new-tab", "--title", sess, "-d", root,
				zellijBin, "attach", "--create", sess, "options", "--default-layout", zLayout, "--default-cwd", root)
			_ = cmd.Start()
			_, _ = fmt.Fprintf(stdout, "Launched IDE session '%s' in new Windows Terminal window\n", sess)
			return 0
		}
	}
	cmd := exec.Command(zellijBin, "attach", "--create", sess,
		"options", "--default-layout", zLayout, "--default-cwd", root)
	cmd.Dir = root
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 1
	}
	return 0
}

func launchWT(cfg LaunchConfig, sess, root, pipe string, aiInfo envpath.AIExecInfo,
	nvimBin string, stdout, stderr io.Writer) int {
	pwshBin := envpath.ResolvePwsh()
	stateDir := envpath.StateDir()
	aiS := filepath.Join(stateDir, "launch-"+sess+"-ai.ps1")
	edS := filepath.Join(stateDir, "launch-"+sess+"-editor.ps1")
	tmS := filepath.Join(stateDir, "launch-"+sess+"-term.ps1")

	var args []string
	if cfg.NewWindow {
		args = append(args, "-w", "new")
	} else if os.Getenv("WT_SESSION") != "" {
		args = append(args, "-w", "0")
	}
	args = append(args, "new-tab", "--title", sess, "-d", root, pwshBin, "-NoLogo", "-NoExit", "-File", aiS)
	if cfg.Layout == "3pane" {
		args = append(args, ";", "split-pane", "-H", "-s", "0.25", "-d", root,
			pwshBin, "-NoLogo", "-NoExit", "-File", tmS)
		args = append(args, ";", "move-focus", "up")
	}
	args = append(args, ";", "split-pane", "-V", "-s", "0.50", "-d", root, pwshBin, "-NoLogo", "-File", edS)
	args = append(args, ";", "move-focus", "left")

	var formatted []string
	for _, a := range args {
		if a != ";" && strings.ContainsAny(a, " \t") {
			formatted = append(formatted, `"`+strings.ReplaceAll(a, `"`, `\"`)+`"`)
		} else {
			formatted = append(formatted, a)
		}
	}

	if cfg.DryRun {
		_, _ = fmt.Fprintf(stdout, "IDE Session : %s\n", sess)
		_, _ = fmt.Fprintln(stdout, "Backend     : wt")
		_, _ = fmt.Fprintf(stdout, "Layout      : %s\n", cfg.Layout)
		_, _ = fmt.Fprintf(stdout, "Workdir     : %s\n", root)
		_, _ = fmt.Fprintf(stdout, "Named Pipe  : %s\n", pipe)
		_, _ = fmt.Fprintf(stdout, "AI Agent    : %s\n", aiInfo.Name)
		_, _ = fmt.Fprintf(stdout, "Editor      : %s\n", nvimBin)
		if doc := InitialEditorFile(root); doc != "" {
			_, _ = fmt.Fprintf(stdout, "Initial Doc : %s\n", doc)
		}
		_, _ = fmt.Fprintf(stdout, "WT Command  : wt.exe %s\n", strings.Join(formatted, " "))
		return 0
	}

	wtBin, err := exec.LookPath("wt.exe")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Error: Neither Zellij (zellij) nor Windows Terminal (wt.exe) was found in PATH.")
		return 1
	}
	aiS, edS, tmS = writeWtPaneScripts(sess, root, root, pipe, aiInfo, nvimBin)
	_ = tmS
	rec := fleet.NewSessionRecord(sess)
	rec.Root = root
	rec.Workdir = root
	rec.Pipe = pipe
	rec.Layout = cfg.Layout
	rec.Backend = "wt"
	rec.AICLI = aiInfo.Name
	rec.StateTS = time.Now().UTC().Unix()
	_ = fleet.SaveSessionState(rec)

	cmd := exec.Command(wtBin)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: "wt.exe " + strings.Join(formatted, " ")}
	_ = cmd.Start()
	_, _ = fmt.Fprintf(stdout, "Launched IDE session '%s' (%s) in %s\n", sess, cfg.Layout, root)
	return 0
}

// RefreshSessions re-applies theme, keys cache, top-bar plugin, and heals Neovim CWDs.
func RefreshSessions(targetArg, repoRoot string, dryRun bool, stdout io.Writer) int {
	slug := theme.ActiveThemeSlug()
	if dryRun {
		scope := "all live IDE sessions"
		if targetArg != "" {
			scope = fmt.Sprintf("session '%s'", fleet.ResolveTargetSession(targetArg))
		}
		_, _ = fmt.Fprintf(stdout, "[DRY-RUN] Would re-apply active theme '%s', rebuild keys-cheatsheet.ans, "+
			"reload windows-settings-bar, and heal Editor CWDs across %s.\n", slug, scope)
		return 0
	}
	themePs1 := filepath.Join(repoRoot, "bin", "theme.ps1")
	if envpath.IsFile(themePs1) {
		_ = exec.Command(envpath.ResolvePwsh(), "-NoProfile", "-ExecutionPolicy", "Bypass",
			"-File", themePs1, "--set", slug, "--no-live").Run()
	}
	_, _, _ = theme.LoadActivePalette(true)
	_ = keys.WriteKeysCache(envpath.StateDir())

	holidayIcon := os.Getenv("_HS_PROMPT_OS_ICON")
	liveZ := zellij.LiveSessionMap()
	targetSess := ""
	if targetArg != "" {
		targetSess = fleet.ResolveTargetSession(targetArg)
	}
	wasm := envpath.WasmBarDeployed()
	for zSess, st := range liveZ {
		if st != "live" || (targetSess != "" && !strings.EqualFold(zSess, targetSess)) {
			continue
		}
		if wasm {
			_, _ = zellij.SessionAction(zSess, 1500*time.Millisecond, "start-or-reload-plugin", "compact-bar")
		}
		parts := []string{"theme=" + slug}
		if meta := fleet.ReadSessionState(zSess); meta != nil {
			if meta.Root != "" {
				parts = append(parts, "root="+meta.Root)
			}
			if meta.Workdir != "" {
				parts = append(parts, "workdir="+meta.Workdir)
			}
		}
		parts = append(parts, "holiday_icon="+holidayIcon)
		zellij.Pipe(zSess, "ws-ide-state", strings.Join(parts, ";"), 1500*time.Millisecond)
	}

	const refreshLua = `
local d = ...
vim.schedule(function()
    local uv = vim.uv or vim.loop
    if type(d) == "string" and d ~= "" and uv.fs_stat(d) then
        local no_cwd = (uv.fs_stat(vim.fn.getcwd()) == nil)
        if no_cwd or (vim.fn.haslocaldir() == 0 and vim.fn.haslocaldir(-1, 0) == 0 and vim.fn.getcwd() ~= d) then
            pcall(vim.fn.chdir, d)
        end
    end
    pcall(vim.cmd, "silent! checktime")
    if _G.apply_home_settings_theme then pcall(_G.apply_home_settings_theme) end
    pcall(function() require("solarized.images").refresh() end)
end)
return "OK"
`
	pipes := nvimrpc.ListLiveIdePipes()
	if targetSess != "" {
		p := envpath.SessionPipePath(targetSess)
		pipes = map[string]string{}
		if nvimrpc.IsPipeLive(p) {
			pipes[targetSess] = p
		}
	}
	for sKey, pipe := range pipes {
		healDir := ""
		if meta := fleet.ReadSessionState(sKey); meta != nil {
			if envpath.IsDir(meta.Workdir) {
				healDir = meta.Workdir
			} else if envpath.IsDir(meta.Root) {
				healDir = meta.Root
			}
		}
		_, _ = nvimrpc.CallLua(pipe, refreshLua, []any{healDir}, 1500*time.Millisecond)
	}
	return 0
}

// QuitSessions safely closes one or more IDE sessions after checking unsaved Neovim buffers.
func QuitSessions(targetArgs []string, force bool, stdout, stderr io.Writer) int {
	var targets []string
	seen := map[string]bool{}
	addTarget := func(raw string) {
		r := fleet.ResolveTargetSession(raw)
		key := strings.ToLower(r)
		if !seen[key] {
			seen[key] = true
			targets = append(targets, r)
		}
	}
	if len(targetArgs) > 0 {
		for _, t := range targetArgs {
			if t != "" {
				addTarget(t)
			}
		}
	} else {
		addTarget("")
	}

	zBin := envpath.ResolveZellij()
	liveZ := zellij.LiveSessionMap()
	if cur := zellij.CurrentSessionToken(); cur != "" {
		liveZ[cur] = "live"
	}

	const quitCheckLua = `if _G.try_ide_quit then return _G.try_ide_quit(false) end; ` +
		`if _G.count_ide_modified_buffers then return _G.count_ide_modified_buffers() end; return 0`
	alreadyQuit := map[string]bool{}

	for _, sess := range targets {
		meta := fleet.ReadSessionState(sess)
		pipe := envpath.SessionPipePath(sess)
		if meta != nil && meta.Pipe != "" {
			pipe = meta.Pipe
		}
		pipeLive := nvimrpc.IsPipeLive(pipe)
		_, zKnown := liveZ[sess]
		if meta == nil && !pipeLive && !zKnown {
			_, _ = fmt.Fprintf(stderr, "No active IDE session named '%s'.\n", sess)
			return 1
		}
		if pipeLive && !force {
			out, st := nvimrpc.CallLua(pipe, quitCheckLua, nil, 1500*time.Millisecond)
			if st == nvimrpc.StatusOK {
				if modCnt, err := strconv.Atoi(strings.TrimSpace(out)); err == nil && modCnt > 0 {
					if meta != nil {
						meta.QuitError = fmt.Sprintf("Unsaved changes in %d buffer(s)", modCnt)
						_ = fleet.SaveSessionState(meta)
					}
					if zellij.IsCurrentSession(sess) {
						zellij.SelectRolePane(sess, "editor", true)
					}
					_, _ = fmt.Fprintf(stderr, "E37: No write since last change in %d buffer(s) in session '%s' "+
						"(save in Neovim or use 'ide quit --force' / idek).\n", modCnt, sess)
					return 1
				}
				if meta != nil && meta.QuitError != "" {
					meta.QuitError = ""
					_ = fleet.SaveSessionState(meta)
				}
				if len(targets) == 1 {
					alreadyQuit[sess] = true
				}
			}
		}
	}

	const forceQuitLua = `vim.schedule(function() vim.cmd("qa!") end); return "OK"`
	for _, sess := range targets {
		meta := fleet.ReadSessionState(sess)
		pipe := envpath.SessionPipePath(sess)
		if meta != nil && meta.Pipe != "" {
			pipe = meta.Pipe
		}
		if !alreadyQuit[sess] && nvimrpc.IsPipeLive(pipe) {
			_, _ = nvimrpc.CallLua(pipe, forceQuitLua, nil, 1500*time.Millisecond)
		}
		if zBin != "" {
			if _, ok := liveZ[sess]; ok {
				_ = exec.Command(zBin, "delete-session", "--force", sess).Run()
			}
		}
		fleet.ClearSessionArtifacts(sess)
		_, _ = fmt.Fprintf(stdout, "Closed IDE session '%s'.\n", sess)
	}
	return 0
}

// LaunchEditorInIdlePane starts nvim --listen in an idle Zellij Editor pane.
func LaunchEditorInIdlePane(sess, pipePath, targetPath string, lineNum int, focusEditor bool) bool {
	if envpath.ResolveZellij() == "" || envpath.ResolveNvim() == "" {
		return false
	}
	if zellij.LiveSessionMap()[sess] != "live" {
		return false
	}
	edPaneID := zellij.GetRolePaneID(sess, "editor")
	panes := zellij.ListPanes(sess, 1500*time.Millisecond)
	var edEntry *zellij.PaneInfo
	for i := range panes {
		p := &panes[i]
		if p.IsPlugin {
			continue
		}
		if edPaneID != "" && edPaneID == "terminal_"+strconv.Itoa(p.ID) {
			edEntry = p
			break
		}
	}
	if edEntry == nil {
		for i := range panes {
			p := &panes[i]
			low := strings.ToLower(p.Title)
			if !p.IsPlugin && (strings.Contains(low, "[editor]") || low == "editor" || strings.Contains(low, "nvim")) {
				edEntry = p
				edPaneID = "terminal_" + strconv.Itoa(p.ID)
				break
			}
		}
	}
	if edPaneID == "" ||
		(edEntry != nil && (edEntry.Exited || strings.Contains(strings.ToLower(edEntry.Title), "nvim"))) {
		return false
	}
	if edEntry != nil && edEntry.IsSuppressed {
		zellij.Pipe(sess, "ws-ide-role", "toggle:editor", 1200*time.Millisecond)
	}
	nvimBin := envpath.ResolveNvim()
	launchCmd := fmt.Sprintf(" & %s --listen %s %s",
		shellutil.QuotePwshSingle(nvimBin),
		shellutil.QuotePwshSingle(pipePath),
		shellutil.QuotePwshSingle(targetPath))
	if lineNum > 0 {
		launchCmd = fmt.Sprintf(" & %s --listen %s '+%d' %s",
			shellutil.QuotePwshSingle(nvimBin),
			shellutil.QuotePwshSingle(pipePath),
			lineNum,
			shellutil.QuotePwshSingle(targetPath))
	}
	_, _ = zellij.SessionAction(sess, 1500*time.Millisecond, "paste", "--pane-id", edPaneID, "--", launchCmd)
	_, _ = zellij.SessionAction(sess, 1000*time.Millisecond, "write", "--pane-id", edPaneID, "13")
	for i := 0; i < 40; i++ {
		if nvimrpc.IsPipeLive(pipePath) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if focusEditor {
		zellij.SelectRolePane(sess, "editor", true)
	}
	return true
}

// CdWorkspace updates session state, Neovim cwd, top bar, and an idle Shell pane.
func CdWorkspace(targetArg, sessArg string, stdout, stderr io.Writer) int {
	sess := fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	initRoot := envpath.SafeGetwd()
	curWd := initRoot
	if meta != nil {
		initRoot = shellutil.FirstNonEmpty(meta.Root, initRoot)
		curWd = shellutil.FirstNonEmpty(meta.Workdir, initRoot)
	} else {
		initRoot = shellutil.FirstNonEmpty(strings.TrimSpace(os.Getenv("IDE_INITIAL_ROOT")), initRoot)
		if sessArg == "" {
			curWd = shellutil.FirstNonEmpty(strings.TrimSpace(os.Getenv("IDE_WORKDIR")), initRoot)
		}
	}

	resolved := ""
	switch {
	case targetArg == "" || targetArg == "--reset" || targetArg == "~":
		resolved = initRoot
	case targetArg == "-":
		if meta != nil && meta.PrevWorkdir != "" {
			resolved = meta.PrevWorkdir
		} else {
			resolved = initRoot
		}
	case filepath.IsAbs(targetArg):
		resolved = filepath.Clean(targetArg)
	default:
		candWork := filepath.Join(curWd, targetArg)
		candRoot := filepath.Join(initRoot, targetArg)
		if envpath.IsDir(candWork) {
			resolved = candWork
		} else if initRoot != "" && envpath.IsDir(candRoot) {
			resolved = candRoot
		} else {
			resolved = filepath.Join(envpath.SafeGetwd(), targetArg)
		}
	}
	if abs, err := filepath.Abs(resolved); err == nil {
		resolved = abs
	}
	if !envpath.IsDir(resolved) {
		_, _ = fmt.Fprintf(stderr, "Error: Directory not found: %s\n", resolved)
		return 1
	}

	if meta == nil {
		meta = fleet.NewSessionRecord(sess)
		meta.Root = initRoot
		meta.Backend = "wt"
		if os.Getenv("ZELLIJ") != "" {
			meta.Backend = "zellij"
		}
	}
	if curWd != "" && !strings.EqualFold(curWd, resolved) {
		meta.PrevWorkdir = curWd
	}
	meta.Workdir = resolved
	_ = fleet.SaveSessionState(meta)

	if nvimrpc.IsPipeLive(meta.Pipe) {
		cdLua := `local d = ...; vim.schedule(function() pcall(vim.fn.chdir, d); ` +
			`pcall(vim.cmd, "silent! checktime") end); return "OK"`
		_, _ = nvimrpc.CallLua(meta.Pipe, cdLua, []any{resolved}, 1200*time.Millisecond)
	}
	if os.Getenv("IDE_CD_SKIP_SHELL") != "1" && zellij.LiveSessionMap()[sess] == "live" {
		termID := zellij.GetRolePaneID(sess, "term")
		panes := zellij.ListPanes(sess, 1200*time.Millisecond)
		for _, p := range panes {
			if p.IsPlugin || p.Exited {
				continue
			}
			pidStr := "terminal_" + strconv.Itoa(p.ID)
			low := strings.ToLower(p.Title)
			isShellTitle := strings.Contains(low, "[shell]") || low == "shell"
			isShellProc := isShellTitle || strings.Contains(low, "pwsh") ||
				strings.Contains(low, "powershell") || strings.Contains(low, "cmd")
			if (termID != "" && pidStr == termID) || (termID == "" && isShellTitle) {
				if isShellProc {
					callerIsSelf := zellij.IsCurrentSession(sess) &&
						zellij.NormalizePaneID(os.Getenv("ZELLIJ_PANE_ID")) == pidStr
					if !callerIsSelf {
						cdLine := " Set-Location -LiteralPath " + shellutil.QuotePwshSingle(resolved)
						_, _ = zellij.SessionAction(sess, 1000*time.Millisecond, "write", "--pane-id", pidStr, "27")
						_, _ = zellij.SessionAction(sess, 1000*time.Millisecond,
							"paste", "--pane-id", pidStr, "--", cdLine)
						_, _ = zellij.SessionAction(sess, 1000*time.Millisecond, "write", "--pane-id", pidStr, "13")
					}
				}
				break
			}
		}
	}
	if os.Getenv("ZELLIJ") != "" || envpath.ResolveZellij() != "" {
		zellij.Pipe(sess, "ws-ide-state", "root="+initRoot+";workdir="+resolved, 1200*time.Millisecond)
	}
	_, _ = fmt.Fprintln(stdout, resolved)
	return 0
}

// OpenInEditor opens rawFile in the session Editor pane via Named Pipe RPC.
func OpenInEditor(
	rawFile, explicitLine, sessArg string, focusEditor, fallbackLocal bool, stdout, stderr io.Writer,
) int {
	if rawFile == "" {
		_, _ = fmt.Fprintln(stderr, "Error: 'ide open' requires a file path.")
		return 1
	}
	sess := fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	fp, lineNum := nvimrpc.SplitFileAndLine(rawFile, explicitLine)
	target := fp
	if !filepath.IsAbs(target) {
		base := envpath.SafeGetwd()
		if meta != nil && envpath.IsDir(meta.Workdir) && !envpath.IsFile(filepath.Join(base, target)) {
			base = meta.Workdir
		}
		target = envpath.ExpandUser(filepath.Join(base, target))
	} else {
		target = envpath.ExpandUser(target)
	}
	if envpath.IsDir(target) && !fallbackLocal {
		return CdWorkspace(target, sessArg, stdout, stderr)
	}
	pipe := envpath.SessionPipePath(sess)
	healDir := filepath.Dir(target)
	syncCwd := false
	if meta != nil {
		if meta.Pipe != "" {
			pipe = meta.Pipe
		}
		if envpath.IsDir(meta.Workdir) {
			healDir = meta.Workdir
			syncCwd = true
		} else if envpath.IsDir(meta.Root) {
			healDir = meta.Root
		}
	}
	batch := nvimrpc.EditorBatch{
		CanRouteRPC: true,
		GlobalLine:  lineNum,
		FileTargets: []nvimrpc.FileTarget{{Path: target, Line: lineNum}},
		BaseCwd:     healDir,
	}
	if nvimrpc.SendEditorBatch(pipe, healDir, syncCwd, batch, "") {
		if focusEditor && (os.Getenv("ZELLIJ") != "" || sessArg != "") {
			zellij.SelectRolePane(sess, "editor", true)
		}
		return 0
	}
	if LaunchEditorInIdlePane(sess, pipe, target, lineNum, focusEditor) {
		return 0
	}
	if fallbackLocal {
		nvimBin := envpath.ResolveNvim()
		if nvimBin == "" {
			_, _ = fmt.Fprintln(stderr, "Error: nvim is not installed.")
			return 1
		}
		var args []string
		if lineNum > 0 {
			args = append(args, fmt.Sprintf("+%d", lineNum))
		}
		args = append(args, target)
		cmd := exec.Command(nvimBin, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "Error: No active IDE Neovim server found for session '%s'.\n", sess)
	return 1
}

var relFileRefRe = regexp.MustCompile(`^([A-Za-z]:[^:#]+|[^:#]+)(?:[:#][Ll]?([0-9]+)(?:-[Ll]?([0-9]+))?)?$`)

// FormatRelativeFileRef formats an @path#L1-L2 prompt reference relative to baseDir.
func FormatRelativeFileRef(rawRef, baseDir string) string {
	trimmed := strings.TrimLeft(strings.TrimSpace(rawRef), "@")
	filePart := trimmed
	l1, l2 := "", ""
	if m := relFileRefRe.FindStringSubmatch(trimmed); m != nil {
		filePart = m[1]
		l1 = m[2]
		l2 = m[3]
	}
	rel := filePart
	if baseDir != "" && filepath.IsAbs(filePart) {
		if computed, err := filepath.Rel(baseDir, filePart); err == nil && !strings.HasPrefix(computed, "..") {
			rel = computed
		}
	}
	rel = strings.ReplaceAll(rel, `\`, "/")
	if l1 != "" && l2 != "" && l1 != l2 {
		return fmt.Sprintf("@%s#L%s-L%s ", rel, l1, l2)
	}
	if l1 != "" {
		return fmt.Sprintf("@%s#L%s ", rel, l1)
	}
	return fmt.Sprintf("@%s ", rel)
}

// SendToAI sanitizes and pastes text, stdin, or a file reference into the AI Agent pane.
func SendToAI(sendArgs []string, pipedInput string, stderr io.Writer) int {
	mode, payload := "", ""
	noFocus, switchSess := false, false
	var pos []string
	subEnd := false

	for i := 0; i < len(sendArgs); i++ {
		a := sendArgs[i]
		if !subEnd && a == "--" {
			subEnd = true
			continue
		}
		if subEnd {
			pos = append(pos, a)
			continue
		}
		switch {
		case a == "--stdin":
			mode = "stdin"
		case a == "--ref":
			if i+1 >= len(sendArgs) {
				_, _ = fmt.Fprintln(stderr, "Error: '--ref' requires a file path.")
				return 1
			}
			mode = "ref"
			i++
			payload = sendArgs[i]
		case strings.HasPrefix(a, "--ref="):
			mode = "ref"
			payload = a[6:]
		case a == "--text":
			if i+1 >= len(sendArgs) {
				_, _ = fmt.Fprintln(stderr, "Error: '--text' requires a text string.")
				return 1
			}
			mode = "text"
			i++
			payload = sendArgs[i]
		case strings.HasPrefix(a, "--text="):
			mode = "text"
			payload = a[7:]
		case a == "--no-focus":
			noFocus = true
			switchSess = false
		case a == "--switch":
			switchSess = true
			noFocus = false
		case strings.HasPrefix(a, "-"):
			_, _ = fmt.Fprintf(stderr, "Error: Unknown 'ide send' option '%s'.\n", a)
			return 1
		default:
			pos = append(pos, a)
		}
	}
	if mode == "" && len(pos) > 0 {
		mode = "text"
		payload = pos[0]
		pos = pos[1:]
	}
	if len(pos) > 1 {
		_, _ = fmt.Fprintf(stderr, "Error: Unexpected extra argument '%s'.\n", pos[1])
		return 1
	}
	targetSess := ""
	if len(pos) == 1 {
		targetSess = pos[0]
	}

	sess := fleet.ResolveTargetSession(targetSess)
	meta := fleet.ReadSessionState(sess)
	baseDir := envpath.SafeGetwd()
	if meta != nil {
		baseDir = shellutil.FirstNonEmpty(meta.Workdir, meta.Root, baseDir)
	}
	if mode == "stdin" {
		if pipedInput != "" {
			payload = pipedInput
		} else if !tty.IsCharTTY(os.Stdin) {
			if raw, err := io.ReadAll(os.Stdin); err == nil {
				payload = string(raw)
			}
		}
	} else if mode == "ref" && payload != "" {
		payload = FormatRelativeFileRef(payload, baseDir)
	}
	payload = shellutil.SanitizePasteText(payload)
	if payload == "" {
		return 0
	}

	stateDir := envpath.StateDir()
	_ = envpath.WriteFileAtomic(filepath.Join(stateDir, sess+".send.txt"), []byte(payload))

	zBin := envpath.ResolveZellij()
	if zBin == "" || zellij.LiveSessionMap()[sess] != "live" {
		return 0
	}
	aiPaneID := zellij.GetRolePaneID(sess, "ai")
	if aiPaneID == "" {
		aiPaneID = "terminal_0"
	}
	panes := zellij.ListPanes(sess, 1200*time.Millisecond)
	var aiEntry *zellij.PaneInfo
	for i := range panes {
		p := &panes[i]
		if !p.IsPlugin && aiPaneID == "terminal_"+strconv.Itoa(p.ID) {
			aiEntry = p
			break
		}
	}
	if aiEntry == nil {
		for i := range panes {
			p := &panes[i]
			low := strings.ToLower(p.Title)
			if !p.IsPlugin && (strings.HasPrefix(low, "ai") || strings.Contains(low, "[ai:") ||
				strings.Contains(low, "agy") || strings.Contains(low, "claude") || strings.Contains(low, "codex")) {
				aiEntry = p
				aiPaneID = "terminal_" + strconv.Itoa(p.ID)
				break
			}
		}
	}
	if aiEntry != nil && aiEntry.Exited {
		_, _ = fmt.Fprintf(stderr,
			"Error: AI pane in session '%s' has exited; refusing to paste into dead pane.\n", sess)
		return 1
	}
	if aiEntry != nil && aiEntry.IsSuppressed {
		zellij.Pipe(sess, "ws-ide-role", "toggle:ai", 1200*time.Millisecond)
	}
	_, _ = zellij.SessionAction(sess, 1500*time.Millisecond, "paste", "--pane-id", aiPaneID, "--", payload)
	if zellij.IsCurrentSession(sess) {
		if !noFocus {
			_, _ = zellij.SessionAction(sess, 1000*time.Millisecond, "focus-pane-id", aiPaneID)
		}
	} else if switchSess {
		if os.Getenv("ZELLIJ") != "" {
			_, _ = zellij.SessionAction(sess, 1500*time.Millisecond, "switch-session", "--pane-id", aiPaneID, sess)
		} else {
			cmd := exec.Command(zBin, "attach", sess)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			_ = cmd.Run()
		}
	}
	return 0
}
