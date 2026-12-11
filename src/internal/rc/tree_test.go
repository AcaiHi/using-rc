package rc

import (
	"testing"
	"time"
)

func TestClassifyHostAndAncestorChain(t *testing.T) {
	t0 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	procs := []ProcessInfo{
		{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
		{PID: 110, PPID: 100, Name: "OpenConsole.exe"},
		{PID: 120, PPID: 110, Name: "pwsh.exe", CommandLine: "pwsh -NoLogo -Command claude ..."},
		{PID: 130, PPID: 120, Name: "claude.exe", CommandLine: `claude.exe -n api --remote-control api`, WorkingSetMB: 280, CreationTime: t0, HasCreationTm: true},

		// bg-shell: claude -> pwsh -> claude
		{PID: 200, PPID: 1, Name: "claude.exe", CommandLine: "claude.exe"},
		{PID: 210, PPID: 200, Name: "pwsh.exe"},
		{PID: 220, PPID: 210, Name: "claude.exe", CommandLine: `claude.exe --remote-control leaked-bg`, WorkingSetMB: 310, CreationTime: t0.Add(time.Minute), HasCreationTm: true},

		// bg-job: claude --bg-pty-host -> claude --remote-control
		{PID: 300, PPID: 1, Name: "claude.exe", CommandLine: `claude.exe --bg-pty-host \\.\pipe\cc`},
		{PID: 310, PPID: 300, Name: "claude.exe", CommandLine: `claude.exe --remote-control bg-worker`, CreationTime: t0.Add(2 * time.Minute), HasCreationTm: true},

		// other: explorer -> cmd -> claude
		{PID: 400, PPID: 1, Name: "explorer.exe"},
		{PID: 410, PPID: 400, Name: "cmd.exe"},
		{PID: 420, PPID: 410, Name: "claude.exe", CommandLine: `claude.exe --remote-control orphan`, CreationTime: t0.Add(3 * time.Minute), HasCreationTm: true},

		// cycle protection
		{PID: 500, PPID: 501, Name: "loopA.exe"},
		{PID: 501, PPID: 500, Name: "loopB.exe"},
		{PID: 502, PPID: 500, Name: "claude.exe", CommandLine: `claude.exe --remote-control cyclic`},
	}

	sessions := FindRCSessions(procs)
	gotHost := map[uint32]HostKind{}
	for _, s := range sessions {
		gotHost[s.PID] = s.Host
	}

	if gotHost[130] != HostTerminal {
		t.Fatalf("PID 130 (via OpenConsole.exe) expected terminal, got %q", gotHost[130])
	}
	if gotHost[220] != HostBgShell {
		t.Fatalf("PID 220 expected bg-shell, got %q", gotHost[220])
	}
	if gotHost[310] != HostBgJob {
		t.Fatalf("PID 310 expected bg-job, got %q", gotHost[310])
	}
	if gotHost[420] != HostOther {
		t.Fatalf("PID 420 expected other, got %q", gotHost[420])
	}
	if gotHost[502] != HostOther {
		t.Fatalf("PID 502 (cyclic parents) expected other without hanging, got %q", gotHost[502])
	}
	if _, exists := gotHost[300]; exists {
		t.Fatal("--bg-pty-host daemon must not appear in FindRCSessions")
	}

	byPID := IndexProcesses(procs)
	chain, hosted := AncestorChain(byPID[130], byPID, 8)
	if !hosted || len(chain) != 4 {
		t.Fatalf("expected 4-hop chain ending in WindowsTerminal.exe, got hosted=%t chain=%v", hosted, chain)
	}
}

func TestFilterCloseTargetsSafetyAndMatching(t *testing.T) {
	procs := []ProcessInfo{
		{PID: 100, PPID: 1, Name: "WindowsTerminal.exe"},
		{PID: 110, PPID: 100, Name: "OpenConsole.exe"},
		{PID: 120, PPID: 110, Name: "pwsh.exe", CommandLine: "pwsh -NoLogo -Command claude ..."},
		{PID: 130, PPID: 120, Name: "claude.exe", CommandLine: `claude.exe -n api-refactor --remote-control api-refactor`},

		// Legacy -NoExit tab
		{PID: 140, PPID: 100, Name: "pwsh.exe", CommandLine: "pwsh -NoExit -Command claude ..."},
		{PID: 150, PPID: 140, Name: "claude.exe", CommandLine: `claude.exe --remote-control "api legacy"`},

		// Caller's own session tree under WT (must NEVER be returned as close target)
		{PID: 160, PPID: 100, Name: "pwsh.exe"},
		{PID: 170, PPID: 160, Name: "claude.exe", CommandLine: `claude.exe --remote-control api-self`},
		{PID: 180, PPID: 170, Name: "rcctl.exe"},

		// bg-shell RC (not under WT; must not be touched by close)
		{PID: 200, PPID: 1, Name: "claude.exe"},
		{PID: 210, PPID: 200, Name: "claude.exe", CommandLine: `claude.exe --remote-control api-bg`},
	}

	// Exact match (case-insensitive) via intermediate OpenConsole.exe hop
	targets := FilterCloseTargets(procs, 180, CloseOptions{Name: "API-REFACTOR"})
	if len(targets) != 1 || targets[0].PID != 130 || targets[0].Legacy {
		t.Fatalf("expected single non-legacy target PID 130, got %+v", targets)
	}

	// Partial match finds 130 and 150, excludes self (170) and bg-shell (210)
	targets = FilterCloseTargets(procs, 180, CloseOptions{Name: "api", Partial: true})
	if len(targets) != 2 {
		t.Fatalf("expected 2 partial matches (excluding self and bg-shell), got %+v", targets)
	}
	if targets[0].PID != 130 || targets[1].PID != 150 || !targets[1].Legacy {
		t.Fatalf("unexpected partial targets: %+v", targets)
	}

	// Match by PID
	targets = FilterCloseTargets(procs, 180, CloseOptions{HasID: true, ID: 150})
	if len(targets) != 1 || targets[0].PID != 150 {
		t.Fatalf("expected PID 150 match, got %+v", targets)
	}

	// Attempting to close caller's own PID must return empty
	targets = FilterCloseTargets(procs, 180, CloseOptions{HasID: true, ID: 170})
	if len(targets) != 0 {
		t.Fatalf("caller ancestor PID 170 must never be targeted, got %+v", targets)
	}
}
