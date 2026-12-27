//go:build windows

package workspace

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormatRelativeFileRef(t *testing.T) {
	base := t.TempDir()
	got := FormatRelativeFileRef(base+`\internal\ansi\ansi.go:12`, base)
	if got != "@internal/ansi/ansi.go#L12 " {
		t.Fatalf("FormatRelativeFileRef = %q, want %q", got, "@internal/ansi/ansi.go#L12 ")
	}
}

func TestLaunchWorkspaceDryRunZellijAndWT(t *testing.T) {
	dir := t.TempDir()
	var out, errBuf bytes.Buffer
	rc := LaunchWorkspace(LaunchConfig{
		TargetDirArg:     dir,
		Layout:           "2pane",
		RequestedBackend: "zellij",
		RequestedAI:      "claude",
		AIFromFlag:       true,
		Detach:           true,
		DryRun:           true,
	}, &out, &errBuf)
	if rc != 0 {
		t.Fatalf("dry-run zellij failed (%d): %s", rc, errBuf.String())
	}
	s := out.String()
	for _, want := range []string{
		"IDE Session :", "Backend     : zellij", "Layout      : 2pane", "--create-background",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in output:\n%s", want, s)
		}
	}

	out.Reset()
	rc = LaunchWorkspace(LaunchConfig{
		TargetDirArg:     dir,
		Layout:           "3pane",
		RequestedBackend: "wt",
		DryRun:           true,
	}, &out, &errBuf)
	if rc != 0 || !strings.Contains(out.String(), "Backend     : wt") {
		t.Fatalf("dry-run wt failed (%d): %s %s", rc, out.String(), errBuf.String())
	}
}
