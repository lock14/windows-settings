//go:build windows

package zellij

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/shellutil"
)

// ModalSpec describes floating Zellij modal geometry and title.
type ModalSpec struct {
	Name   string
	Title  string
	X      string
	Y      string
	Width  string
	Height string
}

// GetModalSpec returns the canonical floating geometry for modalName.
func GetModalSpec(modalName string) (ModalSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(modalName)) {
	case "keys":
		return ModalSpec{Name: "keys", Title: "Keybindings", X: "5%", Y: "6%", Width: "90%", Height: "88%"}, true
	case "sessions":
		return ModalSpec{
			Name: "sessions", Title: "IDE Fleet Switcher",
			X: "5%", Y: "8%", Width: "90%", Height: "84%",
		}, true
	case "new":
		return ModalSpec{Name: "new", Title: "New Workspace", X: "15%", Y: "20%", Width: "70%", Height: "48%"}, true
	case "dir":
		return ModalSpec{Name: "dir", Title: "Open Directory", X: "6%", Y: "8%", Width: "88%", Height: "84%"}, true
	case "agent":
		return ModalSpec{Name: "agent", Title: "AI Agent", X: "22%", Y: "24%", Width: "56%", Height: "40%"}, true
	case "monitor":
		return ModalSpec{Name: "monitor", Title: "System Monitor", X: "5%", Y: "5%", Width: "90%", Height: "90%"}, true
	default:
		return ModalSpec{}, false
	}
}

func activeModalSession() string {
	raw := shellutil.FirstNonEmpty(
		strings.TrimSpace(os.Getenv("ZELLIJ_SESSION_NAME")),
		strings.TrimSpace(os.Getenv("IDE_SESSION")),
		"default",
	)
	return shellutil.SanitizeNameToken(raw)
}

func modalPaths(name, sess string) (lockFile, paneFile, jsonFile string) {
	dir := envpath.StateDir()
	return filepath.Join(dir, fmt.Sprintf("%s-%s.lock", name, sess)),
		filepath.Join(dir, fmt.Sprintf("%s-%s.pane", name, sess)),
		filepath.Join(dir, fmt.Sprintf("modal-%s-%s.json", name, sess))
}

// ToggleModal opens or closes a floating Zellij modal guarded by an exclusive lockfile.
func ToggleModal(modalName, ideExe string) int {
	spec, ok := GetModalSpec(modalName)
	if !ok {
		fmt.Fprintf(os.Stderr, "Error: Unknown modal '%s'.\n", modalName)
		return 1
	}
	zBin := envpath.ResolveZellij()
	if os.Getenv("ZELLIJ") == "" || zBin == "" {
		return 2 // caller should run inline fallback
	}

	sess := activeModalSession()
	lockFile, paneFile, _ := modalPaths(spec.Name, sess)

	if IsFileLocked(lockFile) {
		closed := false
		if rawPane, err := os.ReadFile(paneFile); err == nil {
			if pID := strings.TrimSpace(string(rawPane)); pID != "" {
				_, closed = SessionAction("", 1500*time.Millisecond, "close-pane", "--pane-id", pID)
			}
		}
		if !closed {
			for _, p := range ListPanes("", 1500*time.Millisecond) {
				if !p.IsPlugin && p.IsFloating && !p.Exited && p.Title == spec.Title {
					_, _ = SessionAction("", 1500*time.Millisecond, "close-pane", "--pane-id",
						"terminal_"+strconv.Itoa(p.ID))
					break
				}
			}
		}
		return 0
	}

	_ = os.Remove(lockFile)
	_ = os.Remove(paneFile)
	_ = os.MkdirAll(envpath.StateDir(), 0o755)

	ctx, cancel := context.WithTimeout(context.Background(), 2000*time.Millisecond)
	defer cancel()
	args := []string{
		"run", "--floating", "--pinned", "true", "--close-on-exit",
		"-x", spec.X, "-y", spec.Y,
		"--width", spec.Width, "--height", spec.Height,
		"--name", spec.Title,
		"--", ideExe, "_internal", "run-modal", spec.Name,
	}
	cmd := exec.CommandContext(ctx, zBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(append([]string(nil), os.Environ()...), "IDE_ORIGIN_SESSION="+sess)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return 1
	}
	if newPane := strings.TrimSpace(stdout.String()); newPane != "" {
		_ = envpath.WriteFileAtomic(paneFile, []byte(newPane+"\n"))
	}
	return 0
}

// RunModal holds the exclusive modal lockfile while executing runner.
func RunModal(modalName string, runner func() int) int {
	spec, ok := GetModalSpec(modalName)
	if !ok {
		return 1
	}
	sess := activeModalSession()
	lockFile, paneFile, jsonFile := modalPaths(spec.Name, sess)

	h, locked := AcquireExclusiveLock(lockFile)
	if !locked {
		return 0
	}
	_ = os.Setenv("IDE_MODAL_SIZED", "1")
	if spec.Name == "sessions" {
		_ = os.Setenv("IDE_SESSIONS_MODAL", "1")
	}
	meta, _ := json.Marshal(map[string]any{
		"pid":    os.Getpid(),
		"paneId": NormalizePaneID(os.Getenv("ZELLIJ_PANE_ID")),
	})
	_ = envpath.WriteFileAtomic(jsonFile, meta)
	defer func() {
		_ = syscall.CloseHandle(h)
		_ = os.Remove(lockFile)
		_ = os.Remove(paneFile)
		_ = os.Remove(jsonFile)
	}()
	return runner()
}
