// Package constants holds canonical CLI usage text, default Solarized Dark
// hex slots, and IDE pane role definitions shared across internal packages.
package constants

// UsageText is the top-level CLI usage banner printed by `ide --help`.
const UsageText = `Usage:
  ide [OPTIONS] [DIR | SESSION]
  ide <COMMAND> [ARGS...]

Launch or attach to an IDE workspace session, or manage the active AI agent fleet.

Launch Options:
  --2pane                  Use 2-pane side-by-side layout (AI Agent left, Editor right)
  --agent <CLI>            Select AI CLI agent: agy (default), claude, or codex
  -d, --detach             Start workspace session detached in the background
  --desktop                Open in a standalone Zellij 1-hop GPU desktop window
  --new-window             Open workspace in a new Windows Terminal window
  --backend <zellij|wt>    Select multiplexer backend: zellij (default) or wt
  --dry-run, -DryRun       Preview workspace metadata and launch command without mutating state
  -h, --help [COMMAND]     Show general help or detailed help for a subcommand

Commands:
  list      List IDE sessions in urgency order (table, --plain, or 19-key --json)
  switch    Open the interactive IDE Fleet Switcher or switch to SESSION (alias: -s)
  new       Create a new workspace directory and launch IDE (alias: -n)
  dir       Pick a project directory with zoxide and fzf to launch IDE (alias: -o, open-dir)
  agent     Switch or restart the AI CLI agent in a session without closing Editor or Shell
  next      Jump to the oldest IDE session awaiting AI attention
  cd        Change the active working directory across Editor, Shell, and session state
  refresh   Re-apply active theme, reload top bar, refresh Editor buffers, and heal CWDs
  quit      Safely close one or more IDE sessions after checking unsaved Neovim buffers
  open      Open a file (and optional line number) in the session Editor via Named Pipe RPC
  send      Paste text, stdin, or a file reference into the session AI Agent prompt
  state     Record AI agent lifecycle state and emit OSC 7501 notification sequences
  ack       Acknowledge unseen AI attention badges for one or more sessions
  pr        Open the pull request or merge request URL for a session in the browser
  keys      Display the responsive 2-tier IDE keybinding cheatsheet
  monitor   Open the system resource monitor
  vcs       Query Git status, five-forge PR/MR URLs, and PR cache timestamps

Environment Variables:
  IDE_AI_CLI               Default AI CLI tool: agy, claude, or codex
  IDE_WORKSPACE_PARENT     Parent directory for new workspaces (default: user home directory)
  IDE_WORKSPACE_DIRS       Semicolon-separated list of workspace root directories
  IDE_LINK_RULES           Optional path to custom PowerShell workspace hooks script (links.ps1)
  IDE_DESKTOP              Set to 1 to launch standalone Zellij GPU desktop windows by default
  IDE_BACKEND              Multiplexer backend override: zellij or wt`

// SubcommandUsage maps each canonical public subcommand name to its help text.
var SubcommandUsage = map[string]string{
	"list": `Usage: ide list [--plain | --json]

List active and saved IDE workspace sessions ordered by attention urgency.

Options:
  --plain      Print one session name per line without headers or styling
  --json       Print a 19-key JSON array of fleet session records (prints [] when empty)
  -h, --help   Show help for 'ide list'`,

	"switch": `Usage: ide switch [--2pane] [--agent <CLI>] [-d | --detach] [SESSION]
Alias: ide -s

Open the interactive IDE Fleet Switcher with live AI pane previews, or attach to SESSION.
When no sessions exist on an interactive terminal, opens the directory picker automatically.

Options:
  --2pane          Use 2-pane side-by-side layout when creating or reviving a session
  --agent <CLI>    Select or switch AI CLI agent (agy, claude, or codex)
  -d, --detach     Ensure target session runs detached in the background
  -h, --help       Show help for 'ide switch'`,

	"new": `Usage: ide new [--2pane] [--agent <CLI>] [-d | --detach] [--dry-run] [NAME]
Alias: ide -n

Create a new workspace directory (via New-IdeWorkspace hook or under IDE_WORKSPACE_PARENT)
and launch or switch to its IDE session. Opens an interactive card when NAME is omitted.

Options:
  --2pane             Launch with 2-pane side-by-side layout
  --agent <CLI>       Select AI CLI agent (agy, claude, or codex)
  -d, --detach        Create and start session detached in the background
  --dry-run, -DryRun  Preview target directory and launch command without mutating state
  -h, --help          Show help for 'ide new'`,

	"dir": `Usage: ide dir [--2pane] [--agent <CLI>] [-d | --detach] [QUERY]
Aliases: ide -o, ide open-dir

Pick an existing project directory from zoxide history, configured workspace roots, and
home subdirectories using fzf with live VCS status and directory previews.

Options:
  --2pane          Launch selected directory with 2-pane side-by-side layout
  --agent <CLI>    Select AI CLI agent (agy, claude, or codex)
  -d, --detach     Start selected workspace detached in the background
  -h, --help       Show help for 'ide dir'`,

	"agent": `Usage: ide agent [<CLI> | restart] [SESSION]

Switch or restart the AI CLI agent inside SESSION in-place while keeping Editor and Shell
panes untouched. Opens a compact interactive selector card when CLI is omitted.

Arguments:
  <CLI> | restart  Target agent executable (agy, claude, codex) or 'restart'
  SESSION          Target IDE session name (defaults to current session)`,

	"next": `Usage: ide next [SESSION]

Jump directly to the oldest live IDE session waiting for AI approval or turn review.

Arguments:
  SESSION          Optional origin session name`,

	"cd": `Usage: ide cd [DIR | --reset | -] [SESSION]

Update the active workspace directory across session state, Neovim Editor, top bar, and
an idle Shell pane.

Arguments:
  DIR              Target directory path, '--reset' for initial root, or '-' for previous directory
  SESSION          Target IDE session name (defaults to current session)`,

	"refresh": `Usage: ide refresh [--dry-run] [SESSION]

Re-apply the active color theme, rebuild the cached keybinding cheatsheet, reload the
Zellij top bar plugin, refresh Neovim buffers and images, and heal drifted Editor CWDs.

Options:
  --dry-run, -DryRun  Preview refresh actions without mutating files or live sessions
  -h, --help          Show help for 'ide refresh'`,

	"quit": `Usage: ide quit [-f | --force] [SESSION...]

Safely close one or more IDE workspace sessions after verifying zero unsaved Neovim buffers
over Named Pipe RPC.

Options:
  -f, --force  Close immediately and discard unsaved Neovim buffer changes
  -h, --help   Show help for 'ide quit'`,

	"open": `Usage: ide open [-p | --preview] <FILE>[:LINE] [+LINE] [SESSION]

Open a file (and optional 1-based line number) in the session Editor pane via Named Pipe RPC,
relaunching Neovim automatically if the Editor pane is sitting at an idle shell.

Options:
  -p, --preview  Open file in Editor without moving pane focus away from caller
  -h, --help     Show help for 'ide open'`,

	"send": `Usage: ide send [--stdin | --ref <PATH>[:L1[-L2]] | --text <TEXT>] [--no-focus | --switch] [SESSION]

Sanitize and dispatch text or file references into the target session AI Agent pane via
bracketed paste without mutating the system clipboard.

Options:
  --stdin        Read prompt payload from standard input
  --ref <SPEC>   Format relative '@path#L1-L2 ' reference token for the AI prompt
  --text <TEXT>  Send literal text string
  --no-focus     Keep current pane focused when sending within the same session
  --switch       Switch client focus to the target session after pasting
  -h, --help     Show help for 'ide send'`,

	"state": `Usage: ide state <STATE> [-m | --message <TEXT>] [SESSION]

Update AI agent lifecycle state (running, approval, quota, done, or idle), emit OSC 7501
terminal attention sequences, and dispatch optional user notifications.

Options:
  -m, --message <TEXT>  Attach concise context note for approval, quota, or done states
  -h, --help            Show help for 'ide state'`,

	"ack": `Usage: ide ack [SESSION...]

Clear unseen AI attention badges and reset completed ('done') sessions back to 'idle'.

Arguments:
  SESSION...   One or more session names (defaults to current session)`,

	"pr": `Usage: ide pr [SESSION]

Open the cached or live pull request or merge request web URL for SESSION in the browser.

Arguments:
  SESSION      Target IDE session name (defaults to current session or working directory)`,

	"keys": `Usage: ide keys

Display the responsive TrueColor IDE keybinding cheatsheet (spacious 2-column layout on
wide terminals and compact 80x24 layout on small viewports).`,

	"monitor": `Usage: ide monitor

Open the interactive system resource monitor (prefers btop4win or btop when installed,
falling back to the built-in TrueColor process and memory monitor).`,

	"vcs": `Usage: ide vcs <SUBCOMMAND> [ARGS...]

Unified Git repository, five-forge PR/MR URL, and status helper shared by shell prompts and ide.

Subcommands:
  summary [--json] [DIR]                                Print branch, dirty state, detail, and PR URL
  pr-url <URL> <PR> [FORGE]                             Build forge PR or MR URL across 5 Git forges
  pr-badge <BRANCH> <UPSTREAM> <GITDIR> [COMMON] [WT]   Resolve PR badge from .git/config or cache
  stale [DIR]                                           Mark git-pr-prompt cache timestamps stale`,
}

// DefaultThemeHex provides the Solarized Dark 16-slot fallback palette.
var DefaultThemeHex = map[string]string{
	"BASE03":  "#002B36",
	"BASE02":  "#073642",
	"BASE01":  "#586E75",
	"BASE00":  "#657B83",
	"BASE0":   "#839496",
	"BASE1":   "#93A1A1",
	"BASE2":   "#EEE8D5",
	"BASE3":   "#FDF6E3",
	"YELLOW":  "#B58900",
	"ORANGE":  "#CB4B16",
	"RED":     "#DC322F",
	"MAGENTA": "#D33682",
	"VIOLET":  "#6C71C4",
	"BLUE":    "#268BD2",
	"CYAN":    "#2AA198",
	"GREEN":   "#859900",
}

// RoleSpec pairs the internal sidecar role name with the ws-bar pipe role name.
type RoleSpec struct {
	Internal string
	Pipe     string
}

// CanonicalRole normalizes an IDE pane role alias to its internal and pipe names.
func CanonicalRole(role string) RoleSpec {
	switch role {
	case "editor", "EDITOR", "nvim", "NVIM":
		return RoleSpec{Internal: "editor", Pipe: "editor"}
	case "term", "TERM", "shell", "SHELL":
		return RoleSpec{Internal: "term", Pipe: "shell"}
	default:
		return RoleSpec{Internal: "ai", Pipe: "ai"}
	}
}
