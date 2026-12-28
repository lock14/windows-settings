//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/keymap"
	"github.com/lock14/windows-settings/internal/keys"
	"github.com/lock14/windows-settings/internal/launcher"
	"github.com/lock14/windows-settings/internal/links"
	"github.com/lock14/windows-settings/internal/monitor"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/vcs"
	"github.com/lock14/windows-settings/internal/workspace"
	"github.com/lock14/windows-settings/internal/zellij"
)

func runVCS(args []string) int {
	if len(args) == 0 || hasHelpFlag(args[:1]) {
		return printHelp("vcs")
	}
	switch args[0] {
	case "summary":
		jsonOut := false
		dir := ""
		for _, a := range args[1:] {
			switch a {
			case "--json":
				jsonOut = true
			case "-h", "--help", "-?":
				return printHelp("vcs")
			default:
				if dir == "" {
					dir = a
				}
			}
		}
		if dir == "" {
			dir = envpath.SafeGetwd()
		}
		res := vcs.Summary(dir)
		if jsonOut {
			raw, _ := json.Marshal(res)
			fmt.Println(string(raw))
			return 0
		}
		dirty := "0"
		if res.Dirty {
			dirty = "1"
		}
		fmt.Printf("%s|%s|%s|%s\n", res.BranchBadge, dirty, res.Detail, res.PRURL)
		return 0

	case "pr-url":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: ide vcs pr-url <remote-url> <pr-number> [forge-hint]")
			return 1
		}
		hint := ""
		if len(args) >= 4 {
			hint = args[3]
		}
		u := vcs.BuildForgePRURL(args[1], args[2], hint)
		if u == "" {
			return 1
		}
		fmt.Println(u)
		return 0

	case "pr-badge":
		if len(args) < 4 {
			fmt.Fprintln(os.Stderr, "Usage: ide vcs pr-badge <branch> <upstream> <gitdir> [commondir] [worktree-root]")
			return 1
		}
		common := args[3]
		if len(args) >= 5 && args[4] != "" {
			common = args[4]
		}
		wtRoot := ""
		if len(args) >= 6 {
			wtRoot = args[5]
		}
		num, u := vcs.ResolveGitPRBadge(args[1], args[2], args[3], common, wtRoot)
		if num == "" {
			return 0
		}
		fmt.Printf("%s|%s\n", num, u)
		return 0

	case "stale":
		dir := envpath.SafeGetwd()
		if len(args) >= 2 {
			dir = args[1]
		}
		vcs.MarkGitPRCacheStale(dir)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Error: Unknown 'ide vcs' subcommand '%s'.\n", args[0])
		return 1
	}
}

func dumpKeymapJSON() int {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(keymap.DumpPayload()); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Print(buf.String())
	return 0
}

func runInlineModal(name, repoRoot string) int {
	switch name {
	case "keys":
		return keys.Run()
	case "sessions":
		return launcher.RunSwitcher(launcher.SwitchOpts{RepoRoot: repoRoot}, os.Stdout, os.Stderr)
	case "new":
		return launcher.RunNew(launcher.NewCardOpts{RepoRoot: repoRoot}, os.Stdout, os.Stderr)
	case "dir":
		return launcher.RunDir(launcher.DirOpts{RepoRoot: repoRoot}, os.Stdout, os.Stderr)
	case "agent":
		return launcher.RunAgent("", "", repoRoot, os.Stdout, os.Stderr)
	default:
		return monitor.Run()
	}
}

func resolveOpenBatchPipe(sessArg string) (sess, pipe, healDir string, syncCwd bool) {
	sess = fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	if sessArg == "" {
		if envSock := strings.TrimSpace(os.Getenv("NVIM_IDE_SOCKET")); nvimrpc.IsPipeLive(envSock) {
			pipe = envSock
		}
	}
	if pipe == "" {
		cand := envpath.SessionPipePath(sess)
		if meta != nil && meta.Pipe != "" {
			cand = meta.Pipe
		}
		if nvimrpc.IsPipeLive(cand) {
			pipe = cand
		}
	}
	if sessArg == "" && envpath.IsDir(os.Getenv("IDE_WORKDIR")) {
		healDir = os.Getenv("IDE_WORKDIR")
		syncCwd = true
	} else if meta != nil && envpath.IsDir(meta.Workdir) {
		healDir = meta.Workdir
		syncCwd = true
	} else if meta != nil && envpath.IsDir(meta.Root) {
		healDir = meta.Root
	}
	return sess, pipe, healDir, syncCwd
}

func runOpenBatch(opArgs []string) int {
	cwd := envpath.SafeGetwd()
	focus := true
	sessArg := ""
	var edArgs []string
	end := false
	for i := 0; i < len(opArgs); i++ {
		a := opArgs[i]
		if !end && a == "--" {
			end = true
			continue
		}
		if !end {
			switch a {
			case "--cwd":
				if i+1 < len(opArgs) {
					i++
					cwd = opArgs[i]
				}
				continue
			case "--no-focus":
				focus = false
				continue
			case "--session":
				if i+1 < len(opArgs) {
					i++
					sessArg = opArgs[i]
				}
				continue
			}
		}
		edArgs = append(edArgs, a)
	}
	batch := nvimrpc.ParseEditorCLIArgs(edArgs, cwd)
	if !batch.CanRouteRPC {
		return 2
	}
	sess, pipe, healDir, syncCwd := resolveOpenBatchPipe(sessArg)
	if pipe == "" {
		return 2
	}
	if healDir == "" {
		healDir = cwd
	}
	if !nvimrpc.SendEditorBatch(pipe, healDir, syncCwd, batch, "") {
		return 2
	}
	if focus && (os.Getenv("ZELLIJ") != "" || sessArg != "") {
		zellij.SelectRolePane(sess, "editor", true)
	}
	return 0
}

func dispatchInternal(rem []string, repoRoot string) int {
	if len(rem) == 0 {
		fmt.Fprintln(os.Stderr, "Error: 'ide _internal' requires an operation name.")
		return 1
	}
	op := rem[0]
	opArgs := rem[1:]

	switch op {
	case "dump-keymap":
		return dumpKeymapJSON()
	case "pane-init":
		role := "ai"
		if len(opArgs) >= 1 {
			role = opArgs[0]
		}
		return workspace.RunPaneInit(role)
	case "write-keys-cache":
		if err := keys.WriteKeysCache(envpath.StateDir()); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	case "toggle-modal":
		if len(opArgs) < 1 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal toggle-modal' requires a modal name.")
			return 1
		}
		mName := strings.ToLower(opArgs[0])
		exe, _ := os.Executable()
		rc := zellij.ToggleModal(mName, exe)
		if rc == 2 {
			return runInlineModal(mName, repoRoot)
		}
		return rc
	case "run-modal":
		if len(opArgs) < 1 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal run-modal' requires a modal name.")
			return 1
		}
		mName := strings.ToLower(opArgs[0])
		return zellij.RunModal(mName, func() int {
			return runInlineModal(mName, repoRoot)
		})
	case "sessions-lines":
		entries := fleet.ClassifyFleet(true)
		cw := fleet.MeasureColumnWidths(entries, 0)
		for _, r := range fleet.FormatFzfSessionRows(entries, cw) {
			fmt.Println(r)
		}
		return 0
	case "session-preview":
		follow := false
		maxFrames := 0
		target := ""
		for i := 0; i < len(opArgs); i++ {
			a := opArgs[i]
			switch {
			case a == "--follow":
				follow = true
			case a == "--max-frames" && i+1 < len(opArgs):
				i++
				maxFrames, _ = strconv.Atoi(opArgs[i])
			case target == "":
				target = a
			}
		}
		return fleet.RunSessionPreview(fleet.ResolveTargetSession(target), follow, maxFrames)
	case "dir-preview":
		curSess, dirTarget := "", ""
		afterSep := false
		for i := 0; i < len(opArgs); i++ {
			a := opArgs[i]
			if !afterSep && a == "--" {
				afterSep = true
				continue
			}
			if !afterSep && a == "--session" && i+1 < len(opArgs) {
				i++
				curSess = opArgs[i]
				continue
			}
			if dirTarget == "" {
				dirTarget = a
			} else if curSess == "" {
				curSess = a
			}
		}
		return launcher.RenderDirPreview(dirTarget, curSess, os.Stdout)
	case "open-batch":
		return runOpenBatch(opArgs)
	case "open-or-edit":
		if runOpenBatch(opArgs) == 0 {
			return 0
		}
		nvimBin := envpath.ResolveNvim()
		if nvimBin == "" {
			fmt.Fprintln(os.Stderr, "Error: nvim is not installed.")
			return 1
		}
		cmd := exec.Command(nvimBin, opArgs...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			return 1
		}
		return 0
	case "open-link":
		return links.OpenLink(
			opArgs,
			func(dir, sess string) int { return workspace.CdWorkspace(dir, sess, os.Stdout, os.Stderr) },
			workspace.LaunchEditorInIdlePane,
		)
	case "agy-hook":
		ev := ""
		if len(opArgs) >= 1 {
			ev = opArgs[0]
		}
		return fleet.RunAgyHook(ev)
	case "toggle":
		sess := ""
		if len(opArgs) >= 1 {
			sess = opArgs[0]
		}
		return workspace.ToggleMainPane(sess)
	case "focus":
		if len(opArgs) < 1 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal focus' requires a role (ai, editor, or term).")
			return 1
		}
		sess := ""
		if len(opArgs) >= 2 {
			sess = opArgs[1]
		}
		return workspace.FocusRole(opArgs[0], sess)
	case "park":
		if len(opArgs) < 1 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal park' requires a role (ai, editor, or term).")
			return 1
		}
		sess := ""
		if len(opArgs) >= 2 {
			sess = opArgs[1]
		}
		return workspace.ToggleRole(opArgs[0], sess)
	case "swap":
		if len(opArgs) < 1 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal swap' requires a direction (left, down, up, or right).")
			return 1
		}
		sess := ""
		if len(opArgs) >= 2 {
			sess = opArgs[1]
		}
		return workspace.SwapPane(opArgs[0], sess, os.Stderr)
	case "copy":
		return workspace.CopyClipboardFromReader(os.Stdin)
	case "paste":
		return workspace.PasteClipboardToPane(opArgs)
	case "rpc-lua":
		if len(opArgs) < 2 {
			fmt.Fprintln(os.Stderr, "Error: 'ide _internal rpc-lua' requires <pipe> <lua-code> [args...].")
			return 1
		}
		var luaArgs []any
		for _, s := range opArgs[2:] {
			luaArgs = append(luaArgs, s)
		}
		out, st := nvimrpc.CallLua(opArgs[0], opArgs[1], luaArgs, 1500*time.Millisecond)
		if st != nvimrpc.StatusOK {
			if out != "" {
				fmt.Fprintln(os.Stderr, out)
			}
			return 1
		}
		fmt.Println(out)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Error: Unknown internal operation '%s'.\n", op)
		return 1
	}
}
