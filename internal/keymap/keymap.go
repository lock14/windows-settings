// Package keymap holds the canonical TUI keybinding registry, width-fitted
// footers, and top-bar hitbox specifications shared across ide surfaces.
package keymap

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/constants"
)

// Canonical interactive picker prompts and modal navigation keys.
const (
	SessionsPrompt     = "IDE > "
	NewWorkspacePrompt = "New IDE > "
	OpenDirPrompt      = "Open IDE > "

	SwitcherAbortKey    = "alt-w"
	DirPickerFlipNewKey = "alt-n"
	CreateWSFlipOpenKey = "alt-o"
	CreateWSLayoutKey   = "alt-2"
	AgentModalKey       = "alt-r"
	MonitorChord        = "Alt+Shift+M"
	JumpWaitingChord    = "Alt+Shift+W"
	AgentSubagentChord  = "Alt+g"

	TopbarZoomChord = "Alt+z"
)

// RoleSpec defines top-bar chords and compact park badge for a pane role.
type RoleSpec struct {
	FocusChord       string `json:"focus_chord"`
	ParkChord        string `json:"park_chord"`
	CompactParkBadge string `json:"compact_park_badge"`
}

// TopbarRoleSpecs holds canonical top-bar role chords matching config/zellij/config.kdl.
var TopbarRoleSpecs = map[string]RoleSpec{
	"ai":     {FocusChord: "Alt+a", ParkChord: "Alt+A", CompactParkBadge: "A"},
	"editor": {FocusChord: "Alt+e", ParkChord: "Alt+E", CompactParkBadge: "E"},
	"term":   {FocusChord: "Alt+t", ParkChord: "Alt+T", CompactParkBadge: "T"},
}

// KeyAction defines a TUI shortcut's labels, width-tier priorities, and fzf keys.
type KeyAction struct {
	ActionID     string   `json:"action_id"`
	FullLabel    string   `json:"full_label"`
	CompactLabel string   `json:"compact_label"`
	TinyLabel    string   `json:"tiny_label"`
	Priority     int      `json:"priority"`
	FzfExpect    []string `json:"fzf_expect,omitempty"`
	FzfKeys      []string `json:"fzf_keys,omitempty"`
}

// LabelForWidth selects the modifier-consistent label tier for width.
func (a KeyAction) LabelForWidth(width int) string {
	if width >= 58 {
		return a.FullLabel
	}
	if width >= 54 {
		return a.CompactLabel
	}
	return a.TinyLabel
}

// SwitcherSessionActions is the canonical ordered registry of fleet switcher shortcuts.
var SwitcherSessionActions = []KeyAction{
	{ActionID: "switch", FullLabel: "Enter: switch", CompactLabel: "Enter: switch", TinyLabel: "Enter: go",
		Priority: 0, FzfKeys: []string{"enter"}},
	{ActionID: "close", FullLabel: "Alt+w: close", CompactLabel: "M-w: close", TinyLabel: "M-w: close",
		Priority: 1, FzfKeys: []string{SwitcherAbortKey}},
	{ActionID: "help", FullLabel: "F1: keys", CompactLabel: "F1: keys", TinyLabel: "F1: ?",
		Priority: 2, FzfKeys: []string{"f1", "alt-?"}},
	{ActionID: "ack", FullLabel: "Ctrl+y: ack", CompactLabel: "C-y: ack", TinyLabel: "C-y: ack",
		Priority: 3, FzfKeys: []string{"ctrl-y"}},
	{ActionID: "new", FullLabel: "Alt+n: new", CompactLabel: "M-n: new", TinyLabel: "M-n: new",
		Priority: 4, FzfExpect: []string{DirPickerFlipNewKey}},
	{ActionID: "open", FullLabel: "Alt+o: dir", CompactLabel: "M-o: dir", TinyLabel: "M-o: dir",
		Priority: 5, FzfExpect: []string{CreateWSFlipOpenKey}},
	{ActionID: "agent", FullLabel: "Alt+r: agent", CompactLabel: "M-r: agent", TinyLabel: "M-r: agent",
		Priority: 6, FzfExpect: []string{AgentModalKey}},
	{ActionID: "quit", FullLabel: "Ctrl+x: quit", CompactLabel: "C-x: quit", TinyLabel: "C-x: quit",
		Priority: 7, FzfKeys: []string{"ctrl-x"}},
	{ActionID: "pr", FullLabel: "Ctrl+o: PR", CompactLabel: "C-o: PR", TinyLabel: "C-o: PR",
		Priority: 8, FzfKeys: []string{"ctrl-o"}},
	{ActionID: "pane", FullLabel: "Ctrl+a/e/t: pane", CompactLabel: "C-a/e/t: pane", TinyLabel: "C-a/e/t: pane",
		Priority: 9, FzfExpect: []string{"ctrl-a", "ctrl-e", "ctrl-t", "alt-a", "alt-e", "alt-t"}},
	{ActionID: "reload", FullLabel: "Ctrl+r/F5: reload", CompactLabel: "C-r/F5: reload", TinyLabel: "F5: sync",
		Priority: 10, FzfKeys: []string{"ctrl-r", "f5"}},
}

// SessionsExpectSpec returns the comma-separated fzf --expect key list.
func SessionsExpectSpec() string {
	return "ctrl-a,ctrl-e,ctrl-t,alt-a,alt-e,alt-t,ctrl-n,alt-n,alt-o,alt-r"
}

// FormatCardFooter joins as many hints as fit within innerWidth using " · " separators.
func FormatCardFooter(hints []string, innerWidth int) string {
	sep := " · "
	budget := max(10, innerWidth-4)
	var chosen []string
	for _, h := range hints {
		cand := append(append([]string(nil), chosen...), h)
		candStr := " " + strings.Join(cand, sep) + " "
		if ansi.VisibleWidth(candStr) <= budget || len(chosen) == 0 {
			chosen = cand
		}
	}
	out := " " + strings.Join(chosen, sep) + " "
	if ansi.VisibleWidth(out) > budget {
		return " " + ansi.TruncVisible(strings.Join(chosen, sep), max(1, budget-2), "…") + " "
	}
	return out
}

// FormatSessionsFooter builds the priority-packed footer label for the fleet switcher.
func FormatSessionsFooter(paneW int) string {
	ordered := append([]KeyAction(nil), SwitcherSessionActions...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].Priority < ordered[j].Priority
	})
	hints := make([]string, 0, len(ordered))
	for _, a := range ordered {
		hints = append(hints, a.LabelForWidth(paneW))
	}
	return FormatCardFooter(hints, max(20, paneW-2))
}

// FormatDirPickerFooter builds the footer label for `ide dir`.
func FormatDirPickerFooter(paneW int, fromSwitcher bool) string {
	escHint := "Esc: cancel"
	if fromSwitcher {
		escHint = "Esc: back to sessions"
	}
	return FormatCardFooter([]string{"Enter: launch", "Alt+n: new", escHint}, max(20, paneW-2))
}

// DumpPayload returns a JSON-serializable map describing canonical IDE keybindings.
func DumpPayload() map[string]any {
	widths := []int{40, 54, 58, 80, 90, 120}
	footers := make(map[string]string, len(widths))
	for _, w := range widths {
		footers[strconv.Itoa(w)] = FormatSessionsFooter(w)
	}
	return map[string]any{
		"usage_text":         constants.UsageText,
		"topbar_role_specs":  TopbarRoleSpecs,
		"topbar_zoom_chord":  TopbarZoomChord,
		"open_dir_prompt":    OpenDirPrompt,
		"switcher_abort_key": SwitcherAbortKey,
		"monitor_chord":      MonitorChord,
		"jump_waiting_chord": JumpWaitingChord,
		"agent_subagent_key": AgentSubagentChord,
		"sessions_expect":    SessionsExpectSpec(),
		"actions":            SwitcherSessionActions,
		"footers":            footers,
		"dir_picker_footer":  FormatDirPickerFooter(120, true),
		"fmt_version":        fmt.Sprintf("ide-go/%d", len(SwitcherSessionActions)),
	}
}
