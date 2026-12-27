//go:build windows

// Package monitor launches btop4win/btop when installed, or renders a built-in
// pure-Win32 TrueColor CPU, memory, disk, and process monitor.
package monitor

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
)

const (
	th32csSnapProcess = 0x00000002
	processQueryInfo  = 0x0400
	processVMRead     = 0x0010
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	psapi                    = syscall.NewLazyDLL("psapi.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGetProcessMemoryInfo = psapi.NewProc("GetProcessMemoryInfo")
)

type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
}

type procEntry struct {
	pid     uint32
	name    string
	memMiB  float64
	threads uint32
}

// ResolveMonitorExe locates btop4win/btop/btm/ntop unless IDE_FORCE_BUILTIN_MONITOR=1.
func ResolveMonitorExe() string {
	if os.Getenv("IDE_FORCE_BUILTIN_MONITOR") == "1" {
		return ""
	}
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		wgPkgs := filepath.Join(localApp, "Microsoft", "WinGet", "Packages")
		if des, err := os.ReadDir(wgPkgs); err == nil {
			for _, de := range des {
				if !de.IsDir() || !strings.HasPrefix(strings.ToLower(de.Name()), "aristocratos.btop4win") {
					continue
				}
				c1 := filepath.Join(wgPkgs, de.Name(), "btop4win", "btop4win.exe")
				c2 := filepath.Join(wgPkgs, de.Name(), "btop4win.exe")
				if envpath.IsFile(c1) {
					return c1
				}
				if envpath.IsFile(c2) {
					return c2
				}
			}
		}
	}
	for _, name := range []string{"btop4win.exe", "btop4win", "btop.exe", "btm.exe", "btm", "ntop.exe", "ntop"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	for _, cand := range []string{
		filepath.Join(envpath.UserHomeDir(), "scoop", "apps", "btop", "current", "btop.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "btop4win", "btop4win.exe"),
	} {
		if cand != "" && envpath.IsFile(cand) {
			return cand
		}
	}
	return ""
}

func formatBar(pct float64, width int, esc map[string]string) string {
	clamped := math.Max(0, math.Min(100, pct))
	filled := int(math.Round((clamped / 100.0) * float64(width)))
	empty := max(0, width-filled)
	accent := esc["GREEN"]
	if clamped >= 85 {
		accent = esc["RED"]
	} else if clamped >= 65 {
		accent = esc["YELLOW"]
	}
	return accent + strings.Repeat("█", filled) + esc["BASE01"] + strings.Repeat("░", empty) + esc["RESET"]
}

func queryMemory() (usedGiB, totalGiB, pct float64) {
	var ms memoryStatusEx
	ms.length = uint32(unsafe.Sizeof(ms))
	ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if ok == 0 || ms.totalPhys == 0 {
		return 0, 1, 0
	}
	const giB = 1024 * 1024 * 1024
	totalGiB = float64(ms.totalPhys) / giB
	usedGiB = float64(ms.totalPhys-ms.availPhys) / giB
	pct = float64(ms.totalPhys-ms.availPhys) * 100.0 / float64(ms.totalPhys)
	return usedGiB, totalGiB, pct
}

func queryDisk() (drive string, usedGiB, totalGiB, pct float64) {
	drive = strings.TrimSuffix(strings.TrimSpace(os.Getenv("SystemDrive")), ":")
	if drive == "" {
		drive = "C"
	}
	ptr, err := syscall.UTF16PtrFromString(drive + `:\`)
	if err != nil {
		return drive, 0, 1, 0
	}
	var freeAvail, totalBytes, totalFree uint64
	ok, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if ok == 0 || totalBytes == 0 {
		return drive, 0, 1, 0
	}
	const giB = 1024 * 1024 * 1024
	totalGiB = float64(totalBytes) / giB
	usedGiB = float64(totalBytes-totalFree) / giB
	pct = float64(totalBytes-totalFree) * 100.0 / float64(totalBytes)
	return drive, usedGiB, totalGiB, pct
}

func queryCPUPercent(prevIdle, prevKernel, prevUser uint64) (pct float64, idle, kernel, user uint64) {
	var ftIdle, ftKernel, ftUser syscall.Filetime
	ok, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&ftIdle)),
		uintptr(unsafe.Pointer(&ftKernel)),
		uintptr(unsafe.Pointer(&ftUser)),
	)
	if ok == 0 {
		return 0, prevIdle, prevKernel, prevUser
	}
	toU64 := func(ft syscall.Filetime) uint64 {
		return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
	}
	idle, kernel, user = toU64(ftIdle), toU64(ftKernel), toU64(ftUser)
	if prevKernel == 0 && prevUser == 0 {
		return 0, idle, kernel, user
	}
	dIdle := idle - prevIdle
	dTotal := (kernel - prevKernel) + (user - prevUser)
	if dTotal == 0 || dIdle > dTotal {
		return 0, idle, kernel, user
	}
	return float64(dTotal-dIdle) * 100.0 / float64(dTotal), idle, kernel, user
}

func topProcesses(limit int) []procEntry {
	snap, err := syscall.CreateToolhelp32Snapshot(th32csSnapProcess, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = syscall.CloseHandle(snap) }()

	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := syscall.Process32First(snap, &pe); err != nil {
		return nil
	}
	var procs []procEntry
	for {
		name := syscall.UTF16ToString(pe.ExeFile[:])
		memMiB := 0.0
		if h, oerr := syscall.OpenProcess(processQueryInfo|processVMRead, false, pe.ProcessID); oerr == nil {
			var pmc processMemoryCounters
			pmc.cb = uint32(unsafe.Sizeof(pmc))
			if ok, _, _ := procGetProcessMemoryInfo.Call(
				uintptr(h),
				uintptr(unsafe.Pointer(&pmc)),
				uintptr(pmc.cb),
			); ok != 0 {
				memMiB = float64(pmc.workingSetSize) / (1024 * 1024)
			}
			_ = syscall.CloseHandle(h)
		}
		procs = append(procs, procEntry{
			pid:     pe.ProcessID,
			name:    name,
			memMiB:  memMiB,
			threads: pe.Threads,
		})
		if err := syscall.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	sort.Slice(procs, func(i, j int) bool {
		return procs[i].memMiB > procs[j].memMiB
	})
	if len(procs) > limit {
		procs = procs[:limit]
	}
	return procs
}

// RenderFrame produces the formatted built-in System Monitor text lines.
func RenderFrame(cpuPct float64) []string {
	_, esc, _ := theme.LoadActivePalette(false)
	memUsed, memTotal, memPct := queryMemory()
	drive, dskUsed, dskTotal, dskPct := queryDisk()
	procs := topProcesses(14)
	rule := strings.Repeat("─", 78)
	nowStr := time.Now().Format("15:04:05")

	lines := []string{
		"",
		fmt.Sprintf("  %sSystem Monitor%s  (%s)  [q / Esc / Alt+Shift+M to close]%s",
			esc["ORANGE"], esc["BASE01"], nowStr, esc["RESET"]),
		fmt.Sprintf("  %s%s%s", esc["BASE01"], rule, esc["RESET"]),
		fmt.Sprintf("  %sCPU  %s [%s] %s%5.1f%%%s",
			esc["BLUE"], esc["RESET"], formatBar(cpuPct, 28, esc), esc["MAGENTA"], cpuPct, esc["RESET"]),
		fmt.Sprintf("  %sMEM  %s [%s] %s%5.1f%%%s  %s(%.1f / %.1f GiB)%s",
			esc["BLUE"], esc["RESET"], formatBar(memPct, 28, esc), esc["MAGENTA"], memPct, esc["RESET"],
			esc["BASE01"], memUsed, memTotal, esc["RESET"]),
		fmt.Sprintf("  %sDISK %s [%s] %s%5.1f%%%s  %s(%s: %.1f / %.1f GiB)%s",
			esc["BLUE"], esc["RESET"], formatBar(dskPct, 28, esc), esc["MAGENTA"], dskPct, esc["RESET"],
			esc["BASE01"], drive, dskUsed, dskTotal, esc["RESET"]),
		"",
		fmt.Sprintf("  %s%-8s %-30s %12s %10s%s", esc["BLUE"], "PID", "PROCESS", "MEM (MiB)", "THREADS", esc["RESET"]),
		fmt.Sprintf("  %s%s%s", esc["BASE01"], rule, esc["RESET"]),
	}
	for _, p := range procs {
		name := p.name
		if len(name) > 30 {
			name = name[:29] + "…"
		}
		lines = append(lines, fmt.Sprintf("  %s%-8d%s %-30s %s%12.1f%s %10d",
			esc["CYAN"], p.pid, esc["BASE0"], name, esc["MAGENTA"], p.memMiB, esc["BASE0"], p.threads))
	}
	lines = append(lines,
		"",
		fmt.Sprintf("  %sTip: install full graph monitor with 'winget install aristocratos.btop4win'%s",
			esc["BASE01"], esc["RESET"]),
	)
	return lines
}

// Run launches btop4win/btop or runs the built-in Win32 system monitor.
func Run() int {
	if monExe := ResolveMonitorExe(); monExe != "" {
		cmd := exec.Command(monExe)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if strings.HasSuffix(strings.ToLower(monExe), "btop4win.exe") {
			cmd.Dir = filepath.Dir(monExe)
		}
		if err := cmd.Run(); err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				return exitErr.ExitCode()
			}
			return 1
		}
		return 0
	}

	singleShot := os.Getenv("IDE_MONITOR_ONCE") == "1" || !tty.IsStdioTTY()
	if singleShot {
		_, idle0, k0, u0 := queryCPUPercent(0, 0, 0)
		time.Sleep(50 * time.Millisecond)
		cpuPct, _, _, _ := queryCPUPercent(idle0, k0, u0)
		for _, ln := range RenderFrame(cpuPct) {
			fmt.Println(ln)
		}
		return 0
	}

	rc, err := tty.OpenRawConsole()
	if err != nil {
		for _, ln := range RenderFrame(0) {
			fmt.Println(ln)
		}
		return 0
	}
	defer rc.Close()

	keyCh := make(chan tty.KeyEvent, 4)
	go func() {
		for {
			ev := rc.ReadKeyEvent()
			keyCh <- ev
			if ev.Kind == "eof" {
				return
			}
		}
	}()

	_, _ = os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[2J")
	defer func() { _, _ = os.Stdout.WriteString("\x1b[?25h\x1b[?1049l") }()

	_, idle, k, u := queryCPUPercent(0, 0, 0)
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	render := func(pct float64) {
		lines := RenderFrame(pct)
		var sb strings.Builder
		sb.WriteString("\x1b[H")
		for _, ln := range lines {
			sb.WriteString(ln)
			sb.WriteString("\x1b[K\r\n")
		}
		sb.WriteString("\x1b[J")
		_, _ = os.Stdout.WriteString(sb.String())
	}
	render(0)

	for {
		select {
		case <-ticker.C:
			var pct float64
			pct, idle, k, u = queryCPUPercent(idle, k, u)
			render(pct)
		case ev := <-keyCh:
			switch ev.Kind {
			case "eof", "esc", "enter":
				return 0
			case "char":
				if ev.Rune == 'q' || ev.Rune == 'Q' || ev.Rune == ' ' || (ev.Ctrl && ev.Rune == 'c') {
					return 0
				}
			}
		}
	}
}
