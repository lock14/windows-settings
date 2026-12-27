//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/keys"
	"github.com/lock14/windows-settings/internal/launcher"
	"github.com/lock14/windows-settings/internal/monitor"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/workspace"
)

var publicCommands = map[string]bool{
	"list": true, "switch": true, "-s": true, "new": true, "-n": true,
	"dir": true, "-o": true, "open-dir": true, "agent": true, "next": true,
	"cd": true, "refresh": true, "quit": true, "open": true, "send": true,
	"state": true, "ack": true, "pr": true, "keys": true, "monitor": true, "vcs": true,
}

type launchOptions struct {
	layout         string
	layoutExplicit bool
	newWindow      bool
	detach         bool
	desktop        bool
	dryRun         bool
	backend        string
	aiCLI          string
	aiFromFlag     bool
}

func defaultLaunchOptions() launchOptions {
	aiCLI := strings.TrimSpace(os.Getenv("IDE_AI_CLI"))
	if aiCLI == "" {
		aiCLI = "agy"
	}
	return launchOptions{
		layout:  "3pane",
		desktop: os.Getenv("IDE_DESKTOP") == "1",
		backend: strings.ToLower(strings.TrimSpace(os.Getenv("IDE_BACKEND"))),
		aiCLI:   aiCLI,
	}
}

func dispatchPublic(rawArgs []string, repoRoot string) int {
	opts := defaultLaunchOptions()
	subCmd := ""
	var subArgs []string
	var launchPos []string
	endFlags := false

	for i := 0; i < len(rawArgs); i++ {
		tok := rawArgs[i]
		if !endFlags && len(launchPos) == 0 && publicCommands[tok] {
			subCmd = canonicalSubcommand(tok)
			if i+1 < len(rawArgs) {
				subArgs = rawArgs[i+1:]
			}
			break
		}
		if endFlags {
			launchPos = append(launchPos, tok)
			continue
		}
		switch {
		case tok == "--":
			endFlags = true
		case tok == "-h" || tok == "--help" || tok == "-?":
			topic := ""
			if i+1 < len(rawArgs) && !strings.HasPrefix(rawArgs[i+1], "-") {
				topic = rawArgs[i+1]
			}
			return printHelp(topic)
		case tok == "--2pane":
			opts.layout = "2pane"
			opts.layoutExplicit = true
		case tok == "--3pane":
			opts.layout = "3pane"
			opts.layoutExplicit = true
		case tok == "--agent":
			if i+1 >= len(rawArgs) {
				fmt.Fprintln(os.Stderr, "Error: --agent requires a CLI name (agy, claude, or codex).")
				return 1
			}
			i++
			opts.aiCLI = rawArgs[i]
			opts.aiFromFlag = true
		case strings.HasPrefix(tok, "--agent="):
			opts.aiCLI = tok[8:]
			opts.aiFromFlag = true
		case tok == "-d" || tok == "--detach":
			opts.detach = true
		case tok == "--desktop":
			opts.desktop = true
		case tok == "--new-window":
			opts.newWindow = true
		case tok == "--backend":
			if i+1 >= len(rawArgs) {
				fmt.Fprintln(os.Stderr, "Error: --backend requires zellij or wt.")
				return 1
			}
			i++
			opts.backend = strings.ToLower(strings.TrimSpace(rawArgs[i]))
			if opts.backend != "zellij" && opts.backend != "wt" {
				fmt.Fprintf(os.Stderr, "Error: Invalid --backend '%s'. Expected zellij or wt.\n", opts.backend)
				return 1
			}
		case strings.HasPrefix(tok, "--backend="):
			opts.backend = strings.ToLower(strings.TrimSpace(tok[10:]))
			if opts.backend != "zellij" && opts.backend != "wt" {
				fmt.Fprintf(os.Stderr, "Error: Invalid --backend '%s'. Expected zellij or wt.\n", opts.backend)
				return 1
			}
		case tok == "--dry-run" || tok == "-DryRun":
			opts.dryRun = true
		case strings.HasPrefix(tok, "-") && tok != "-":
			fmt.Fprintf(os.Stderr, "Error: Unknown option '%s'. Run 'ide --help' for usage.\n", tok)
			return 1
		default:
			launchPos = append(launchPos, tok)
		}
	}

	if subCmd == "" {
		if len(launchPos) > 1 {
			fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s'. Run 'ide --help' for usage.\n", launchPos[1])
			return 1
		}
		target := ""
		if len(launchPos) == 1 {
			target = launchPos[0]
		}
		return workspace.LaunchWorkspace(workspace.LaunchConfig{
			TargetDirArg: target, Layout: opts.layout, RequestedBackend: opts.backend,
			RequestedAI: opts.aiCLI, AIFromFlag: opts.aiFromFlag,
			Detach: opts.detach, Desktop: opts.desktop, NewWindow: opts.newWindow,
			DryRun: opts.dryRun, RepoRoot: repoRoot,
			OnSwitchAgent: func(cli, sess string) int {
				return launcher.RunAgent(cli, sess, repoRoot, os.Stdout, os.Stderr)
			},
		}, os.Stdout, os.Stderr)
	}

	if hasHelpFlag(subArgs) {
		return printHelp(subCmd)
	}

	switch subCmd {
	case "list":
		return runList(subArgs)
	case "switch", "new", "dir":
		return runPicker(subCmd, opts, subArgs, repoRoot)
	case "agent":
		return runAgent(subArgs, repoRoot)
	case "next":
		return runNext(subArgs, repoRoot)
	case "cd":
		return runCd(subArgs)
	case "refresh":
		return runRefresh(opts.dryRun, subArgs, repoRoot)
	case "quit":
		return runQuit(subArgs)
	case "open":
		return runOpen(subArgs)
	case "send":
		return workspace.SendToAI(subArgs, "", os.Stderr)
	case "state":
		return runState(subArgs)
	case "ack":
		return runAck(subArgs)
	case "pr":
		return runPR(subArgs)
	case "keys":
		if len(subArgs) > 0 {
			fmt.Fprintf(os.Stderr,
				"Error: Unknown 'ide keys' argument '%s'. Run 'ide keys --help' for usage.\n", subArgs[0])
			return 1
		}
		return keys.Run()
	case "monitor":
		if len(subArgs) > 0 {
			fmt.Fprintf(os.Stderr,
				"Error: Unknown 'ide monitor' argument '%s'. Run 'ide monitor --help' for usage.\n", subArgs[0])
			return 1
		}
		return monitor.Run()
	case "vcs":
		return runVCS(subArgs)
	}
	return 1
}

func runList(args []string) int {
	plain, jsonOut := false, false
	for _, a := range args {
		switch a {
		case "--plain":
			plain = true
		case "--json":
			jsonOut = true
		default:
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide list' option '%s'. Run 'ide list --help' for usage.\n", a)
			return 1
		}
	}
	if plain && jsonOut {
		fmt.Fprintln(os.Stderr, "Error: '--plain' and '--json' cannot be combined.")
		return 1
	}
	return fleet.PrintList(os.Stdout, plain, jsonOut, tty.IsCharTTY(os.Stdout))
}

func runPicker(subCmd string, opts launchOptions, subArgs []string, repoRoot string) int {
	var pos []string
	end := false
	for i := 0; i < len(subArgs); i++ {
		a := subArgs[i]
		if !end && a == "--" {
			end = true
			continue
		}
		if end {
			pos = append(pos, a)
			continue
		}
		switch {
		case a == "--2pane":
			opts.layout, opts.layoutExplicit = "2pane", true
		case a == "--3pane":
			opts.layout, opts.layoutExplicit = "3pane", true
		case a == "--desktop":
			opts.desktop = true
		case a == "--new-window":
			opts.newWindow = true
		case a == "-d" || a == "--detach":
			opts.detach = true
		case a == "--dry-run" || a == "-DryRun":
			if subCmd == "switch" {
				fmt.Fprintf(os.Stderr, "Error: Unknown 'ide switch' option '%s'.\n", a)
				return 1
			}
			opts.dryRun = true
		case a == "--agent":
			if i+1 >= len(subArgs) {
				fmt.Fprintln(os.Stderr, "Error: --agent requires a CLI name.")
				return 1
			}
			i++
			opts.aiCLI, opts.aiFromFlag = subArgs[i], true
		case strings.HasPrefix(a, "--agent="):
			opts.aiCLI, opts.aiFromFlag = a[8:], true
		case a == "--backend":
			if i+1 >= len(subArgs) {
				fmt.Fprintln(os.Stderr, "Error: --backend requires zellij or wt.")
				return 1
			}
			i++
			opts.backend = strings.ToLower(strings.TrimSpace(subArgs[i]))
		case strings.HasPrefix(a, "--backend="):
			opts.backend = strings.ToLower(strings.TrimSpace(a[10:]))
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide %s' option '%s'.\n", subCmd, a)
			return 1
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) > 1 {
		fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s' for 'ide %s'.\n", pos[1], subCmd)
		return 1
	}
	argVal := ""
	if len(pos) == 1 {
		argVal = pos[0]
	}
	switch subCmd {
	case "switch":
		swLay := ""
		if opts.layoutExplicit {
			swLay = opts.layout
		}
		return launcher.RunSwitcher(launcher.SwitchOpts{
			SessionArg: argVal, Layout: swLay, RequestedAI: opts.aiCLI, AIFromFlag: opts.aiFromFlag,
			Detach: opts.detach, Desktop: opts.desktop, NewWindow: opts.newWindow,
			RequestedBackend: opts.backend, RepoRoot: repoRoot,
		}, os.Stdout, os.Stderr)
	case "new":
		return launcher.RunNew(launcher.NewCardOpts{
			NameArg: argVal, Layout: opts.layout, RequestedAI: opts.aiCLI, AIFromFlag: opts.aiFromFlag,
			Detach: opts.detach, Desktop: opts.desktop, NewWindow: opts.newWindow,
			RequestedBackend: opts.backend, DryRun: opts.dryRun, RepoRoot: repoRoot,
		}, os.Stdout, os.Stderr)
	default:
		return launcher.RunDir(launcher.DirOpts{
			QueryArg: argVal, Layout: opts.layout, RequestedAI: opts.aiCLI, AIFromFlag: opts.aiFromFlag,
			Detach: opts.detach, Desktop: opts.desktop, NewWindow: opts.newWindow,
			RequestedBackend: opts.backend, DryRun: opts.dryRun, RepoRoot: repoRoot,
		}, os.Stdout, os.Stderr)
	}
}

func runAgent(args []string, repoRoot string) int {
	var pos []string
	end := false
	for _, a := range args {
		if !end && a == "--" {
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide agent' option '%s'.\n", a)
			return 1
		}
		pos = append(pos, a)
	}
	if len(pos) > 2 {
		fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s' for 'ide agent'.\n", pos[2])
		return 1
	}
	cli, sess := "", ""
	if len(pos) >= 1 {
		cli = pos[0]
	}
	if len(pos) >= 2 {
		sess = pos[1]
	}
	return launcher.RunAgent(cli, sess, repoRoot, os.Stdout, os.Stderr)
}

func runNext(args []string, repoRoot string) int {
	if len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "-")) {
		fmt.Fprintln(os.Stderr, "Error: Invalid arguments for 'ide next'. Run 'ide next --help' for usage.")
		return 1
	}
	target := ""
	if len(args) == 1 {
		target = args[0]
	}
	if hit := fleet.NextAttention(target); hit != "" {
		return launcher.SwitchOrAttach(hit, "ai", launcher.SwitchOpts{RepoRoot: repoRoot}, os.Stdout, os.Stderr)
	}
	fmt.Println("No IDE agents waiting for attention.")
	return 0
}

func runCd(args []string) int {
	var pos []string
	end := false
	for _, a := range args {
		if !end && a == "--" {
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") && a != "--reset" && a != "-" {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide cd' option '%s'.\n", a)
			return 1
		}
		pos = append(pos, a)
	}
	if len(pos) > 2 {
		fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s' for 'ide cd'.\n", pos[2])
		return 1
	}
	dir, sess := "", ""
	if len(pos) >= 1 {
		dir = pos[0]
	}
	if len(pos) >= 2 {
		sess = pos[1]
	}
	return workspace.CdWorkspace(dir, sess, os.Stdout, os.Stderr)
}

func runRefresh(dryRun bool, args []string, repoRoot string) int {
	sess := ""
	for _, a := range args {
		switch {
		case a == "--dry-run" || a == "-DryRun":
			dryRun = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide refresh' option '%s'.\n", a)
			return 1
		case sess == "":
			sess = a
		default:
			fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s' for 'ide refresh'.\n", a)
			return 1
		}
	}
	return workspace.RefreshSessions(sess, repoRoot, dryRun, os.Stdout)
}

func runQuit(args []string) int {
	force := false
	var targets []string
	end := false
	for _, a := range args {
		if !end && a == "--" {
			end = true
			continue
		}
		if !end && (a == "-f" || a == "--force") {
			force = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide quit' option '%s'.\n", a)
			return 1
		}
		targets = append(targets, a)
	}
	return workspace.QuitSessions(targets, force, os.Stdout, os.Stderr)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func runOpen(args []string) int {
	preview := false
	explicitLine := ""
	var pos []string
	end := false
	for _, a := range args {
		if !end && a == "--" {
			end = true
			continue
		}
		if !end && (a == "-p" || a == "--preview") {
			preview = true
			continue
		}
		if !end && strings.HasPrefix(a, "+") && isDigits(a[1:]) {
			explicitLine = a[1:]
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide open' option '%s'.\n", a)
			return 1
		}
		pos = append(pos, a)
	}
	if len(pos) == 0 {
		fmt.Fprintln(os.Stderr, "Error: 'ide open' requires a file path. Run 'ide open --help' for usage.")
		return 1
	}
	if explicitLine == "" && len(pos) >= 2 && isDigits(pos[1]) {
		explicitLine = pos[1]
		pos = append(pos[:1], pos[2:]...)
	}
	if len(pos) > 2 {
		fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s' for 'ide open'.\n", pos[2])
		return 1
	}
	sess := ""
	if len(pos) == 2 {
		sess = pos[1]
	}
	return workspace.OpenInEditor(pos[0], explicitLine, sess, !preview, false, os.Stdout, os.Stderr)
}

func runState(args []string) int {
	rawState, msg, sess := "", "", ""
	var jsonArgs []string
	end := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !end && a == "--" {
			end = true
			continue
		}
		if !end && (a == "-m" || a == "--message") {
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "Error: '%s' requires a text string.\n", a)
				return 1
			}
			i++
			msg = args[i]
			continue
		}
		if !end && strings.HasPrefix(a, "--message=") {
			msg = a[10:]
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide state' option '%s'.\n", a)
			return 1
		}
		trimmed := strings.TrimSpace(a)
		switch {
		case rawState == "":
			rawState = a
		case strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}"):
			jsonArgs = append(jsonArgs, trimmed)
		case sess == "":
			sess = a
		default:
			fmt.Fprintf(os.Stderr, "Error: Unexpected extra argument '%s'.\n", a)
			return 1
		}
	}
	if rawState == "" {
		fmt.Fprintln(os.Stderr, "Error: 'ide state' requires a state (running, approval, quota, done, or idle).")
		return 1
	}
	stdinRaw := fleet.DrainHookStdin("WS_AGENT_STATE_STDIN")
	return fleet.SetAgentState(rawState, sess, msg, jsonArgs, stdinRaw, os.Stderr)
}

func runAck(args []string) int {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "Error: Unknown 'ide ack' option '%s'.\n", a)
			return 1
		}
	}
	return fleet.AckAttention(args)
}

func runPR(args []string) int {
	if len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "-")) {
		fmt.Fprintln(os.Stderr, "Error: Invalid arguments for 'ide pr'. Run 'ide pr --help' for usage.")
		return 1
	}
	target := ""
	if len(args) == 1 {
		target = args[0]
	}
	return fleet.OpenSessionPR(target, os.Stdout, os.Stderr)
}

// Drain unused imports guard helper.
var _ io.Writer = os.Stdout
