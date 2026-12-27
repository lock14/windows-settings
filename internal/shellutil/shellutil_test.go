package shellutil

import "testing"

func TestSanitizeNameToken(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", "workspace"},
		{"my.project:v1 2", "my-project-v1-2"},
		{"--leading", "leading"},
		{"@@@", "workspace"},
	}
	for _, tc := range cases {
		if got := SanitizeNameToken(tc.in); got != tc.want {
			t.Fatalf("SanitizeNameToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizePasteTextNested(t *testing.T) {
	in := "hello \x1b[20\x1b[201~0~world\x9b201~!"
	want := "hello world!"
	if got := SanitizePasteText(in); got != want {
		t.Fatalf("SanitizePasteText = %q, want %q", got, want)
	}
}

func TestCleanLinkToken(t *testing.T) {
	cases := []struct{ in, want string }{
		{"(https://example.com/a_(b)).", "https://example.com/a_(b)"},
		{"`docs/guide.md`,", "docs/guide.md"},
		{"//pkg/foo/...", "//pkg/foo/..."},
		{"[setup.ps1:10]", "setup.ps1:10"},
	}
	for _, tc := range cases {
		if got := CleanLinkToken(tc.in); got != tc.want {
			t.Fatalf("CleanLinkToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSanitizeHTTPURL(t *testing.T) {
	if got := SanitizeHTTPURL(" https://github.com/org/repo/pull/1 "); got != "https://github.com/org/repo/pull/1" {
		t.Fatalf("unexpected url: %q", got)
	}
	if got := SanitizeHTTPURL("javascript:alert(1)"); got != "" {
		t.Fatalf("expected empty for unsafe scheme, got %q", got)
	}
}
