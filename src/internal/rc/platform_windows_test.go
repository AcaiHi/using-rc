//go:build windows

package rc

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsBackendReadOnly(t *testing.T) {
	b := NewBackend()
	if !b.Supported() {
		t.Fatal("WindowsBackend must report Supported() == true")
	}
	if b.SelfPID() != uint32(os.Getpid()) {
		t.Fatalf("SelfPID mismatch: got %d, want %d", b.SelfPID(), os.Getpid())
	}

	mem, err := b.GetMemory()
	if err != nil {
		t.Fatalf("GetMemory failed: %v", err)
	}
	if mem.TotalMB <= 0 || mem.FreeMB < 0 || mem.FreeMB > mem.TotalMB {
		t.Fatalf("unexpected memory stats: %+v", mem)
	}

	procs, err := b.ListProcesses()
	if err != nil {
		t.Fatalf("ListProcesses failed: %v", err)
	}
	if len(procs) < 5 {
		t.Fatalf("expected active OS processes, got %d", len(procs))
	}

	// Verify readRemoteCommandLine against our own process handle.
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, b.SelfPID())
	if err == nil {
		defer windows.CloseHandle(h)
		cmd, cerr := readRemoteCommandLine(h)
		if cerr != nil || !strings.Contains(strings.ToLower(cmd), ".test") {
			t.Fatalf("readRemoteCommandLine(self) = (%q, %v)", cmd, cerr)
		}
		var selfInfo ProcessInfo
		readProcessMeta(h, &selfInfo)
		if !selfInfo.HasCreationTm || selfInfo.WorkingSetMB <= 0 {
			t.Fatalf("readProcessMeta(self) unexpected: %+v", selfInfo)
		}
	}

	desk := b.CheckInteractiveDesktop(procs)
	if desk.WindowStation == "" && desk.DesktopName == "" {
		t.Logf("desktop info returned empty names: %+v", desk)
	}

	if b.ClaudeProjectsRoot() == "" {
		t.Fatal("expected non-empty ClaudeProjectsRoot")
	}

	// Registry lookup for a nonexistent key must safely return false.
	if b.IsPersistentEnv("RCCTL_NONEXISTENT_ENV_KEY_123456") {
		t.Fatal("expected nonexistent env key to be non-persistent")
	}

	// LookPath for a guaranteed Windows binary and a missing binary.
	if _, err := b.LookPath("cmd.exe"); err != nil {
		t.Fatalf("expected cmd.exe in PATH: %v", err)
	}
	if _, err := b.LookPath("rcctl-definitely-missing-binary-xyz.exe"); err == nil {
		t.Fatal("expected error for missing binary")
	}
}
