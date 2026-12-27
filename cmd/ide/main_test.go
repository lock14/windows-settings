//go:build windows

package main

import "testing"

func TestCanonicalSubcommandAliases(t *testing.T) {
	if got := canonicalSubcommand("-s"); got != "switch" {
		t.Fatalf("-s -> %q", got)
	}
	if got := canonicalSubcommand("-n"); got != "new" {
		t.Fatalf("-n -> %q", got)
	}
	if got := canonicalSubcommand("open-dir"); got != "dir" {
		t.Fatalf("open-dir -> %q", got)
	}
}

func TestHelpAndVCSPRURL(t *testing.T) {
	if rc := printHelp("vcs"); rc != 0 {
		t.Fatalf("printHelp(vcs) = %d", rc)
	}
	if rc := runVCS([]string{"pr-url", "git@github.com:org/repo.git", "12"}); rc != 0 {
		t.Fatalf("runVCS pr-url = %d", rc)
	}
}

func TestDumpKeymapJSON(t *testing.T) {
	if rc := dumpKeymapJSON(); rc != 0 {
		t.Fatalf("dumpKeymapJSON = %d", rc)
	}
}
