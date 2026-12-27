//go:build windows

package launcher

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderDirPreview(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	if rc := RenderDirPreview(dir, "", &buf); rc != 0 {
		t.Fatalf("RenderDirPreview returned %d", rc)
	}
	if !strings.Contains(buf.String(), "Contents") {
		t.Fatalf("expected Contents section in preview:\n%s", buf.String())
	}
}

func TestRunNewScriptedInputDryRun(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("IDE_WORKSPACE_PARENT", parent)
	t.Setenv("WS_IDE_NEW_INPUT", "demo-ws\r")
	var out, errBuf bytes.Buffer
	rc := RunNew(NewCardOpts{
		Layout:           "3pane",
		RequestedAI:      "agy",
		RequestedBackend: "zellij",
		DryRun:           true,
	}, &out, &errBuf)
	if rc != 0 || !strings.Contains(out.String(), "demo-ws") {
		t.Fatalf("RunNew scripted failed (%d): out=%s err=%s", rc, out.String(), errBuf.String())
	}
}
