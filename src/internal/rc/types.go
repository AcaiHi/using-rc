package rc

import "time"

// Exit codes match the documented contract across CLI invocations and agent workflows.
const (
	ExitOK                 = 0
	ExitError              = 1
	ExitBadArg             = 2
	ExitMissingDependency  = 3
	ExitLowMemory          = 4
	ExitNotFoundOrUnhosted = 5
	ExitNoMatch            = 6
	ExitAmbiguousMatch     = 7
	ExitNonInteractiveDesk = 8
)

// MinFreeMemoryMB is the default free-memory floor (each RC session uses ~300 MB).
const MinFreeMemoryMB = 2048

// HostKind identifies what process hosts a running Claude Remote Control session.
type HostKind string

const (
	HostTerminal HostKind = "terminal"
	HostBgShell  HostKind = "bg-shell"
	HostBgJob    HostKind = "bg-job"
	HostOther    HostKind = "other"
)

// ProcessInfo represents a snapshot of an OS process.
type ProcessInfo struct {
	PID           uint32    `json:"pid"`
	PPID          uint32    `json:"ppid"`
	Name          string    `json:"name"`
	CommandLine   string    `json:"command_line,omitempty"`
	WorkingSetMB  int       `json:"mb"`
	CreationTime  time.Time `json:"creation_time,omitempty"`
	HasCreationTm bool      `json:"-"`
}

// RCSession represents a detected Claude Code Remote Control process.
type RCSession struct {
	PID         uint32   `json:"pid"`
	Host        HostKind `json:"host"`
	MB          int      `json:"mb"`
	Started     string   `json:"started"`
	Name        string   `json:"name"`
	CommandLine string   `json:"command_line,omitempty"`
	LegacyShell bool     `json:"legacy_shell,omitempty"`
	Chain       []string `json:"chain,omitempty"`
}

// MemoryInfo holds physical memory statistics in MiB.
type MemoryInfo struct {
	FreeMB  int `json:"free_mb"`
	TotalMB int `json:"total_mb"`
}

// DesktopInfo reports whether the current process can reach the user's interactive Windows desktop.
type DesktopInfo struct {
	Interactive      bool   `json:"interactive"`
	WindowStation    string `json:"window_station,omitempty"`
	DesktopName      string `json:"desktop_name,omitempty"`
	VisibleWindows   int    `json:"visible_windows"`
	HasWTProcess     bool   `json:"has_wt_process"`
	Reason           string `json:"reason,omitempty"`
}

// OpenOptions configures `rcctl open`.
type OpenOptions struct {
	Dir              string
	Name             string
	Title            string
	Resume           string
	AutoResume       bool
	PermissionMode   string
	WaitSec          int
	Force            bool
	SkipDesktopCheck bool
	JSON             bool
}

// OpenResult is returned upon successfully launching and verifying a Windows Terminal RC tab.
type OpenResult struct {
	PID              uint32 `json:"pid"`
	Name             string `json:"name"`
	Dir              string `json:"dir"`
	Resume           string `json:"resume,omitempty"`
	Chain            string `json:"chain"`
	HostedByTerminal bool   `json:"hosted_by_terminal"`
	FreeMB           int    `json:"free_mb"`
}

// CloseOptions configures `rcctl close`.
type CloseOptions struct {
	ID      uint32
	HasID   bool
	Name    string
	All     bool
	Partial bool
	DryRun  bool
	JSON    bool
}

// CloseTarget describes one matched Windows Terminal RC process eligible for termination.
type CloseTarget struct {
	PID         uint32 `json:"pid"`
	ShellPID    uint32 `json:"shell_pid,omitempty"`
	Name        string `json:"name"`
	Legacy      bool   `json:"legacy"`
	CommandLine string `json:"command_line"`
}

// DoctorReport summarizes environment readiness for running `rcctl`.
type DoctorReport struct {
	OS              string      `json:"os"`
	Arch            string      `json:"arch"`
	Supported       bool        `json:"supported"`
	WTPath          string      `json:"wt_path,omitempty"`
	PWSHPath        string      `json:"pwsh_path,omitempty"`
	ClaudePath      string      `json:"claude_path,omitempty"`
	Desktop         DesktopInfo `json:"desktop"`
	Memory          MemoryInfo  `json:"memory"`
	ActiveRCCount   int         `json:"active_rc_count"`
	TerminalRCCount int         `json:"terminal_rc_count"`
	Issues          []string    `json:"issues,omitempty"`
	OK              bool        `json:"ok"`
}

// ExitError wraps a structured error with a specific CLI exit code.
type ExitErr struct {
	Code int
	Msg  string
}

func (e *ExitErr) Error() string { return e.Msg }

// NewExitErr constructs an ExitErr.
func NewExitErr(code int, msg string) error {
	return &ExitErr{Code: code, Msg: msg}
}
