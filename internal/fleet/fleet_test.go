//go:build windows

package fleet

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestHookEventFilteringAndQuota(t *testing.T) {
	child := ParseHookEvent(`{"parentConversationId":"p1","message":"child"}`, nil)
	if !child.IsChild {
		t.Fatal("expected parentConversationId to mark IsChild")
	}
	battle := ParseHookEvent(`{"isBattleMode":true,"message":"battle"}`, nil)
	if !battle.IsChild {
		t.Fatal("expected isBattleMode to mark IsChild")
	}
	partial := ParseHookEvent(`{"fullyIdle":false}`, nil)
	if !partial.HasFullyIdle || partial.FullyIdle {
		t.Fatalf("expected HasFullyIdle=true, FullyIdle=false, got %#v", partial)
	}
	quota := ParseHookEvent(`{"terminationReason":"ERROR","error":"RESOURCE_EXHAUSTED: 429 rate limit"}`, nil)
	if !quota.IsQuotaError {
		t.Fatal("expected RESOURCE_EXHAUSTED to set IsQuotaError")
	}
	if !IsQuotaError("HTTP 429 quota exceeded") || IsQuotaError("line 429 in file.go") {
		t.Fatal("IsQuotaError misclassification")
	}
}

func TestListJSON19KeyContract(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	sess := "unit-fleet-json"
	rec := NewSessionRecord(sess)
	rec.Root = home
	rec.Workdir = home
	rec.AICLI = "claude"
	rec.AgentState = "quota"
	rec.AgentMessage = "Rate limit hit"
	if err := SaveSessionState(rec); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filepath.Join(home, ".cache", "windows-settings", "ide", sess+".json"))

	var buf bytes.Buffer
	if rc := PrintList(&buf, false, true, false); rc != 0 {
		t.Fatalf("PrintList returned %d", rc)
	}
	var items []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &items); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	if len(items) == 0 {
		t.Fatal("expected at least 1 session in JSON output")
	}
	required := []string{
		"session", "agent", "state", "state_label", "state_ts", "needs_attention", "attention_ts",
		"message", "workdir", "git_branch", "git_dirty", "git_detail", "git_pr_url",
		"worktree_root", "worktree_peers", "active_role", "attached", "is_current", "quit_error",
	}
	for _, k := range required {
		if _, ok := items[0][k]; !ok {
			t.Fatalf("missing required JSON key %q", k)
		}
	}
}
