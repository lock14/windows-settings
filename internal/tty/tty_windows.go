//go:build windows

// Package tty provides zero-dependency Win32 console detection, terminal sizing,
// raw keyboard input decoding, and OSC 7501 emission via kernel32.dll.
package tty

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Win32 GetFileType return values.
const (
	FileTypeUnknown uint32 = 0x0000
	FileTypeDisk    uint32 = 0x0001
	FileTypeChar    uint32 = 0x0002
	FileTypePipe    uint32 = 0x0003
)

const (
	enableProcessedInput                   = 0x0001
	enableLineInput                        = 0x0002
	enableEchoInput                        = 0x0004
	enableWindowInput                      = 0x0008
	enableVirtualTerminalInput             = 0x0200
	enableVirtualTerminalProcessing        = 0x0004
	keyEventType                    uint16 = 0x0001
	windowBufferSizeEventType       uint16 = 0x0004

	leftAltPressed   = 0x0002
	rightAltPressed  = 0x0001
	leftCtrlPressed  = 0x0008
	rightCtrlPressed = 0x0004
	shiftPressed     = 0x0010

	vkBack   = 0x08
	vkTab    = 0x09
	vkReturn = 0x0D
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkEnd    = 0x23
	vkHome   = 0x24
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
	vkDelete = 0x2E
	vkF1     = 0x70
	vkF5     = 0x74
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetFileType                = kernel32.NewProc("GetFileType")
	procGetConsoleScreenBufferInfo = kernel32.NewProc("GetConsoleScreenBufferInfo")
	procSetConsoleMode             = kernel32.NewProc("SetConsoleMode")
	procReadConsoleInputW          = kernel32.NewProc("ReadConsoleInputW")
	procPeekConsoleInputW          = kernel32.NewProc("PeekConsoleInputW")
	procWaitForSingleObject        = kernel32.NewProc("WaitForSingleObject")
	procSetConsoleTitleW           = kernel32.NewProc("SetConsoleTitleW")
)

type coord struct {
	x int16
	y int16
}

type smallRect struct {
	left   int16
	top    int16
	right  int16
	bottom int16
}

type consoleScreenBufferInfo struct {
	size              coord
	cursorPosition    coord
	attributes        uint16
	window            smallRect
	maximumWindowSize coord
}

// inputRecord matches Win32 INPUT_RECORD (20 bytes on x86/x64).
type inputRecord struct {
	eventType uint16
	reserved  uint16
	event     [16]byte
}

// keyEventRecord matches Win32 KEY_EVENT_RECORD layout.
type keyEventRecord struct {
	keyDown         int32
	repeatCount     uint16
	virtualKeyCode  uint16
	virtualScanCode uint16
	unicodeChar     uint16
	controlKeyState uint32
}

// KeyEvent represents a normalized key press or terminal resize event.
type KeyEvent struct {
	// Kind is char, enter, esc, tab, backspace, delete, arrows, home, end, f1, f5, resize, or eof.
	Kind  string
	Rune  rune
	Alt   bool
	Ctrl  bool
	Shift bool
}

// IsCharTTY reports whether f is attached to a Windows console character device.
func IsCharTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	var mode uint32
	err := syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode)
	return err == nil
}

// IsStdioTTY reports whether both stdin and stdout are attached to consoles.
func IsStdioTTY() bool {
	return IsCharTTY(os.Stdin) && IsCharTTY(os.Stdout)
}

// StdinFileType returns the Win32 GetFileType classification for os.Stdin.
func StdinFileType() uint32 {
	r, _, _ := procGetFileType.Call(uintptr(syscall.Handle(os.Stdin.Fd())))
	return uint32(r)
}

// EnableVTProcessing enables ANSI escape processing on os.Stdout when attached to a console.
func EnableVTProcessing() func() {
	if !IsCharTTY(os.Stdout) {
		return func() {}
	}
	h := syscall.Handle(os.Stdout.Fd())
	var orig uint32
	if err := syscall.GetConsoleMode(h, &orig); err != nil {
		return func() {}
	}
	next := orig | enableVirtualTerminalProcessing
	if next == orig {
		return func() {}
	}
	_, _, _ = procSetConsoleMode.Call(uintptr(h), uintptr(next))
	return func() {
		_, _, _ = procSetConsoleMode.Call(uintptr(h), uintptr(orig))
	}
}

// SetConsoleTitle updates the active Windows console window title.
func SetConsoleTitle(title string) {
	if title == "" {
		return
	}
	if p, err := syscall.UTF16PtrFromString(title); err == nil {
		_, _, _ = procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(p)))
	}
}

// TerminalSize returns the active terminal (columns, rows), honoring COLUMNS/LINES overrides.
func TerminalSize() (int, int) {
	cols, rows := 0, 0
	if c, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS"))); err == nil && c > 0 {
		cols = c
	}
	if r, err := strconv.Atoi(strings.TrimSpace(os.Getenv("LINES"))); err == nil && r > 0 {
		rows = r
	}
	if cols > 0 && rows > 0 {
		return cols, rows
	}

	queryHandle := func(h syscall.Handle) (int, int, bool) {
		var csbi consoleScreenBufferInfo
		ok, _, _ := procGetConsoleScreenBufferInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&csbi)))
		if ok == 0 {
			return 0, 0, false
		}
		w := int(csbi.window.right-csbi.window.left) + 1
		ht := int(csbi.window.bottom-csbi.window.top) + 1
		if w > 0 && ht > 0 {
			return w, ht, true
		}
		return 0, 0, false
	}

	if w, ht, ok := queryHandle(syscall.Handle(os.Stdout.Fd())); ok {
		if cols <= 0 {
			cols = w
		}
		if rows <= 0 {
			rows = ht
		}
	} else if conout, err := os.OpenFile(`\\.\CONOUT$`, os.O_RDWR, 0); err == nil {
		if w, ht, ok := queryHandle(syscall.Handle(conout.Fd())); ok {
			if cols <= 0 {
				cols = w
			}
			if rows <= 0 {
				rows = ht
			}
		}
		_ = conout.Close()
	}

	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	return cols, rows
}

// WriteOSC7501 writes an OSC 7501 agent status escape sequence directly to CONOUT$.
func WriteOSC7501(payload string) {
	if payload == "" || os.Getenv("WS_AGY_HOOK_NO_TTY") == "1" {
		return
	}
	f, err := os.OpenFile(`\\.\CONOUT$`, os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.WriteString("\x1b]7501;" + payload + "\x1b\\")
}

// RawConsole manages raw Win32 console input mode and clean restoration.
type RawConsole struct {
	handle    syscall.Handle
	origMode  uint32
	restoreVT func()
}

// OpenRawConsole switches os.Stdin into raw key-event mode and enables VT output.
func OpenRawConsole() (*RawConsole, error) {
	h := syscall.Handle(os.Stdin.Fd())
	var orig uint32
	if err := syscall.GetConsoleMode(h, &orig); err != nil {
		return nil, err
	}
	// Clear processed, line, echo, and VT-input so we receive structured KEY_EVENT_RECORDs.
	raw := orig &^ (enableProcessedInput | enableLineInput | enableEchoInput | enableVirtualTerminalInput)
	raw |= enableWindowInput
	_, _, _ = procSetConsoleMode.Call(uintptr(h), uintptr(raw))
	return &RawConsole{
		handle:    h,
		origMode:  orig,
		restoreVT: EnableVTProcessing(),
	}, nil
}

// Close restores the previous console input and output modes.
func (rc *RawConsole) Close() {
	if rc == nil {
		return
	}
	_, _, _ = procSetConsoleMode.Call(uintptr(rc.handle), uintptr(rc.origMode))
	if rc.restoreVT != nil {
		rc.restoreVT()
	}
}

func (rc *RawConsole) peekHasInput(timeoutMs uint32) bool {
	res, _, _ := procWaitForSingleObject.Call(uintptr(rc.handle), uintptr(timeoutMs))
	if res != 0 {
		return false
	}
	var rec inputRecord
	var read uint32
	ok, _, _ := procPeekConsoleInputW.Call(
		uintptr(rc.handle),
		uintptr(unsafe.Pointer(&rec)),
		1,
		uintptr(unsafe.Pointer(&read)),
	)
	return ok != 0 && read > 0
}

func (rc *RawConsole) readOneRecord() (inputRecord, bool) {
	var rec inputRecord
	var read uint32
	ok, _, _ := procReadConsoleInputW.Call(
		uintptr(rc.handle),
		uintptr(unsafe.Pointer(&rec)),
		1,
		uintptr(unsafe.Pointer(&read)),
	)
	return rec, ok != 0 && read > 0
}

// ReadKeyEvent blocks until the next key-down or resize event is available.
func (rc *RawConsole) ReadKeyEvent() KeyEvent {
	for {
		rec, ok := rc.readOneRecord()
		if !ok {
			return KeyEvent{Kind: "eof"}
		}
		if rec.eventType == windowBufferSizeEventType {
			return KeyEvent{Kind: "resize"}
		}
		if rec.eventType != keyEventType {
			continue
		}
		ke := *(*keyEventRecord)(unsafe.Pointer(&rec.event[0]))
		if ke.keyDown == 0 {
			continue
		}
		alt := (ke.controlKeyState & (leftAltPressed | rightAltPressed)) != 0
		ctrl := (ke.controlKeyState & (leftCtrlPressed | rightCtrlPressed)) != 0
		shift := (ke.controlKeyState & shiftPressed) != 0

		switch ke.virtualKeyCode {
		case vkReturn:
			return KeyEvent{Kind: "enter", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkTab:
			return KeyEvent{Kind: "tab", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkBack:
			return KeyEvent{Kind: "backspace", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkDelete:
			return KeyEvent{Kind: "delete", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkLeft:
			return KeyEvent{Kind: "left", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkRight:
			return KeyEvent{Kind: "right", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkUp:
			return KeyEvent{Kind: "up", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkDown:
			return KeyEvent{Kind: "down", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkHome:
			return KeyEvent{Kind: "home", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkEnd:
			return KeyEvent{Kind: "end", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkF1:
			return KeyEvent{Kind: "f1", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkF5:
			return KeyEvent{Kind: "f5", Alt: alt, Ctrl: ctrl, Shift: shift}
		case vkSpace:
			if !ctrl {
				return KeyEvent{Kind: "char", Rune: ' ', Alt: alt, Shift: shift}
			}
		case vkEscape:
			if rc.peekHasInput(uint32((25 * time.Millisecond) / time.Millisecond)) {
				if seqEv, handled := rc.consumeVTEscape(); handled {
					return seqEv
				}
			}
			return KeyEvent{Kind: "esc", Alt: alt, Ctrl: ctrl, Shift: shift}
		}

		// Map Ctrl+A..Z when UnicodeChar is 0x01..0x1A.
		if ctrl && !alt && ke.unicodeChar >= 1 && ke.unicodeChar <= 26 {
			return KeyEvent{
				Kind:  "char",
				Rune:  rune('a' + ke.unicodeChar - 1),
				Ctrl:  true,
				Shift: shift,
			}
		}
		if ke.unicodeChar >= 32 && ke.unicodeChar != 127 {
			return KeyEvent{
				Kind:  "char",
				Rune:  rune(ke.unicodeChar),
				Alt:   alt,
				Ctrl:  ctrl,
				Shift: shift,
			}
		}
		if ke.unicodeChar == 0 && ke.virtualKeyCode >= 'A' && ke.virtualKeyCode <= 'Z' && (alt || ctrl) {
			r := rune(ke.virtualKeyCode - 'A' + 'a')
			return KeyEvent{Kind: "char", Rune: r, Alt: alt, Ctrl: ctrl, Shift: shift}
		}
		if ke.unicodeChar == 0 && ke.virtualKeyCode >= '0' && ke.virtualKeyCode <= '9' && (alt || ctrl) {
			return KeyEvent{Kind: "char", Rune: rune(ke.virtualKeyCode), Alt: alt, Ctrl: ctrl, Shift: shift}
		}
	}
}

func (rc *RawConsole) consumeVTEscape() (KeyEvent, bool) {
	var buf []rune
	for len(buf) < 6 && rc.peekHasInput(20) {
		rec, ok := rc.readOneRecord()
		if !ok || rec.eventType != keyEventType {
			continue
		}
		ke := *(*keyEventRecord)(unsafe.Pointer(&rec.event[0]))
		if ke.keyDown == 0 || ke.unicodeChar == 0 {
			continue
		}
		buf = append(buf, rune(ke.unicodeChar))
	}
	if len(buf) == 0 {
		return KeyEvent{}, false
	}
	seq := string(buf)
	switch seq {
	case "[Z":
		return KeyEvent{Kind: "tab", Shift: true}, true
	case "OP", "[11~", "[[A":
		return KeyEvent{Kind: "f1"}, true
	case "[15~":
		return KeyEvent{Kind: "f5"}, true
	case "[A":
		return KeyEvent{Kind: "up"}, true
	case "[B":
		return KeyEvent{Kind: "down"}, true
	case "[C":
		return KeyEvent{Kind: "right"}, true
	case "[D":
		return KeyEvent{Kind: "left"}, true
	case "[H":
		return KeyEvent{Kind: "home"}, true
	case "[F":
		return KeyEvent{Kind: "end"}, true
	case "[3~":
		return KeyEvent{Kind: "delete"}, true
	}
	if len(buf) == 1 && buf[0] >= 32 && buf[0] != 127 {
		return KeyEvent{Kind: "char", Rune: buf[0], Alt: true}, true
	}
	return KeyEvent{}, false
}
