//go:build windows

package workspace

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestChunkUTF8(t *testing.T) {
	if got := ChunkUTF8("", 10); got != nil {
		t.Fatalf("ChunkUTF8 empty = %v, want nil", got)
	}
	// Multi-byte emoji (4 bytes each): maxBytes=6 must split on rune boundaries (1 rune per chunk).
	src := "😀😁😂"
	chunks := ChunkUTF8(src, 6)
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks (%q), want 3", len(chunks), chunks)
	}
	if strings.Join(chunks, "") != src {
		t.Fatalf("reassembled = %q, want %q", strings.Join(chunks, ""), src)
	}
	// CJK (3 bytes each): maxBytes=6 packs 2 runes per chunk.
	cjk := "日本語テスト"
	cjkChunks := ChunkUTF8(cjk, 6)
	if len(cjkChunks) != 3 || strings.Join(cjkChunks, "") != cjk {
		t.Fatalf("cjkChunks = %q, want 3 chunks joining to %q", cjkChunks, cjk)
	}
}

func TestPasteClipboardToPane(t *testing.T) {
	origRead := clipboardReadText
	origWrite := clipboardWriteText
	origImg := clipboardHasImage
	origAct := clipboardSessionAction
	t.Cleanup(func() {
		clipboardReadText = origRead
		clipboardWriteText = origWrite
		clipboardHasImage = origImg
		clipboardSessionAction = origAct
	})

	type actionCall struct {
		sess string
		args []string
	}
	var calls []actionCall
	clipboardSessionAction = func(sess string, _ time.Duration, args ...string) (string, bool) {
		copied := append([]string(nil), args...)
		calls = append(calls, actionCall{sess: sess, args: copied})
		return "", true
	}

	t.Run("sanitized text paste", func(t *testing.T) {
		calls = nil
		clipboardReadText = func() (string, error) {
			return "\x1b[200~hello\r\nworld\x1b[201~", nil
		}
		clipboardHasImage = func() bool { return false }

		rc := PasteClipboardToPane([]string{"--pane-id", "terminal_2"})
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
		want := []actionCall{{sess: "", args: []string{"paste", "--pane-id", "terminal_2", "--", "hello\nworld"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %#v, want %#v", calls, want)
		}
	})

	t.Run("large text splits into multiple paste calls", func(t *testing.T) {
		calls = nil
		big := strings.Repeat("a", pasteChunkMaxBytes+500)
		clipboardReadText = func() (string, error) { return big, nil }
		clipboardHasImage = func() bool { return false }

		rc := PasteClipboardToPane([]string{"--pane-id", "3"})
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
		if len(calls) != 2 {
			t.Fatalf("got %d calls, want 2", len(calls))
		}
		if got := calls[0].args[len(calls[0].args)-1] + calls[1].args[len(calls[1].args)-1]; got != big {
			t.Fatalf("reassembled len = %d, want %d", len(got), len(big))
		}
	})

	t.Run("empty text with image and fallback forwards Alt v", func(t *testing.T) {
		calls = nil
		clipboardReadText = func() (string, error) { return "", nil }
		clipboardHasImage = func() bool { return true }

		rc := PasteClipboardToPane([]string{"--pane-id", "terminal_0", "--fallback-alt-v"})
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
		want := []actionCall{{sess: "", args: []string{"send-keys", "--pane-id", "terminal_0", "Alt v"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("calls = %#v, want %#v", calls, want)
		}
	})

	t.Run("empty text with image without fallback is a no-op", func(t *testing.T) {
		calls = nil
		clipboardReadText = func() (string, error) { return "", nil }
		clipboardHasImage = func() bool { return true }

		rc := PasteClipboardToPane([]string{"--pane-id", "terminal_0"})
		if rc != 0 {
			t.Fatalf("rc = %d, want 0", rc)
		}
		if len(calls) != 0 {
			t.Fatalf("expected 0 calls, got %#v", calls)
		}
	})
}

func TestCopyClipboardFromReader(t *testing.T) {
	origWrite := clipboardWriteText
	t.Cleanup(func() { clipboardWriteText = origWrite })

	var captured string
	clipboardWriteText = func(s string) error {
		captured = s
		return nil
	}
	if rc := CopyClipboardFromReader(strings.NewReader("copied text")); rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if captured != "copied text" {
		t.Fatalf("captured = %q, want %q", captured, "copied text")
	}
	if rc := CopyClipboardFromReader(nil); rc != 0 {
		t.Fatalf("nil reader rc = %d, want 0", rc)
	}
}
