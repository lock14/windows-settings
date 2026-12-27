package ansi

import (
	"strings"
	"testing"
)

func TestVisibleWidthAndTruncVisible(t *testing.T) {
	colored := "\x1b[38;2;38;139;210mhello\x1b[0m"
	if got := VisibleWidth(colored); got != 5 {
		t.Fatalf("VisibleWidth(%q) = %d, want 5", colored, got)
	}
	if got := VisibleWidth(" ws"); got != 4 {
		t.Fatalf("VisibleWidth Nerd Font = %d, want 4", got)
	}
	if got := VisibleWidth("日本語"); got != 6 {
		t.Fatalf("VisibleWidth CJK = %d, want 6", got)
	}
	trunc := TruncVisible("\x1b[32mabcdefghij\x1b[0m", 6, "…")
	if VisibleWidth(trunc) != 6 || !strings.HasSuffix(trunc, "…") || !strings.HasPrefix(trunc, "\x1b[32m") {
		t.Fatalf("TruncVisible = %q, unexpected width or escapes", trunc)
	}
}

func TestSanitizeAgentMsg(t *testing.T) {
	raw := "\x1b[31mError:\x1b[0m\t line1\nline2\x1b]7501;state=done\x07"
	got := SanitizeAgentMsg(raw, 40)
	if got != "Error: line1 line2" {
		t.Fatalf("SanitizeAgentMsg = %q, want %q", got, "Error: line1 line2")
	}
	long := strings.Repeat("a", 20)
	if tr := SanitizeAgentMsg(long, 10); len([]rune(tr)) != 10 || !strings.HasSuffix(tr, "…") {
		t.Fatalf("SanitizeAgentMsg truncation = %q", tr)
	}
}

func TestSGRCarryAndSelectPreviewTail(t *testing.T) {
	lines := []string{
		"\x1b[1;38;2;255;0;0mHeader",
		"Body 1",
		"Body 2",
	}
	tail := SelectPreviewTail(lines, 2, 40)
	if len(tail) != 2 {
		t.Fatalf("SelectPreviewTail len = %d, want 2", len(tail))
	}
	if !strings.HasPrefix(tail[0], "\x1b[1;38;2;255;0;0mBody 1") {
		t.Fatalf("expected carried SGR prefix, got %q", tail[0])
	}
}

func TestUseNerdFontsAndReduceMotion(t *testing.T) {
	t.Setenv("IDE_NERD_FONTS", "0")
	if UseNerdFonts() {
		t.Fatal("expected UseNerdFonts() == false when IDE_NERD_FONTS=0")
	}
	t.Setenv("IDE_NERD_FONTS", "")
	t.Setenv("IDE_ASCII", "1")
	if UseNerdFonts() {
		t.Fatal("expected UseNerdFonts() == false when IDE_ASCII=1")
	}
	t.Setenv("NO_MOTION", "1")
	if !ReduceMotion() {
		t.Fatal("expected ReduceMotion() == true when NO_MOTION=1")
	}
}

func BenchmarkVisibleWidth(b *testing.B) {
	s := "\x1b[38;2;42;161;152m session-alpha\x1b[0m  \x1b[38;2;133;153;0mmain@168*\x1b[0m"
	for i := 0; i < b.N; i++ {
		_ = VisibleWidth(s)
	}
}

func BenchmarkTruncVisible(b *testing.B) {
	s := "\x1b[38;2;131;148;150m~/windows-settings/internal/nvimrpc/pipe_windows.go\x1b[0m"
	for i := 0; i < b.N; i++ {
		_ = TruncVisible(s, 32, "…")
	}
}
