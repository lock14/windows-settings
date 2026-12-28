package nvimrpc

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestMsgPackRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	encodeValue(&buf, []any{0, 1, "nvim_exec_lua", []any{"return 42", []any{"a", true, nil, -7}}})
	got, nextPos, err := Decode(buf.Bytes(), 0)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if nextPos != buf.Len() {
		t.Fatalf("nextPos = %d, want %d", nextPos, buf.Len())
	}
	arr, ok := got.([]any)
	if !ok || len(arr) != 4 || arr[2] != "nvim_exec_lua" {
		t.Fatalf("unexpected decoded frame: %#v", got)
	}
}

func TestMsgPackDepthLimit(t *testing.T) {
	deep := make([]byte, 40)
	for i := range deep {
		deep[i] = 0x91 // 1-element array nested recursively
	}
	if _, _, err := Decode(deep, 0); err == nil {
		t.Fatal("expected depth limit error")
	}
}

func TestParseEditorCLIArgs(t *testing.T) {
	base := t.TempDir()
	b := ParseEditorCLIArgs([]string{"+42", "+/search", "-c", "set wrap", "--", "-dash.txt", "sample.go:18:4"}, base)
	if !b.CanRouteRPC || b.GlobalLine != 42 || len(b.ExCmds) != 2 || len(b.FileTargets) != 2 {
		t.Fatalf("unexpected batch: %#v", b)
	}
	if !strings.HasSuffix(b.FileTargets[0].Path, filepath.Join("", "-dash.txt")) {
		t.Fatalf("unexpected first file: %q", b.FileTargets[0].Path)
	}
	if b.FileTargets[1].Line != 18 {
		t.Fatalf("expected line 18, got %d", b.FileTargets[1].Line)
	}
	if bad := ParseEditorCLIArgs([]string{"--headless", "foo.go"}, base); bad.CanRouteRPC {
		t.Fatal("expected --headless to disable RPC routing")
	}
}

func TestMarshalEditorBatchPayloadNonNullSlices(t *testing.T) {
	raw, err := marshalEditorBatchPayload(`C:\repo`, false, EditorBatch{
		CanRouteRPC: true,
		FileTargets: []FileTarget{{Path: `C:\repo\README.md`, Line: 1}},
		ExCmds:      nil,
	}, "#intro")
	if err != nil {
		t.Fatalf("marshalEditorBatchPayload error: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, `"cmds":[]`) {
		t.Fatalf("expected empty cmds array in JSON, got %s", s)
	}
	if strings.Contains(s, `"cmds":null`) || strings.Contains(s, `"files":null`) {
		t.Fatalf("unexpected null array in JSON: %s", s)
	}
	if !strings.Contains(batchOpenLua, `type(p.cmds) == "table"`) ||
		!strings.Contains(batchOpenLua, `type(p.files) == "table"`) {
		t.Fatal("batchOpenLua must guard p.cmds and p.files against vim.NIL")
	}
}

func BenchmarkMsgPackDecode(b *testing.B) {
	var buf bytes.Buffer
	encodeValue(&buf, []any{1, 1, nil, map[string]any{"ok": true, "line": 42, "buf": "main.go"}})
	data := buf.Bytes()
	for i := 0; i < b.N; i++ {
		_, _, _ = Decode(data, 0)
	}
}
