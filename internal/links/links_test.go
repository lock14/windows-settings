//go:build windows

package links

import "testing"

func TestSplitLinkTarget(t *testing.T) {
	t1 := SplitLinkTarget("docs/ide-architecture.md#links-and-hooks", "")
	if t1.Path != "docs/ide-architecture.md" || t1.Anchor != "links-and-hooks" || t1.Line != 0 {
		t.Fatalf("unexpected anchor target: %#v", t1)
	}
	t2 := SplitLinkTarget("setup.ps1:15:3", "")
	if t2.Path != "setup.ps1" || t2.Line != 15 {
		t.Fatalf("unexpected colon target: %#v", t2)
	}
	t3 := SplitLinkTarget("file:///C:/tmp/demo.go#L42", "")
	if t3.Path != "C:/tmp/demo.go" || t3.Line != 42 {
		t.Fatalf("unexpected file:// target: %#v", t3)
	}
}
