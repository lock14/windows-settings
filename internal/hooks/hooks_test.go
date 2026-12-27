package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguredWorkspaceRootsSplitsOnSemicolon(t *testing.T) {
	d1 := t.TempDir()
	d2 := t.TempDir()
	t.Setenv("IDE_WORKSPACE_DIRS", d1+";"+d2)
	t.Setenv("IDE_LINK_RULES", filepath.Join(t.TempDir(), "nonexistent.ps1"))
	info := ConfiguredWorkspaceRoots(false)
	if len(info.Roots) != 2 {
		t.Fatalf("expected 2 roots, got %d (%v)", len(info.Roots), info.Roots)
	}
}

func TestCreateWorkspaceDirectoryDryRunAndTraversal(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("IDE_WORKSPACE_PARENT", parent)
	t.Setenv("IDE_LINK_RULES", filepath.Join(t.TempDir(), "missing.ps1"))

	got, err := CreateWorkspaceDirectory("demo-app", false, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(parent, "demo-app")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := CreateWorkspaceDirectory("../escape", false, true); err == nil {
		t.Fatal("expected traversal error for ../escape")
	}
}

func TestNewWorkspaceHookIntegration(t *testing.T) {
	sandbox := t.TempDir()
	linksFile := filepath.Join(sandbox, "links.ps1")
	content := "function Get-IdeSessionName([string]$Dir) { Write-Output ('custom-' + (Split-Path -Leaf $Dir)) }\n"
	if err := os.WriteFile(linksFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IDE_LINK_RULES", linksFile)
	if !HasHook("Get-IdeSessionName") {
		t.Fatal("expected HasHook(Get-IdeSessionName) to return true")
	}
	if got := GetSessionName(filepath.Join(sandbox, "alpha")); got != "custom-alpha" {
		t.Fatalf("GetSessionName = %q, want custom-alpha", got)
	}
}
