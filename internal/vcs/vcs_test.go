package vcs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildForgePRURL(t *testing.T) {
	cases := []struct {
		remote, num, hint, want string
	}{
		{"git@github.com:org/repo.git", "42", "", "https://github.com/org/repo/pull/42"},
		{"git@gitlab.com:grp/proj.git", "7", "", "https://gitlab.com/grp/proj/-/merge_requests/7"},
		{"git@bitbucket.org:team/app.git", "12", "", "https://bitbucket.org/team/app/pull-requests/12"},
		{"https://codeberg.org/me/tool.git", "9", "", "https://codeberg.org/me/tool/pulls/9"},
		{"ssh://git@stash.example.com:7999/scm/core/api.git", "5", "bitbucket-server",
			"https://stash.example.com/projects/CORE/repos/api/pull-requests/5"},
	}
	for _, tc := range cases {
		if got := BuildForgePRURL(tc.remote, tc.num, tc.hint); got != tc.want {
			t.Fatalf("BuildForgePRURL(%q, %q, %q) = %q, want %q", tc.remote, tc.num, tc.hint, got, tc.want)
		}
	}
}

func TestSHA256CacheAndMarkStale(t *testing.T) {
	repo := t.TempDir()
	cacheDir := t.TempDir()
	t.Setenv("GIT_PR_CACHE_DIR", cacheDir)

	gitDir := filepath.Join(repo, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/feat/test\n"), 0o644)
	_ = os.WriteFile(filepath.Join(gitDir, "config"),
		[]byte("[remote \"origin\"]\n\turl = git@github.com:org/repo.git\n"), 0o644)

	sf := SHA256PRCachePath(repo, "feat/test")
	lf := sf[:len(sf)-len(".state")] + ".lock"
	_ = os.WriteFile(sf, []byte("@99\nhttps://github.com/org/repo/pull/99\n"), 0o644)
	_ = os.WriteFile(lf, []byte{}, 0o644)

	num, url := ResolveGitPRBadge("feat/test", "", gitDir, gitDir, repo)
	if num != "99" || url != "https://github.com/org/repo/pull/99" {
		t.Fatalf("ResolveGitPRBadge = (%q, %q)", num, url)
	}

	if !MarkGitPRCacheStale(repo) {
		t.Fatal("expected MarkGitPRCacheStale to return true")
	}
	if _, err := os.Stat(lf); !os.IsNotExist(err) {
		t.Fatal("expected lock file to be deleted")
	}
	st, err := os.Stat(sf)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(st.ModTime()) < time.Minute {
		t.Fatalf("expected stale mtime, got %v", st.ModTime())
	}
}

func BenchmarkBuildForgePRURL(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_ = BuildForgePRURL("git@github.com:lock14/windows-settings.git", "168", "")
	}
}
