package keys

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderLinesContainsWave1Bindings(t *testing.T) {
	wide := strings.Join(RenderLines(120, 36, true), "\n")
	tokens := []string{"Alt+w", "Alt+Shift+W", "Alt+Shift+M", "Alt+Shift+Arrows", "Alt+g", "Alt+n", "Alt+o"}
	for _, token := range tokens {
		if !strings.Contains(wide, token) {
			t.Fatalf("wide cheatsheet missing %q", token)
		}
	}
	compact := strings.Join(RenderLines(80, 24, false), "\n")
	if !strings.Contains(compact, "Alt+w") || !strings.Contains(compact, "Alt+Shift+W") {
		t.Fatalf("compact cheatsheet missing de-conflicted bindings")
	}
}

func TestWriteKeysCache(t *testing.T) {
	dir := t.TempDir()
	if err := WriteKeysCache(dir); err != nil {
		t.Fatalf("WriteKeysCache failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "keys-cheatsheet.ans"))
	if err != nil || len(data) < 4 || data[0] != 0xFF || data[1] != 0xFE {
		t.Fatalf("expected UTF-16LE BOM in keys-cheatsheet.ans, err=%v len=%d", err, len(data))
	}
	if _, err := os.Stat(filepath.Join(dir, "osc-agy-done.bin")); err != nil {
		t.Fatalf("expected osc-agy-done.bin: %v", err)
	}
}
