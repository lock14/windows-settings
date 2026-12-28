//go:build windows

package tty

import (
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/lock14/windows-settings/internal/shellutil"
)

const (
	cfBitmap          = 2
	cfDib             = 8
	cfUnicodeText     = 13
	cfDibV5           = 17
	gmemMoveable      = 0x0002
	maxClipboardBytes = 16 * 1024 * 1024
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")

	ntdll             = syscall.NewLazyDLL("ntdll.dll")
	procRtlMoveMemory = ntdll.NewProc("RtlMoveMemory")

	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalSize   = kernel32.NewProc("GlobalSize")
)

func openClipboardWithRetry() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

// ReadClipboardText reads CF_UNICODETEXT from the Win32 clipboard, returning "" if unavailable.
func ReadClipboardText() (string, error) {
	if avail, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText); avail == 0 {
		return "", nil
	}
	if !openClipboardWithRetry() {
		return "", syscall.EBUSY
	}
	defer func() {
		_, _, _ = procCloseClipboard.Call()
	}()

	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	sz, _, _ := procGlobalSize.Call(h)
	if sz < 2 {
		return "", nil
	}
	if sz > maxClipboardBytes {
		sz = maxClipboardBytes
	}
	nUnits := int(sz / 2)
	src, _, _ := procGlobalLock.Call(h)
	if src == 0 {
		return "", syscall.EINVAL
	}
	defer func() {
		_, _, _ = procGlobalUnlock.Call(h)
	}()

	buf := make([]uint16, nUnits)
	_, _, _ = procRtlMoveMemory.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		src,
		uintptr(nUnits*2),
	)
	return syscall.UTF16ToString(buf), nil
}

// WriteClipboardText writes text to the Win32 clipboard as CF_UNICODETEXT.
func WriteClipboardText(text string) error {
	u16 := append(utf16.Encode([]rune(text)), 0)
	nBytes := uintptr(len(u16) * 2)
	if nBytes > maxClipboardBytes {
		return syscall.EFBIG
	}
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, nBytes)
	if hMem == 0 {
		return syscall.ENOMEM
	}
	dst, _, _ := procGlobalLock.Call(hMem)
	if dst == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return syscall.EINVAL
	}
	_, _, _ = procRtlMoveMemory.Call(
		dst,
		uintptr(unsafe.Pointer(&u16[0])),
		nBytes,
	)
	_, _, _ = procGlobalUnlock.Call(hMem)

	if !openClipboardWithRetry() {
		_, _, _ = procGlobalFree.Call(hMem)
		return syscall.EBUSY
	}
	defer func() {
		_, _, _ = procCloseClipboard.Call()
	}()

	_, _, _ = procEmptyClipboard.Call()
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return syscall.EINVAL
	}
	return nil
}

// HasClipboardImage reports whether the Win32 clipboard contains an image bitmap or DIB.
func HasClipboardImage() bool {
	for _, fmtID := range []uintptr{cfDib, cfDibV5, cfBitmap} {
		if r, _, _ := procIsClipboardFormatAvailable.Call(fmtID); r != 0 {
			return true
		}
	}
	return false
}

// NormalizeClipboardPasteText normalizes CRLF to LF and strips bracketed-paste sentinel escapes.
func NormalizeClipboardPasteText(raw string) string {
	return shellutil.SanitizePasteText(strings.ReplaceAll(raw, "\r\n", "\n"))
}
