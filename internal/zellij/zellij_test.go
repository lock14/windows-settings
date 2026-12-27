//go:build windows

package zellij

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestNormalizePaneIDAndModalSpecs(t *testing.T) {
	if got := NormalizePaneID("7"); got != "terminal_7" {
		t.Fatalf("NormalizePaneID(7) = %q, want terminal_7", got)
	}
	if got := NormalizePaneID("terminal_12"); got != "terminal_12" {
		t.Fatalf("NormalizePaneID(terminal_12) = %q", got)
	}
	spec, ok := GetModalSpec("sessions")
	if !ok || spec.Title != "IDE Fleet Switcher" {
		t.Fatalf("unexpected modal spec: %#v ok=%v", spec, ok)
	}
}

func TestExclusiveLockPreventsRecursion(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "sessions-test.lock")
	h, ok := AcquireExclusiveLock(lockPath)
	if !ok {
		t.Fatal("failed to acquire initial lock")
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	if !IsFileLocked(lockPath) {
		t.Fatal("expected IsFileLocked to return true while handle is held")
	}
}
