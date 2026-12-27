//go:build windows

package nvimrpc

import (
	"errors"
	"math"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	errorPipeBusy      syscall.Errno = 231
	errorIOPending     syscall.Errno = 997
	fileFlagOverlapped uint32        = 0x40000000
	waitObject0        uint32        = 0x00000000
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procWaitNamedPipeW      = kernel32.NewProc("WaitNamedPipeW")
	procCreateEventW        = kernel32.NewProc("CreateEventW")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procGetOverlappedResult = kernel32.NewProc("GetOverlappedResult")
	procCancelIoEx          = kernel32.NewProc("CancelIoEx")
)

// IsPipeLive checks whether a Windows Named Pipe exists without consuming a server slot.
func IsPipeLive(pipePath string) bool {
	if pipePath == "" {
		return false
	}
	pattern := pipePath
	if !strings.HasPrefix(strings.ToLower(pattern), `\\.\pipe\`) {
		pattern = `\\.\pipe\` + pattern
	}
	ptr, err := syscall.UTF16PtrFromString(pattern)
	if err != nil {
		return false
	}
	var fd syscall.Win32finddata
	h, err := syscall.FindFirstFile(ptr, &fd)
	if err != nil {
		return false
	}
	_ = syscall.FindClose(h)
	return true
}

// ListLiveIdePipes enumerates active \\.\pipe\nvim-ide-* named pipes mapped by session name.
func ListLiveIdePipes() map[string]string {
	out := map[string]string{}
	ptr, err := syscall.UTF16PtrFromString(`\\.\pipe\nvim-ide-*`)
	if err != nil {
		return out
	}
	var fd syscall.Win32finddata
	h, err := syscall.FindFirstFile(ptr, &fd)
	if err != nil {
		return out
	}
	defer func() { _ = syscall.FindClose(h) }()
	for {
		name := syscall.UTF16ToString(fd.FileName[:])
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "nvim-ide-") {
			sess := name[len("nvim-ide-"):]
			if sess != "" {
				out[sess] = `\\.\pipe\` + name
			}
		}
		if err := syscall.FindNextFile(h, &fd); err != nil {
			break
		}
	}
	return out
}

func dialNamedPipe(pipePath string, deadline time.Time) (syscall.Handle, error) {
	if !strings.HasPrefix(strings.ToLower(pipePath), `\\.\pipe\`) {
		pipePath = `\\.\pipe\` + pipePath
	}
	ptr, err := syscall.UTF16PtrFromString(pipePath)
	if err != nil {
		return syscall.InvalidHandle, err
	}
	for {
		h, err := syscall.CreateFile(
			ptr,
			syscall.GENERIC_READ|syscall.GENERIC_WRITE,
			0,
			nil,
			syscall.OPEN_EXISTING,
			fileFlagOverlapped,
			0,
		)
		if err == nil {
			return h, nil
		}
		if !errors.Is(err, errorPipeBusy) {
			return syscall.InvalidHandle, err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return syscall.InvalidHandle, errors.New("named pipe dial timed out")
		}
		ms := rem / time.Millisecond
		if ms < 1 {
			ms = 1
		}
		if ms > 250 {
			ms = 250
		}
		waitMs := uint32(ms)
		ok, _, _ := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(ptr)), uintptr(waitMs))
		if ok == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func createManualResetEvent() (syscall.Handle, error) {
	r, _, err := procCreateEventW.Call(0, 1, 0, 0)
	if r == 0 {
		return syscall.InvalidHandle, err
	}
	return syscall.Handle(r), nil
}

func waitOverlapped(h, event syscall.Handle, ov *syscall.Overlapped, deadline time.Time) (uint32, error) {
	rem := time.Until(deadline)
	if rem <= 0 {
		_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(ov)))
		var done uint32
		_, _, _ = procGetOverlappedResult.Call(
			uintptr(h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&done)), 1)
		return 0, errors.New("named pipe I/O timed out")
	}
	ms := rem / time.Millisecond
	if ms > math.MaxUint32 {
		ms = math.MaxUint32
	}
	waitMs := uint32(ms)
	res, _, _ := procWaitForSingleObject.Call(uintptr(event), uintptr(waitMs))
	if uint32(res) != waitObject0 {
		_, _, _ = procCancelIoEx.Call(uintptr(h), uintptr(unsafe.Pointer(ov)))
		var done uint32
		_, _, _ = procGetOverlappedResult.Call(
			uintptr(h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&done)), 1)
		return 0, errors.New("named pipe I/O timed out")
	}
	var done uint32
	ok, _, err := procGetOverlappedResult.Call(
		uintptr(h), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&done)), 0)
	if ok == 0 {
		return done, err
	}
	return done, nil
}

func writeOverlapped(h, event syscall.Handle, data []byte, deadline time.Time) error {
	for len(data) > 0 {
		var ov syscall.Overlapped
		ov.HEvent = event
		var written uint32
		err := syscall.WriteFile(h, data, &written, &ov)
		if errors.Is(err, errorIOPending) {
			n, werr := waitOverlapped(h, event, &ov, deadline)
			if werr != nil {
				return werr
			}
			written = n
		} else if err != nil {
			return err
		}
		if written == 0 {
			return errors.New("named pipe wrote 0 bytes")
		}
		data = data[written:]
	}
	return nil
}

func readOverlapped(h, event syscall.Handle, dst []byte, deadline time.Time) (int, error) {
	var ov syscall.Overlapped
	ov.HEvent = event
	var got uint32
	err := syscall.ReadFile(h, dst, &got, &ov)
	if errors.Is(err, errorIOPending) {
		n, werr := waitOverlapped(h, event, &ov, deadline)
		if werr != nil {
			return int(n), werr
		}
		return int(n), nil
	}
	return int(got), err
}

// DialAndExchange sends a MsgPack-RPC request over a Windows Named Pipe and waits for response id=1.
func DialAndExchange(pipePath string, reqBytes []byte, timeout time.Duration) (Status, any) {
	if pipePath == "" || !IsPipeLive(pipePath) {
		return StatusConnErr, nil
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)

	h, err := dialNamedPipe(pipePath, deadline)
	if err != nil {
		return StatusConnErr, nil
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	wEvent, err := createManualResetEvent()
	if err != nil {
		return StatusConnErr, nil
	}
	defer func() { _ = syscall.CloseHandle(wEvent) }()

	rEvent, err := createManualResetEvent()
	if err != nil {
		return StatusConnErr, nil
	}
	defer func() { _ = syscall.CloseHandle(rEvent) }()

	if err := writeOverlapped(h, wEvent, reqBytes, deadline); err != nil {
		return StatusConnErr, nil
	}

	var buf []byte
	chunk := make([]byte, 8192)
	for {
		n, rerr := readOverlapped(h, rEvent, chunk, deadline)
		if n > 0 {
			if len(buf)+n > maxMsgPackBufSize {
				return StatusConnErr, nil
			}
			buf = append(buf, chunk[:n]...)
			pos := 0
			for pos < len(buf) {
				msg, nextPos, decErr := Decode(buf, pos)
				if errors.Is(decErr, errIncompleteMsgPack) {
					break
				}
				if decErr != nil {
					return StatusConnErr, nil
				}
				pos = nextPos
				if arr, ok := msg.([]any); ok && len(arr) == 4 {
					if msgType, ok1 := asInt64(arr[0]); ok1 && msgType == 1 {
						if msgID, ok2 := asInt64(arr[1]); ok2 && msgID == 1 {
							if arr[2] != nil {
								return StatusRPCErr, arr[2]
							}
							return StatusOK, arr[3]
						}
					}
				}
			}
			if pos > 0 && pos <= len(buf) {
				rem := copy(buf, buf[pos:])
				buf = buf[:rem]
			}
		}
		if rerr != nil {
			return StatusConnErr, nil
		}
	}
}
