//go:build windows

package workspace

import (
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/zellij"
)

const (
	maxClipboardReadBytes = 16 * 1024 * 1024
	pasteChunkMaxBytes    = 12000
)

var (
	clipboardReadText      = tty.ReadClipboardText
	clipboardWriteText     = tty.WriteClipboardText
	clipboardHasImage      = tty.HasClipboardImage
	clipboardSessionAction = zellij.SessionAction
)

// ChunkUTF8 splits s into valid UTF-8 chunks of at most maxBytes bytes each.
func ChunkUTF8(s string, maxBytes int) []string {
	if s == "" {
		return nil
	}
	if maxBytes <= 0 || len(s) <= maxBytes {
		return []string{s}
	}
	var chunks []string
	for len(s) > 0 {
		if len(s) <= maxBytes {
			chunks = append(chunks, s)
			break
		}
		end := maxBytes
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		if end == 0 {
			_, size := utf8.DecodeRuneInString(s)
			end = size
		}
		chunks = append(chunks, s[:end])
		s = s[end:]
	}
	return chunks
}

// CopyClipboardFromReader writes up to 16 MiB from r to the Win32 clipboard.
func CopyClipboardFromReader(r io.Reader) int {
	if r == nil {
		return 0
	}
	data, err := io.ReadAll(io.LimitReader(r, maxClipboardReadBytes))
	if err != nil {
		return 1
	}
	if err := clipboardWriteText(string(data)); err != nil {
		return 1
	}
	return 0
}

// PasteClipboardToPane pastes sanitized clipboard text into a Zellij pane,
// optionally forwarding Alt+v when only an image is present on the clipboard.
func PasteClipboardToPane(args []string) int {
	paneID := ""
	sessArg := ""
	fallbackAltV := false
	var pos []string
	endFlags := false

	for i := 0; i < len(args); i++ {
		a := args[i]
		if !endFlags && a == "--" {
			endFlags = true
			continue
		}
		if !endFlags {
			switch {
			case a == "--pane-id" && i+1 < len(args):
				i++
				paneID = args[i]
				continue
			case strings.HasPrefix(a, "--pane-id="):
				paneID = a[len("--pane-id="):]
				continue
			case a == "--session" && i+1 < len(args):
				i++
				sessArg = args[i]
				continue
			case strings.HasPrefix(a, "--session="):
				sessArg = a[len("--session="):]
				continue
			case a == "--fallback-alt-v":
				fallbackAltV = true
				continue
			}
		}
		pos = append(pos, a)
	}
	if paneID == "" && len(pos) >= 1 {
		paneID = pos[0]
	}
	if sessArg == "" && len(pos) >= 2 {
		sessArg = pos[1]
	}

	sess := ""
	if sessArg != "" {
		sess = fleet.ResolveTargetSession(sessArg)
	}
	paneID = zellij.NormalizePaneID(paneID)

	raw, err := clipboardReadText()
	if err == nil {
		clean := tty.NormalizeClipboardPasteText(raw)
		if clean != "" {
			for _, chunk := range ChunkUTF8(clean, pasteChunkMaxBytes) {
				actionArgs := []string{"paste"}
				if paneID != "" {
					actionArgs = append(actionArgs, "--pane-id", paneID)
				}
				actionArgs = append(actionArgs, "--", chunk)
				_, _ = clipboardSessionAction(sess, 2500*time.Millisecond, actionArgs...)
			}
			return 0
		}
	}

	if fallbackAltV && clipboardHasImage() {
		actionArgs := []string{"send-keys"}
		if paneID != "" {
			actionArgs = append(actionArgs, "--pane-id", paneID)
		}
		actionArgs = append(actionArgs, "Alt v")
		_, _ = clipboardSessionAction(sess, 1500*time.Millisecond, actionArgs...)
	}
	return 0
}
