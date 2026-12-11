package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AcaiHi/using-rc/src/internal/rc"
)

type cliMockBackend struct {
	supported bool
	procs     [][]rc.ProcessInfo
	idx       int
	mem       rc.MemoryInfo
	desktop   rc.DesktopInfo
	paths     map[string]string
	killed    []uint32
	now       time.Time
}

func (m *cliMockBackend) Supported() bool { return m.supported }
func (m *cliMockBackend) ListProcesses() ([]rc.ProcessInfo, error) {
	if len(m.procs) == 0 {
		return nil, nil
	}
	i := m.idx
	if i >= len(m.procs) {
		i = len(m.procs) - 1
	} else {
		m.idx++
	}
	return m.procs[i], nil
}
func (m *cliMockBackend) GetMemory() (rc.MemoryInfo, error)               { return m.mem, nil }
func (m *cliMockBackend) CheckInteractiveDesktop(_ []rc.ProcessInfo) rc.DesktopInfo { return m.desktop }
func (m *cliMockBackend) LookPath(name string) (string, error) {
	if p, ok := m.paths[name]; ok {
		return p, nil
	}
	return "", errors.New("missing")
}
func (m *cliMockBackend) IsPersistentEnv(_ string) bool                               { return false }
func (m *cliMockBackend) LaunchWT(_, _, _, _ string, _ []string) error                { return nil }
func (m *cliMockBackend) TerminateProcess(pid uint32) error                           { m.killed = append(m.killed, pid); return nil }
func (m *cliMockBackend) SelfPID() uint32                                             { return 9999 }
func (m *cliMockBackend) Sleep(d time.Duration)                                       { m.now = m.now.Add(d) }
func (m *cliMockBackend) Now() time.Time                                              { return m.now }
func (m *cliMockBackend) ClaudeProjectsRoot() string                                  { return "" }

func newCLIMock() *cliMockBackend {
	return &cliMockBackend{
		supported: true,
		mem:       rc.MemoryInfo{FreeMB: 8192, TotalMB: 32768},
		desktop:   rc.DesktopInfo{Interactive: true, WindowStation: "WinSta0", DesktopName: "Default", VisibleWindows: 4},
		paths: map[string]string{
			"wt.exe":     `C:\WindowsApps\wt.exe`,
			"pwsh.exe":   `C:\pwsh.exe`,
			"claude.exe": `C:\claude.exe`,
		},
		now: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC),
	}
}

func TestCLIVersionHelpAndUnknown(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--version"}, newCLIMock(), &out, &errBuf); code != rc.ExitOK || !strings.Contains(out.String(), "rcctl ") {
		t.Fatalf("version failed: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := run(nil, newCLIMock(), &out, &errBuf); code != rc.ExitOK || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("usage failed: code=%d", code)
	}
	if code := run([]string{"help"}, newCLIMock(), &out, &errBuf); code != rc.ExitOK {
		t.Fatalf("help failed: code=%d", code)
	}
	if code := run([]string{"bogus"}, newCLIMock(), &out, &errBuf); code != rc.ExitBadArg {
		t.Fatalf("unknown cmd expected exit 2, got %d", code)
	}
}

func TestCLIListTextAndJSON(t *testing.T) {
	mb := newCLIMock()
	mb.procs = [][]rc.ProcessInfo{
		{
			{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 11, PPID: 10, Name: "pwsh.exe"},
			{PID: 12, PPID: 11, Name: "claude.exe", CommandLine: `claude.exe --remote-control demo-api`, WorkingSetMB: 280},
		},
	}

	var out, errBuf bytes.Buffer
	if code := run([]string{"list"}, mb, &out, &errBuf); code != rc.ExitOK {
		t.Fatalf("list text failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "demo-api") || !strings.Contains(out.String(), "FreeMB=8192") {
		t.Fatalf("unexpected list output:\n%s", out.String())
	}

	out.Reset()
	if code := run([]string{"list", "--json"}, mb, &out, &errBuf); code != rc.ExitOK {
		t.Fatalf("list json failed: code=%d", code)
	}
	var payload map[string]any
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
}

func TestCLIOpenCloseAndDoctor(t *testing.T) {
	dir := t.TempDir()
	mb := newCLIMock()
	mb.procs = [][]rc.ProcessInfo{
		{{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"}},
		{
			{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 11, PPID: 10, Name: "pwsh.exe"},
			{PID: 12, PPID: 11, Name: "claude.exe", CommandLine: `claude.exe -n demo --remote-control demo`},
		},
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"open", "--dir", dir, "--name", "demo", "--wait", "2"}, mb, &out, &errBuf)
	if code != rc.ExitOK || !strings.Contains(out.String(), "HostedByTerminal : true") {
		t.Fatalf("open failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Open JSON
	mb.idx = 0
	out.Reset()
	code = run([]string{"open", "--dir", dir, "--name", "demo", "--wait", "2", "--json"}, mb, &out, &errBuf)
	if code != rc.ExitOK || !strings.Contains(out.String(), `"hosted_by_terminal": true`) {
		t.Fatalf("open json failed: code=%d out=%q", code, out.String())
	}

	// Close dry-run + real close
	mb.procs = [][]rc.ProcessInfo{
		{
			{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 11, PPID: 10, Name: "pwsh.exe", CommandLine: "pwsh -NoExit"},
			{PID: 12, PPID: 11, Name: "claude.exe", CommandLine: `claude.exe --remote-control demo`},
		},
	}
	mb.idx = 0
	out.Reset()
	code = run([]string{"close", "--name", "demo", "--dry-run"}, mb, &out, &errBuf)
	if code != rc.ExitOK || !strings.Contains(out.String(), "would stop claude 12") {
		t.Fatalf("close dry-run failed: code=%d out=%q", code, out.String())
	}

	out.Reset()
	code = run([]string{"close", "--id", "12"}, mb, &out, &errBuf)
	if code != rc.ExitOK || !strings.Contains(out.String(), "legacy -NoExit") || len(mb.killed) != 1 {
		t.Fatalf("close --id failed: code=%d out=%q killed=%v", code, out.String(), mb.killed)
	}

	// Doctor healthy & JSON
	out.Reset()
	if code := run([]string{"doctor"}, mb, &out, &errBuf); code != rc.ExitOK || !strings.Contains(out.String(), "Status         : OK") {
		t.Fatalf("doctor failed: code=%d out=%q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"doctor", "--json"}, mb, &out, &errBuf); code != rc.ExitOK {
		t.Fatalf("doctor json failed: code=%d", code)
	}

	// Doctor failing + JSON error exit + missing tools display
	mb.paths = map[string]string{}
	mb.desktop.Interactive = false
	mb.desktop.Reason = "isolated"
	out.Reset()
	if code := run([]string{"doctor"}, mb, &out, &errBuf); code != rc.ExitError || !strings.Contains(out.String(), "MISSING") {
		t.Fatalf("expected doctor exit 1 with MISSING, got %d out=%q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"doctor", "--json"}, mb, &out, &errBuf); code != rc.ExitError {
		t.Fatalf("expected doctor json exit 1, got %d", code)
	}

	// Ambiguous close prints candidate table and returns exit 7
	mb.procs = [][]rc.ProcessInfo{
		{
			{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"},
			{PID: 11, PPID: 10, Name: "pwsh.exe"},
			{PID: 12, PPID: 11, Name: "claude.exe", CommandLine: `claude.exe --remote-control "app a"`},
			{PID: 13, PPID: 11, Name: "claude.exe", CommandLine: `claude.exe --remote-control "app b"`},
		},
	}
	mb.idx = 0
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"close", "--name", "app", "--partial"}, mb, &out, &errBuf); code != rc.ExitAmbiguousMatch || !strings.Contains(out.String(), "app a") {
		t.Fatalf("expected exit 7 with table, got %d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Error exit code forwarding on open / list
	mb.supported = false
	if code := run([]string{"list"}, mb, &out, &errBuf); code != rc.ExitMissingDependency {
		t.Fatalf("expected exit 3 on unsupported list, got %d", code)
	}
	if code := run([]string{"open", "--dir", dir, "--name", "x"}, mb, &out, &errBuf); code != rc.ExitMissingDependency {
		t.Fatalf("expected exit 3 on unsupported open, got %d", code)
	}
	if got := exitCodeOf(errors.New("plain")); got != rc.ExitError {
		t.Fatalf("expected ExitError for plain error, got %d", got)
	}
}
