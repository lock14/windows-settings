package keymap

import (
	"strings"
	"testing"
)

func TestSwitcherAbortKeyAndFooters(t *testing.T) {
	if SwitcherAbortKey != "alt-w" {
		t.Fatalf("SwitcherAbortKey = %q, want alt-w", SwitcherAbortKey)
	}
	wide := FormatSessionsFooter(120)
	if !strings.Contains(wide, "Enter: switch") || !strings.Contains(wide, "Alt+w: close") {
		t.Fatalf("unexpected wide footer: %q", wide)
	}
	narrow := FormatSessionsFooter(40)
	if narrow == "" {
		t.Fatal("expected non-empty narrow footer")
	}
}

func TestDumpPayload(t *testing.T) {
	p := DumpPayload()
	for _, k := range []string{"usage_text", "topbar_role_specs", "sessions_expect", "actions", "footers"} {
		if _, ok := p[k]; !ok {
			t.Fatalf("DumpPayload missing key %q", k)
		}
	}
}
