package theme

import (
	"strings"
	"testing"

	"github.com/lock14/windows-settings/internal/constants"
)

func TestDetectColorTier(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if got := DetectColorTier(); got != "nocolor" {
		t.Fatalf("NO_COLOR=1 -> %q, want nocolor", got)
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if got := DetectColorTier(); got != "mono" {
		t.Fatalf("TERM=dumb -> %q, want mono", got)
	}
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	if got := DetectColorTier(); got != "truecolor" {
		t.Fatalf("COLORTERM=truecolor -> %q, want truecolor", got)
	}
}

func TestHexToFGTiers(t *testing.T) {
	if got := HexToFG("#268BD2", "truecolor", "BLUE"); got != "\x1b[38;2;38;139;210m" {
		t.Fatalf("truecolor = %q", got)
	}
	if got := HexToFG("#268BD2", "256color", "BLUE"); !strings.HasPrefix(got, "\x1b[38;5;") {
		t.Fatalf("256color = %q", got)
	}
	if got := HexToFG("#268BD2", "16color", "BLUE"); got != "\x1b[34m" {
		t.Fatalf("16color = %q", got)
	}
	if got := HexToFG("#268BD2", "nocolor", "BLUE"); got != "" {
		t.Fatalf("nocolor = %q, want empty", got)
	}
}

func TestFormatFzfColorFlag(t *testing.T) {
	if got := FormatFzfColorFlag(constants.DefaultThemeHex, "nocolor"); got != "--no-color" {
		t.Fatalf("nocolor flag = %q", got)
	}
	tc := FormatFzfColorFlag(constants.DefaultThemeHex, "truecolor")
	if !strings.Contains(tc, "border:#586E75") {
		t.Fatalf("expected BASE01 border in %q", tc)
	}
}

func BenchmarkHexToFG(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = HexToFG("#2AA198", "truecolor", "CYAN")
		_ = HexToFG("#2AA198", "256color", "CYAN")
	}
}
