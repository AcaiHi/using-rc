package rc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mockBackend struct {
	supported      bool
	procsSnapshots [][]ProcessInfo
	snapIdx        int
	mem            MemoryInfo
	memErr         error
	desktop        DesktopInfo
	paths          map[string]string
	persistentEnv  map[string]bool
	launchErr      error
	launchedCmd    string
	launchedEnv    []string
	terminatedPIDs []uint32
	termErr        error
	selfPID        uint32
	now            time.Time
	projectsRoot   string
}

func (m *mockBackend) Supported() bool { return m.supported }
func (m *mockBackend) ListProcesses() ([]ProcessInfo, error) {
	if len(m.procsSnapshots) == 0 {
		return nil, nil
	}
	idx := m.snapIdx
	if idx >= len(m.procsSnapshots) {
		idx = len(m.procsSnapshots) - 1
	} else {
		m.snapIdx++
	}
	return m.procsSnapshots[idx], nil
}
func (m *mockBackend) GetMemory() (MemoryInfo, error) { return m.mem, m.memErr }
func (m *mockBackend) CheckInteractiveDesktop(_ []ProcessInfo) DesktopInfo {
	return m.desktop
}
func (m *mockBackend) LookPath(name string) (string, error) {
	if p, ok := m.paths[name]; ok {
		return p, nil
	}
	return "", errors.New("not found")
}
func (m *mockBackend) IsPersistentEnv(key string) bool { return m.persistentEnv[key] }
func (m *mockBackend) LaunchWT(wtPath, dir, title, innerCmd string, env []string) error {
	m.launchedCmd = BuildWTCommandLine(wtPath, dir, title, innerCmd)
	m.launchedEnv = env
	return m.launchErr
}
func (m *mockBackend) TerminateProcess(pid uint32) error {
	m.terminatedPIDs = append(m.terminatedPIDs, pid)
	return m.termErr
}
func (m *mockBackend) SelfPID() uint32            { return m.selfPID }
func (m *mockBackend) Sleep(d time.Duration)      { m.now = m.now.Add(d) }
func (m *mockBackend) Now() time.Time             { return m.now }
func (m *mockBackend) ClaudeProjectsRoot() string { return m.projectsRoot }

func newHealthyMock(t *testing.T) *mockBackend {
	t.Helper()
	return &mockBackend{
		supported: true,
		mem:       MemoryInfo{FreeMB: 8192, TotalMB: 32768},
		desktop:   DesktopInfo{Interactive: true, WindowStation: "WinSta0", DesktopName: "Default", VisibleWindows: 5},
		paths: map[string]string{
			"wt.exe":     `C:\WindowsApps\wt.exe`,
			"pwsh.exe":   `C:\Program Files\PowerShell\7\pwsh.exe`,
			"claude.exe": `C:\Users\<user>\.local\bin\claude.exe`,
		},
		selfPID: 9999,
		now:     time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC),
	}
}

func TestRunOpenSuccessUnquotedAndAutoResume(t *testing.T) {
	dir := t.TempDir()
	projRoot := t.TempDir()
	projDir := filepath.Join(projRoot, EncodeClaudeProjectDir(dir))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	guid := "11111111-2222-3333-4444-555555555555"
	if err := os.WriteFile(filepath.Join(projDir, guid+".jsonl"), []byte(`{"type":"user","content":"hi"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mb := newHealthyMock(t)
	mb.projectsRoot = projRoot
	mb.procsSnapshots = [][]ProcessInfo{
		// Before launch
		{
			{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
		},
		// After launch: unquoted no-space name
		{
			{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 200, PPID: 100, Name: "pwsh.exe"},
			{PID: 300, PPID: 200, Name: "claude.exe", CommandLine: `claude.exe --resume 11111111-2222-3333-4444-555555555555 -n api-refactor --remote-control api-refactor`},
		},
	}

	res, err := RunOpen(mb, OpenOptions{
		Dir:        dir,
		Name:       "api-refactor",
		AutoResume: true,
		WaitSec:    5,
	})
	if err != nil {
		t.Fatalf("RunOpen failed: %v", err)
	}
	if res.PID != 300 || !res.HostedByTerminal || res.Resume != guid {
		t.Fatalf("unexpected OpenResult: %+v", res)
	}
	if !strings.Contains(mb.launchedCmd, "--resume "+guid) {
		t.Fatalf("expected --resume in launched command: %s", mb.launchedCmd)
	}
}

func TestRunOpenGuardrails(t *testing.T) {
	dir := t.TempDir()

	t.Run("unsupported OS", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.supported = false
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "a"})
		assertExitCode(t, err, ExitMissingDependency)
	})

	t.Run("missing directory", func(t *testing.T) {
		mb := newHealthyMock(t)
		_, err := RunOpen(mb, OpenOptions{Dir: filepath.Join(dir, "does-not-exist"), Name: "a"})
		assertExitCode(t, err, ExitBadArg)
	})

	t.Run("missing wt.exe", func(t *testing.T) {
		mb := newHealthyMock(t)
		delete(mb.paths, "wt.exe")
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "a"})
		assertExitCode(t, err, ExitMissingDependency)
	})

	t.Run("low memory without --force", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.mem.FreeMB = 1024
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "a"})
		assertExitCode(t, err, ExitLowMemory)
	})

	t.Run("isolated desktop fails fast with exit 8 and fallback command", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.desktop = DesktopInfo{Interactive: false, Reason: `desktop is "exebox-test" (expected Default)`}
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "api-worker"})
		assertExitCode(t, err, ExitNonInteractiveDesk)
		if !strings.Contains(err.Error(), "claude -n 'api-worker' --remote-control 'api-worker'") {
			t.Fatalf("expected manual fallback command in error, got: %v", err)
		}
		if mb.launchedCmd != "" {
			t.Fatal("must not launch wt.exe when desktop preflight fails")
		}
	})

	t.Run("timeout waiting for claude process", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{{}}
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "ghost", WaitSec: 2})
		assertExitCode(t, err, ExitNotFoundOrUnhosted)
	})

	t.Run("process spawned outside WindowsTerminal", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{
			{},
			{
				{PID: 50, PPID: 1, Name: "cmd.exe"},
				{PID: 60, PPID: 50, Name: "claude.exe", CommandLine: `claude.exe --remote-control unhosted`},
			},
		}
		_, err := RunOpen(mb, OpenOptions{Dir: dir, Name: "unhosted", WaitSec: 2})
		assertExitCode(t, err, ExitNotFoundOrUnhosted)
	})
}

func TestRunCloseFlows(t *testing.T) {
	baseProcs := []ProcessInfo{
		{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
		{PID: 110, PPID: 100, Name: "pwsh.exe"},
		{PID: 120, PPID: 110, Name: "claude.exe", CommandLine: `claude.exe --remote-control "my-app api"`},
		{PID: 130, PPID: 100, Name: "pwsh.exe", CommandLine: "pwsh -NoExit"},
		{PID: 140, PPID: 130, Name: "claude.exe", CommandLine: `claude.exe --remote-control "my-app web"`},
	}

	t.Run("bad args", func(t *testing.T) {
		mb := newHealthyMock(t)
		_, err := RunClose(mb, CloseOptions{})
		assertExitCode(t, err, ExitBadArg)
		_, err = RunClose(mb, CloseOptions{HasID: true, ID: 120, Name: "my-app api"})
		assertExitCode(t, err, ExitBadArg)
	})

	t.Run("no match", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{baseProcs}
		_, err := RunClose(mb, CloseOptions{Name: "missing"})
		assertExitCode(t, err, ExitNoMatch)
	})

	t.Run("ambiguous without --all", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{baseProcs}
		targets, err := RunClose(mb, CloseOptions{Name: "my-app", Partial: true})
		assertExitCode(t, err, ExitAmbiguousMatch)
		if len(targets) != 2 || len(mb.terminatedPIDs) != 0 {
			t.Fatalf("expected 2 targets and 0 kills, got targets=%d kills=%v", len(targets), mb.terminatedPIDs)
		}
	})

	t.Run("dry-run previews without killing", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{baseProcs}
		targets, err := RunClose(mb, CloseOptions{Name: "my-app", Partial: true, All: true, DryRun: true})
		if err != nil || len(targets) != 2 || len(mb.terminatedPIDs) != 0 {
			t.Fatalf("dry-run unexpected result: targets=%d err=%v kills=%v", len(targets), err, mb.terminatedPIDs)
		}
	})

	t.Run("close --all stops only claude PIDs", func(t *testing.T) {
		mb := newHealthyMock(t)
		mb.procsSnapshots = [][]ProcessInfo{baseProcs}
		targets, err := RunClose(mb, CloseOptions{Name: "my-app", Partial: true, All: true})
		if err != nil || len(targets) != 2 {
			t.Fatalf("RunClose --all failed: %v", err)
		}
		if len(mb.terminatedPIDs) != 2 || mb.terminatedPIDs[0] != 120 || mb.terminatedPIDs[1] != 140 {
			t.Fatalf("expected terminated PIDs [120 140], got %v", mb.terminatedPIDs)
		}
	})
}

func TestRunDoctorAndList(t *testing.T) {
	mb := newHealthyMock(t)
	mb.procsSnapshots = [][]ProcessInfo{
		{
			{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 110, PPID: 100, Name: "pwsh.exe"},
			{PID: 120, PPID: 110, Name: "claude.exe", CommandLine: `claude.exe --remote-control demo`, WorkingSetMB: 250},
		},
	}

	rep := RunDoctor(mb)
	if !rep.OK || rep.ActiveRCCount != 1 || rep.TerminalRCCount != 1 {
		t.Fatalf("expected healthy doctor report, got %+v", rep)
	}

	sessions, mem, err := RunList(mb)
	if err != nil || len(sessions) != 1 || mem.FreeMB != 8192 {
		t.Fatalf("RunList unexpected: sessions=%+v mem=%+v err=%v", sessions, mem, err)
	}

	// Degraded doctor report
	mb2 := newHealthyMock(t)
	mb2.paths = map[string]string{}
	mb2.mem.FreeMB = 512
	mb2.desktop = DesktopInfo{Interactive: false, Reason: "Session 0"}
	rep2 := RunDoctor(mb2)
	if rep2.OK || len(rep2.Issues) < 4 {
		t.Fatalf("expected degraded report with >=4 issues, got %+v", rep2)
	}

	// Unsupported OS doctor report
	mb3 := newHealthyMock(t)
	mb3.supported = false
	rep3 := RunDoctor(mb3)
	if rep3.OK || rep3.Supported {
		t.Fatalf("expected unsupported doctor report, got %+v", rep3)
	}
}

func assertExitCode(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected exit code %d, got nil error", want)
	}
	ee, ok := err.(*ExitErr)
	if !ok {
		t.Fatalf("expected *ExitErr(%d), got %T: %v", want, err, err)
	}
	if ee.Code != want {
		t.Fatalf("expected exit code %d, got %d (%s)", want, ee.Code, ee.Msg)
	}
}
