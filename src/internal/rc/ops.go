package rc

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Backend abstracts OS-level process, memory, desktop, registry, and terminal operations.
type Backend interface {
	Supported() bool
	ListProcesses() ([]ProcessInfo, error)
	GetMemory() (MemoryInfo, error)
	CheckInteractiveDesktop(procs []ProcessInfo) DesktopInfo
	LookPath(name string) (string, error)
	IsPersistentEnv(key string) bool
	LaunchWT(wtPath, dir, title, innerCmd string, env []string) error
	TerminateProcess(pid uint32) error
	SelfPID() uint32
	Sleep(d time.Duration)
	Now() time.Time
	ClaudeProjectsRoot() string
}

// RunList executes `rcctl list`.
func RunList(b Backend) ([]RCSession, MemoryInfo, error) {
	if !b.Supported() {
		return nil, MemoryInfo{}, NewExitErr(ExitMissingDependency, fmt.Sprintf("rcctl list requires Windows (current OS: %s)", runtime.GOOS))
	}
	procs, err := b.ListProcesses()
	if err != nil {
		return nil, MemoryInfo{}, NewExitErr(ExitError, fmt.Sprintf("failed to enumerate processes: %v", err))
	}
	mem, err := b.GetMemory()
	if err != nil {
		return nil, MemoryInfo{}, NewExitErr(ExitError, fmt.Sprintf("failed to query memory: %v", err))
	}
	return FindRCSessions(procs), mem, nil
}

// RunOpen executes `rcctl open`.
func RunOpen(b Backend, opts OpenOptions) (*OpenResult, error) {
	if !b.Supported() {
		return nil, NewExitErr(ExitMissingDependency, fmt.Sprintf("rcctl open requires Windows with Windows Terminal (current OS: %s)", runtime.GOOS))
	}
	if err := ValidateOpenArgs(&opts); err != nil {
		return nil, err
	}
	st, err := os.Stat(opts.Dir)
	if err != nil || !st.IsDir() {
		return nil, NewExitErr(ExitBadArg, fmt.Sprintf("directory not found: %s", opts.Dir))
	}
	if abs, aerr := filepath.Abs(opts.Dir); aerr == nil {
		opts.Dir = strings.TrimRight(abs, `\/`)
		if reDriveRoot.MatchString(opts.Dir) {
			return nil, NewExitErr(ExitBadArg, fmt.Sprintf("drive root is not supported as --dir: %s", opts.Dir))
		}
	}

	// Auto-resume discovery when --auto-resume is set and --resume is omitted.
	if opts.AutoResume && opts.Resume == "" {
		if guid, rerr := FindLatestUserSessionGUID(b.ClaudeProjectsRoot(), opts.Dir); rerr == nil && guid != "" {
			opts.Resume = guid
		}
	}

	wtPath, err := b.LookPath("wt.exe")
	if err != nil {
		return nil, NewExitErr(ExitMissingDependency, "wt.exe not found; install Windows Terminal or open a pwsh window manually")
	}

	mem, err := b.GetMemory()
	if err != nil {
		return nil, NewExitErr(ExitError, fmt.Sprintf("failed to query system memory: %v", err))
	}
	if mem.FreeMB < MinFreeMemoryMB && !opts.Force {
		return nil, NewExitErr(ExitLowMemory, fmt.Sprintf("only %d MB free (< %d MB); close something or pass --force", mem.FreeMB, MinFreeMemoryMB))
	}

	beforeProcs, err := b.ListProcesses()
	if err != nil {
		return nil, NewExitErr(ExitError, fmt.Sprintf("failed to enumerate processes: %v", err))
	}

	// Fast-fail desktop isolation check before spawning wt.exe.
	if !opts.SkipDesktopCheck {
		desk := b.CheckInteractiveDesktop(beforeProcs)
		if !desk.Interactive {
			fallback := BuildManualFallbackCommand(opts.Dir, opts.Name, opts.Resume, opts.PermissionMode)
			return nil, NewExitErr(
				ExitNonInteractiveDesk,
				fmt.Sprintf("non-interactive desktop detected (%s); wt.exe -w 0 cannot reach your desktop Windows Terminal. Run this command directly in Windows Terminal:\n  %s", desk.Reason, fallback),
			)
		}
	}

	beforePIDs := make(map[uint32]bool)
	for _, p := range beforeProcs {
		if IsClaudeExe(p.Name) && IsInteractiveRCCommand(p.CommandLine) {
			beforePIDs[p.PID] = true
		}
	}

	cleanEnv := FilterInheritedEnv(os.Environ(), b.IsPersistentEnv)
	innerCmd := BuildInnerCommand(opts.Name, opts.Resume, opts.PermissionMode)
	if err := b.LaunchWT(wtPath, opts.Dir, opts.Title, innerCmd, cleanEnv); err != nil {
		return nil, NewExitErr(ExitError, fmt.Sprintf("failed to launch wt.exe: %v", err))
	}

	deadline := b.Now().Add(time.Duration(opts.WaitSec) * time.Second)
	var matched *ProcessInfo
	var latestProcs []ProcessInfo
	for {
		b.Sleep(500 * time.Millisecond)
		procs, perr := b.ListProcesses()
		if perr == nil {
			latestProcs = procs
			for i := range procs {
				p := &procs[i]
				if beforePIDs[p.PID] {
					continue
				}
				if !IsClaudeExe(p.Name) || !IsInteractiveRCCommand(p.CommandLine) {
					continue
				}
				if strings.EqualFold(ParseRCName(p.CommandLine), opts.Name) {
					cp := *p
					matched = &cp
					break
				}
			}
		}
		if matched != nil || !b.Now().Before(deadline) {
			break
		}
	}

	if matched == nil {
		return nil, NewExitErr(
			ExitNotFoundOrUnhosted,
			fmt.Sprintf("no new claude --remote-control process for %q within %d s; look at the tab for a trust prompt or an error", opts.Name, opts.WaitSec),
		)
	}

	byPID := IndexProcesses(latestProcs)
	chain, hosted := AncestorChain(*matched, byPID, maxAncestorDepth)
	res := &OpenResult{
		PID:              matched.PID,
		Name:             opts.Name,
		Dir:              opts.Dir,
		Resume:           opts.Resume,
		Chain:            strings.Join(chain, " <- "),
		HostedByTerminal: hosted,
		FreeMB:           mem.FreeMB,
	}
	if !hosted {
		return res, NewExitErr(
			ExitNotFoundOrUnhosted,
			fmt.Sprintf("process %d is not under WindowsTerminal.exe (chain: %s); stop it manually if unintended", matched.PID, res.Chain),
		)
	}
	return res, nil
}

// RunClose executes `rcctl close`.
func RunClose(b Backend, opts CloseOptions) ([]CloseTarget, error) {
	if !b.Supported() {
		return nil, NewExitErr(ExitMissingDependency, fmt.Sprintf("rcctl close requires Windows (current OS: %s)", runtime.GOOS))
	}
	if !opts.HasID && strings.TrimSpace(opts.Name) == "" {
		return nil, NewExitErr(ExitBadArg, "pass --id <pid> or --name <rc name>")
	}
	if opts.HasID && strings.TrimSpace(opts.Name) != "" {
		return nil, NewExitErr(ExitBadArg, "pass --id or --name, not both")
	}

	procs, err := b.ListProcesses()
	if err != nil {
		return nil, NewExitErr(ExitError, fmt.Sprintf("failed to enumerate processes: %v", err))
	}
	targets := FilterCloseTargets(procs, b.SelfPID(), opts)
	if len(targets) == 0 {
		return nil, NewExitErr(ExitNoMatch, "no Windows Terminal RC matched (run `rcctl list` to see what is running)")
	}
	if len(targets) > 1 && !opts.All {
		return targets, NewExitErr(ExitAmbiguousMatch, fmt.Sprintf("%d RCs matched; use exact --name or --id, or pass --all", len(targets)))
	}
	if opts.DryRun {
		return targets, nil
	}
	for _, t := range targets {
		if err := b.TerminateProcess(t.PID); err != nil {
			return targets, NewExitErr(ExitError, fmt.Sprintf("failed to stop claude PID %d: %v", t.PID, err))
		}
	}
	return targets, nil
}

// RunDoctor executes `rcctl doctor`.
func RunDoctor(b Backend) DoctorReport {
	rep := DoctorReport{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Supported: b.Supported(),
	}
	if !b.Supported() {
		rep.Issues = append(rep.Issues, fmt.Sprintf("unsupported OS %s/%s: Windows with Windows Terminal is required for live RC control", runtime.GOOS, runtime.GOARCH))
		rep.OK = false
		return rep
	}

	if p, err := b.LookPath("wt.exe"); err == nil {
		rep.WTPath = p
	} else {
		rep.Issues = append(rep.Issues, "wt.exe (Windows Terminal) not found in PATH")
	}
	if p, err := b.LookPath("pwsh.exe"); err == nil {
		rep.PWSHPath = p
	} else if p, err := b.LookPath("pwsh"); err == nil {
		rep.PWSHPath = p
	} else {
		rep.Issues = append(rep.Issues, "pwsh (PowerShell 7) not found in PATH")
	}
	if p, err := b.LookPath("claude.exe"); err == nil {
		rep.ClaudePath = p
	} else if p, err := b.LookPath("claude"); err == nil {
		rep.ClaudePath = p
	} else {
		rep.Issues = append(rep.Issues, "claude CLI not found in PATH")
	}

	if mem, err := b.GetMemory(); err == nil {
		rep.Memory = mem
		if mem.FreeMB < MinFreeMemoryMB {
			rep.Issues = append(rep.Issues, fmt.Sprintf("low free memory: %d MB (< %d MB threshold)", mem.FreeMB, MinFreeMemoryMB))
		}
	} else {
		rep.Issues = append(rep.Issues, fmt.Sprintf("failed to query memory: %v", err))
	}

	if procs, err := b.ListProcesses(); err == nil {
		rep.Desktop = b.CheckInteractiveDesktop(procs)
		if !rep.Desktop.Interactive {
			rep.Issues = append(rep.Issues, fmt.Sprintf("non-interactive desktop: %s", rep.Desktop.Reason))
		}
		sessions := FindRCSessions(procs)
		rep.ActiveRCCount = len(sessions)
		for _, s := range sessions {
			if s.Host == HostTerminal {
				rep.TerminalRCCount++
			}
		}
	} else {
		rep.Issues = append(rep.Issues, fmt.Sprintf("failed to enumerate processes: %v", err))
	}

	rep.OK = len(rep.Issues) == 0
	return rep
}
