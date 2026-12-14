//go:build windows

package rc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modKernel32              = windows.NewLazySystemDLL("kernel32.dll")
	modNtdll                 = windows.NewLazySystemDLL("ntdll.dll")
	modPsapi                 = windows.NewLazySystemDLL("psapi.dll")
	modUser32                = windows.NewLazySystemDLL("user32.dll")
	procGlobalMemoryStatusEx = modKernel32.NewProc("GlobalMemoryStatusEx")
	procNtQueryInfoProc      = modNtdll.NewProc("NtQueryInformationProcess")
	procGetProcessMemoryInfo = modPsapi.NewProc("GetProcessMemoryInfo")
	procGetProcessWinSta     = modUser32.NewProc("GetProcessWindowStation")
	procGetThreadDesktop     = modUser32.NewProc("GetThreadDesktop")
	procGetUserObjInfoW      = modUser32.NewProc("GetUserObjectInformationW")
	procEnumWindows          = modUser32.NewProc("EnumWindows")
	procIsWindowVisible      = modUser32.NewProc("IsWindowVisible")
)

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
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

type processBasicInformation struct {
	exitStatus                   uintptr
	pebBaseAddress               uintptr
	affinityMask                 uintptr
	basePriority                 uintptr
	uniqueProcessID              uintptr
	inheritedFromUniqueProcessID uintptr
}

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        uintptr
}

// WindowsBackend implements Backend using pure Win32 APIs (zero PowerShell / WMI).
type WindowsBackend struct{}

// NewBackend returns the platform-native Backend.
func NewBackend() Backend { return &WindowsBackend{} }

func (w *WindowsBackend) Supported() bool { return true }

func (w *WindowsBackend) SelfPID() uint32 { return uint32(os.Getpid()) }

func (w *WindowsBackend) Sleep(d time.Duration) { time.Sleep(d) }

func (w *WindowsBackend) Now() time.Time { return time.Now() }

func (w *WindowsBackend) LookPath(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	// Windows Store AppExecutionAlias (wt.exe) lives under %LOCALAPPDATA%\Microsoft\WindowsApps,
	// which may be omitted from PATH in non-interactive or minimal environments.
	if strings.EqualFold(name, "wt.exe") || strings.EqualFold(name, "wt") {
		if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
			candidate := filepath.Join(localApp, "Microsoft", "WindowsApps", "wt.exe")
			if _, err := os.Lstat(candidate); err == nil {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("%s not found in PATH", name)
}

func (w *WindowsBackend) ClaudeProjectsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects") // skill-lint:allow:no-hardcoded-engine-dir
}

func (w *WindowsBackend) GetMemory() (MemoryInfo, error) {
	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	r, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 {
		return MemoryInfo{}, err
	}
	return MemoryInfo{
		FreeMB:  int(ms.ullAvailPhys / (1024 * 1024)),
		TotalMB: int(ms.ullTotalPhys / (1024 * 1024)),
	}, nil
}

func (w *WindowsBackend) ListProcesses() ([]ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, err
	}

	var procs []ProcessInfo
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		info := ProcessInfo{
			PID:  pe.ProcessID,
			PPID: pe.ParentProcessID,
			Name: name,
		}
		if shouldInspectProcess(name) {
			enrichProcessDetails(&info)
		}
		procs = append(procs, info)
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return procs, nil
}

// shouldInspectProcess narrows remote PEB / memory / timestamp inspection to processes relevant
// to RC host classification and matching, keeping enumeration sub-10ms.
func shouldInspectProcess(name string) bool {
	switch strings.ToLower(name) {
	case "claude.exe", "pwsh.exe", "powershell.exe", "windowsterminal.exe", "wt.exe":
		return true
	default:
		return false
	}
}

func enrichProcessDetails(info *ProcessInfo) {
	access := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_VM_READ)
	h, err := windows.OpenProcess(access, false, info.PID)
	if err != nil {
		// Fall back to query-only for creation time & memory when VM_READ is denied.
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, info.PID)
		if err != nil {
			return
		}
		defer windows.CloseHandle(h)
		readProcessMeta(h, info)
		return
	}
	defer windows.CloseHandle(h)
	readProcessMeta(h, info)
	if cmd, cerr := readRemoteCommandLine(h); cerr == nil {
		info.CommandLine = cmd
	}
}

func readProcessMeta(h windows.Handle, info *ProcessInfo) {
	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(h, &ct, &et, &kt, &ut); err == nil {
		info.CreationTime = time.Unix(0, ct.Nanoseconds())
		info.HasCreationTm = true
	}
	var pmc processMemoryCounters
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.cb))
	if r != 0 {
		info.WorkingSetMB = int(pmc.workingSetSize / (1024 * 1024))
	}
}

func readRemoteCommandLine(h windows.Handle) (string, error) {
	var pbi processBasicInformation
	var retLen uint32
	status, _, _ := procNtQueryInfoProc.Call(
		uintptr(h),
		0, // ProcessBasicInformation
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if status != 0 || pbi.pebBaseAddress == 0 {
		return "", fmt.Errorf("NtQueryInformationProcess failed: 0x%x", status)
	}

	var pebParamsOffset, cmdLineOffset uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		pebParamsOffset = 0x20
		cmdLineOffset = 0x70
	} else {
		pebParamsOffset = 0x10
		cmdLineOffset = 0x40
	}

	var procParams uintptr
	var read uintptr
	if err := windows.ReadProcessMemory(
		h,
		pbi.pebBaseAddress+pebParamsOffset,
		(*byte)(unsafe.Pointer(&procParams)),
		unsafe.Sizeof(procParams),
		&read,
	); err != nil || procParams == 0 {
		return "", fmt.Errorf("read ProcessParameters: %w", err)
	}

	var ustr unicodeString
	if err := windows.ReadProcessMemory(
		h,
		procParams+cmdLineOffset,
		(*byte)(unsafe.Pointer(&ustr)),
		unsafe.Sizeof(ustr),
		&read,
	); err != nil {
		return "", fmt.Errorf("read CommandLine UNICODE_STRING: %w", err)
	}
	if ustr.Length == 0 || ustr.Buffer == 0 || ustr.Length > 65534 {
		return "", nil
	}

	buf := make([]uint16, ustr.Length/2)
	if err := windows.ReadProcessMemory(
		h,
		ustr.Buffer,
		(*byte)(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		&read,
	); err != nil {
		return "", fmt.Errorf("read CommandLine buffer: %w", err)
	}
	return windows.UTF16ToString(buf), nil
}

func getUserObjectName(h uintptr) string {
	if h == 0 {
		return ""
	}
	const uoiName = 2
	buf := make([]uint16, 256)
	var needed uint32
	r, _, _ := procGetUserObjInfoW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed)))
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

func (w *WindowsBackend) CheckInteractiveDesktop(procs []ProcessInfo) DesktopInfo {
	winSta, _, _ := procGetProcessWinSta.Call()
	winStaName := getUserObjectName(winSta)
	tid := windows.GetCurrentThreadId()
	desk, _, _ := procGetThreadDesktop.Call(uintptr(tid))
	deskName := getUserObjectName(desk)

	visibleCount := 0
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		v, _, _ := procIsWindowVisible.Call(hwnd)
		if v != 0 {
			visibleCount++
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)

	hasWT := false
	for _, p := range procs {
		if strings.EqualFold(p.Name, "WindowsTerminal.exe") {
			hasWT = true
			break
		}
	}

	info := DesktopInfo{
		Interactive:    true,
		WindowStation:  winStaName,
		DesktopName:    deskName,
		VisibleWindows: visibleCount,
		HasWTProcess:   hasWT,
	}

	if winStaName != "" && !strings.EqualFold(winStaName, "WinSta0") {
		info.Interactive = false
		info.Reason = fmt.Sprintf("window station is %q (expected WinSta0; likely Session 0 / service isolation)", winStaName)
		return info
	}
	if deskName != "" && !strings.EqualFold(deskName, "Default") {
		info.Interactive = false
		info.Reason = fmt.Sprintf("desktop is %q (expected Default)", deskName)
		return info
	}
	if visibleCount == 0 && hasWT {
		info.Interactive = false
		info.Reason = "0 visible windows in current desktop while WindowsTerminal.exe is running in another desktop (isolated agent desktop)"
		return info
	}
	return info
}

func (w *WindowsBackend) IsPersistentEnv(key string) bool {
	if hasRegValue(registry.CURRENT_USER, `Environment`, key) {
		return true
	}
	if hasRegValue(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, key) {
		return true
	}
	return false
}

func hasRegValue(root registry.Key, subkey, name string) bool {
	k, err := registry.OpenKey(root, subkey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(name)
	return err == nil
}

func (w *WindowsBackend) LaunchWT(wtPath, dir, title, innerCmd string, env []string) error {
	cmd := exec.Command(wtPath)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: BuildWTCommandLine(wtPath, dir, title, innerCmd),
	}
	return cmd.Start()
}

func (w *WindowsBackend) TerminateProcess(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}
