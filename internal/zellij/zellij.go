//go:build windows

// Package zellij wraps Zellij 0.46+ CLI operations, bounded pane/pipe queries,
// and Win32 lockfile-guarded floating modals.
package zellij

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/shellutil"
)

var digitsOnlyRe = regexp.MustCompile(`^[0-9]+$`)

// NormalizePaneID converts numeric IDs to terminal_<n> format.
func NormalizePaneID(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	if digitsOnlyRe.MatchString(t) {
		return "terminal_" + t
	}
	return t
}

// CurrentSessionToken returns the sanitized ZELLIJ_SESSION_NAME token, or "".
func CurrentSessionToken() string {
	if s := strings.TrimSpace(os.Getenv("ZELLIJ_SESSION_NAME")); s != "" {
		return shellutil.SanitizeNameToken(s)
	}
	return ""
}

// IsCurrentSession reports whether sessionName matches the active Zellij session.
func IsCurrentSession(sessionName string) bool {
	if os.Getenv("ZELLIJ") == "" || sessionName == "" {
		return false
	}
	cur := CurrentSessionToken()
	return cur != "" && strings.EqualFold(sessionName, cur)
}

// LiveSessionMap returns active Zellij sessions mapped to "live" or "exited".
func LiveSessionMap() map[string]string {
	out := map[string]string{}
	zBin := envpath.ResolveZellij()
	if zBin == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, zBin, "list-sessions", "-n")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return out
	}
	for _, rawLine := range strings.Split(stdout.String(), "\n") {
		s := strings.TrimSpace(rawLine)
		if s == "" || strings.HasPrefix(s, "No active zellij sessions") {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if strings.Contains(s, "EXITED") {
			out[name] = "exited"
		} else {
			out[name] = "live"
		}
	}
	return out
}

// SessionAction executes `zellij [--session S] action ...` with a bounded timeout.
func SessionAction(sessionName string, timeout time.Duration, actionArgs ...string) (string, bool) {
	zBin := envpath.ResolveZellij()
	if zBin == "" || len(actionArgs) == 0 {
		return "", false
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	var args []string
	if sessionName != "" && !IsCurrentSession(sessionName) {
		args = append(args, "--session", sessionName)
	}
	args = append(args, "action")
	args = append(args, actionArgs...)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, zBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return strings.TrimRight(stdout.String(), "\r\n"), true
}

// Pipe sends a payload to a Zellij plugin pipe with a bounded timeout.
func Pipe(sessionName, pipeName, payload string, timeout time.Duration) bool {
	zBin := envpath.ResolveZellij()
	if zBin == "" || pipeName == "" || payload == "" {
		return false
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	var args []string
	if sessionName != "" && !IsCurrentSession(sessionName) {
		args = append(args, "--session", sessionName)
	}
	args = append(args, "pipe", "--name", pipeName, "--", payload)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, zBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

// PaneInfo represents a subset of `zellij action list-panes --all --json`.
type PaneInfo struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	IsPlugin     bool   `json:"is_plugin"`
	IsFloating   bool   `json:"is_floating"`
	IsSuppressed bool   `json:"is_suppressed"`
	Exited       bool   `json:"exited"`
	Attention    struct {
		Muted *bool `json:"muted"`
	} `json:"attention"`
}

// ListPanes returns parsed panes for sessionName with a bounded timeout.
func ListPanes(sessionName string, timeout time.Duration) []PaneInfo {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	raw, ok := SessionAction(sessionName, timeout, "list-panes", "--all", "--json")
	if !ok || raw == "" {
		return nil
	}
	var panes []PaneInfo
	if err := json.Unmarshal([]byte(raw), &panes); err != nil {
		return nil
	}
	return panes
}

// DumpScreen captures ANSI screen contents of paneID (or the active pane when empty).
func DumpScreen(sessionName, paneID string, timeout time.Duration) string {
	if timeout <= 0 {
		timeout = 1200 * time.Millisecond
	}
	norm := NormalizePaneID(paneID)
	args := []string{"dump-screen", "--ansi"}
	if norm != "" {
		args = append(args, "--pane-id", norm)
	}
	raw, ok := SessionAction(sessionName, timeout, args...)
	if !ok {
		return ""
	}
	return raw
}

// SaveRolePaneID writes the normalized pane ID sidecar for session and role.
func SaveRolePaneID(sessionName, role, paneID string) {
	norm := NormalizePaneID(paneID)
	if sessionName == "" || norm == "" {
		return
	}
	_ = envpath.WriteFileAtomic(envpath.RoleSidecarPath(sessionName, role), []byte(norm+"\n"))
}

// GetRolePaneID reads the normalized pane ID sidecar for session and role.
func GetRolePaneID(sessionName, role string) string {
	if sessionName == "" {
		return ""
	}
	raw, err := os.ReadFile(envpath.RoleSidecarPath(sessionName, role))
	if err != nil {
		return ""
	}
	return NormalizePaneID(string(raw))
}

// SelectRolePane focuses or ensures a pane role via ws-ide-role pipe or pane-id fallback.
func SelectRolePane(sessionName, role string, ensureOnly bool) bool {
	if envpath.ResolveZellij() == "" {
		return false
	}
	spec := constants.CanonicalRole(role)
	verb := "focus"
	if ensureOnly {
		verb = "ensure"
	}
	if envpath.WasmBarDeployed() {
		if Pipe(sessionName, "ws-ide-role", verb+":"+spec.Pipe, 1500*time.Millisecond) {
			return true
		}
	}
	if os.Getenv("ZELLIJ") == "" || (sessionName != "" && !IsCurrentSession(sessionName)) {
		return false
	}
	targetID := GetRolePaneID(sessionName, spec.Internal)
	curID := NormalizePaneID(os.Getenv("ZELLIJ_PANE_ID"))
	if targetID != "" {
		if !ensureOnly && curID != "" && curID == targetID {
			_, _ = SessionAction(sessionName, 1500*time.Millisecond, "focus-last-pane")
		} else {
			_, _ = SessionAction(sessionName, 1500*time.Millisecond, "focus-pane-id", targetID)
		}
		return true
	}
	switch spec.Internal {
	case "ai":
		_, _ = SessionAction(sessionName, 1000*time.Millisecond, "move-focus", "up")
		_, _ = SessionAction(sessionName, 1000*time.Millisecond, "move-focus", "left")
	case "editor":
		_, _ = SessionAction(sessionName, 1000*time.Millisecond, "move-focus", "up")
		_, _ = SessionAction(sessionName, 1000*time.Millisecond, "move-focus", "right")
	case "term":
		_, _ = SessionAction(sessionName, 1000*time.Millisecond, "move-focus", "down")
	}
	return true
}

// AcquireExclusiveLock opens or creates path with shareMode=0 (exclusive Win32 lock).
func AcquireExclusiveLock(path string) (syscall.Handle, bool) {
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		return syscall.InvalidHandle, false
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return syscall.InvalidHandle, false
	}
	h, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, // exclusive
		nil,
		syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return syscall.InvalidHandle, false
	}
	return h, true
}

// IsFileLocked reports whether path currently exists and is exclusively locked by another process.
func IsFileLocked(path string) bool {
	if !envpath.IsFile(path) {
		return false
	}
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return true
	}
	_ = syscall.CloseHandle(h)
	return false
}

func dirOf(p string) string {
	idx := strings.LastIndexAny(p, `\/`)
	if idx <= 0 {
		return "."
	}
	return p[:idx]
}
