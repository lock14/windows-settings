package envpath

import (
	"path/filepath"
	"testing"
)

func TestShortenHome(t *testing.T) {
	home := UserHomeDir()
	if home == "" {
		t.Skip("USERPROFILE/HOME not set")
	}
	if got := ShortenHome(home); got != "~" {
		t.Fatalf("ShortenHome(home) = %q, want ~", got)
	}
	sub := filepath.Join(home, "projects", "demo")
	if got := ShortenHome(sub); got != `~\projects\demo` {
		t.Fatalf("ShortenHome(%q) = %q, want %q", sub, got, `~\projects\demo`)
	}
}

func TestExpandUser(t *testing.T) {
	home := UserHomeDir()
	if got := ExpandUser("~"); got != filepath.Clean(home) {
		t.Fatalf("ExpandUser(~) = %q, want %q", got, home)
	}
	want := filepath.Join(home, "docs", "a.md")
	if got := ExpandUser("~/docs/a.md"); got != want {
		t.Fatalf("ExpandUser(~/docs/a.md) = %q, want %q", got, want)
	}
}

func TestValidateAICLIName(t *testing.T) {
	if got := ValidateAICLIName("openai", true); got != "codex" {
		t.Fatalf("ValidateAICLIName(openai) = %q, want codex", got)
	}
	if got := ValidateAICLIName("nonexistent-ai-cli-xyz", true); got != "" {
		t.Fatalf("expected empty for invalid --agent flag, got %q", got)
	}
	if got := ValidateAICLIName("shell", false); got != "shell" {
		t.Fatalf("ValidateAICLIName(shell, false) = %q, want shell", got)
	}
}
