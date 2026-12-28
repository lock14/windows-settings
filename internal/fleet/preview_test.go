//go:build windows

package fleet

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWatchParentProcessDetectsExit(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/d", "/c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	dead, stop := watchParentProcess(cmd.Process.Pid)
	defer stop()
	if dead == nil {
		t.Fatal("expected non-nil dead channel for running process")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait helper process: %v", err)
	}
	select {
	case <-dead:
	case <-time.After(1 * time.Second):
		t.Fatal("expected watchParentProcess channel to close after process exit")
	}

	selfDead, selfStop := watchParentProcess(os.Getpid())
	if selfDead == nil {
		t.Fatal("expected non-nil dead channel for current process")
	}
	selfStop()
}

func TestRunSessionPreviewExitsOnParentDeath(t *testing.T) {
	parentDead := make(chan struct{})
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(parentDead)
	}()

	var buf bytes.Buffer
	start := time.Now()
	rc := runSessionPreviewLoop(
		"mock-session",
		true,
		0,
		200*time.Millisecond,
		true,
		parentDead,
		func(string) PreviewFrame {
			return PreviewFrame{State: "WORKING", Live: true, Text: "working frame"}
		},
		&buf,
	)
	elapsed := time.Since(start)
	if rc != 0 {
		t.Fatalf("expected rc=0, got %d", rc)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("expected preview loop to exit promptly on parent death, took %v", elapsed)
	}
	if buf.Len() == 0 {
		t.Fatal("expected at least one frame rendered before parent exit")
	}
}
