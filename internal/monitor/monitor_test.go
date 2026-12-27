//go:build windows

package monitor

import (
	"strings"
	"testing"
)

func TestRenderFrameContainsSections(t *testing.T) {
	t.Setenv("IDE_FORCE_BUILTIN_MONITOR", "1")
	if got := ResolveMonitorExe(); got != "" {
		t.Fatalf("expected empty ResolveMonitorExe when forced builtin, got %q", got)
	}
	out := strings.Join(RenderFrame(25.0), "\n")
	for _, want := range []string{"System Monitor", "CPU", "MEM", "DISK", "PID", "PROCESS"} {
		if !strings.Contains(out, want) {
			t.Fatalf("RenderFrame missing %q", want)
		}
	}
}
