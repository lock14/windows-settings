//go:build windows

// Command ide is the compiled zero-dependency Go workspace CLI for
// windows-settings (Zellij 0.46+, Windows Terminal fallback, Named Pipe RPC,
// parallel AI agents, and unified five-forge VCS).
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/keys"
	"github.com/lock14/windows-settings/internal/monitor"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func canonicalSubcommand(tok string) string {
	switch tok {
	case "-s":
		return "switch"
	case "-n":
		return "new"
	case "-o", "open-dir":
		return "dir"
	default:
		return tok
	}
}

func printHelp(topic string) int {
	if topic != "" {
		canon := canonicalSubcommand(strings.ToLower(strings.TrimSpace(topic)))
		if txt, ok := constants.SubcommandUsage[canon]; ok {
			fmt.Println(txt)
			return 0
		}
		fmt.Fprintf(os.Stderr, "Error: Unknown subcommand '%s'. Run 'ide --help' for usage.\n", topic)
		return 1
	}
	fmt.Println(constants.UsageText)
	return 0
}

func hasHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" || a == "-?" {
			return true
		}
	}
	return false
}

func run(args []string) int {
	ideSelf := os.Getenv("IDE_SELF")
	_ = os.Unsetenv("IDE_SELF")
	repoRoot := envpath.RepoRootFromSelf(ideSelf)

	// Ultra-fast paths before PATH calibration.
	if len(args) == 1 {
		switch args[0] {
		case "-h", "--help", "-?":
			return printHelp("")
		case "keys":
			return keys.Run()
		case "monitor":
			return monitor.Run()
		}
	}

	if len(args) >= 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "-?") {
		topic := ""
		if len(args) >= 2 && !strings.HasPrefix(args[1], "-") {
			topic = args[1]
		}
		return printHelp(topic)
	}

	envpath.CalibratePath(repoRoot)

	if len(args) >= 1 && args[0] == "_internal" {
		return dispatchInternal(args[1:], repoRoot)
	}

	return dispatchPublic(args, repoRoot)
}
