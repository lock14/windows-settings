//go:build windows

package tty

import "testing"

func TestTerminalSizeBounds(t *testing.T) {
	t.Setenv("COLUMNS", "96")
	t.Setenv("LINES", "28")
	c, r := TerminalSize()
	if c != 96 || r != 28 {
		t.Fatalf("TerminalSize() = (%d, %d), want (96, 28)", c, r)
	}
}

func TestStdinFileTypeDoesNotPanic(_ *testing.T) {
	_ = StdinFileType()
	_ = IsCharTTY(nil)
}
