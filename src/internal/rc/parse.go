package rc

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reRemoteControlFlag = regexp.MustCompile(`(?i)--remote-control|\sremote-control(?:\s|$)`)
	reBgPtyHost         = regexp.MustCompile(`(?i)--bg-pty-host`)
	reRCName            = regexp.MustCompile(`--remote-control\s+(?:"([^"]*)"|'([^']*)'|([^-\s]\S*))`)
	reSessionName       = regexp.MustCompile(`(?:--name|\s-n)\s+(?:"([^"]*)"|'([^']*)'|([^-\s]\S*))`)
	reGUID              = regexp.MustCompile(`^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`)
	reDriveRoot         = regexp.MustCompile(`^[A-Za-z]:$`)
	reEncodeNonAlnum    = regexp.MustCompile(`[^A-Za-z0-9-]`)
)

var validPermissionModes = map[string]bool{
	"acceptEdits":       true,
	"auto":              true,
	"bypassPermissions": true,
	"default":           true,
	"dontAsk":           true,
	"plan":              true,
}

// IsClaudeExe returns true when a process name is claude.exe (case-insensitive).
func IsClaudeExe(name string) bool {
	return strings.EqualFold(name, "claude.exe")
}

// IsRCCommand returns true if a process command line represents a Claude Remote Control session
// (excluding internal --bg-pty-host daemons).
func IsRCCommand(cmdLine string) bool {
	if cmdLine == "" {
		return false
	}
	if reBgPtyHost.MatchString(cmdLine) {
		return false
	}
	return reRemoteControlFlag.MatchString(cmdLine)
}

// IsInteractiveRCCommand returns true only for interactive `--remote-control` sessions.
func IsInteractiveRCCommand(cmdLine string) bool {
	if cmdLine == "" || reBgPtyHost.MatchString(cmdLine) {
		return false
	}
	return strings.Contains(strings.ToLower(cmdLine), "--remote-control")
}

// ParseRCName extracts the Remote Control session name from a Win32 command line.
// It handles double-quoted ("foo bar"), single-quoted ('foo bar'), and unquoted (foo-bar) values,
// falling back to -n / --name when --remote-control has no argument.
func ParseRCName(cmdLine string) string {
	if m := reRCName.FindStringSubmatch(cmdLine); m != nil {
		for _, g := range m[1:] {
			if g != "" {
				return g
			}
		}
	}
	if m := reSessionName.FindStringSubmatch(cmdLine); m != nil {
		for _, g := range m[1:] {
			if g != "" {
				return g
			}
		}
	}
	return ""
}

// IsValidGUID reports whether s is a standard 36-char hyphenated UUID/GUID.
func IsValidGUID(s string) bool {
	return reGUID.MatchString(s)
}

// ValidateOpenArgs checks and normalizes open arguments (without checking filesystem existence).
func ValidateOpenArgs(opts *OpenOptions) error {
	if strings.TrimSpace(opts.Dir) == "" {
		return NewExitErr(ExitBadArg, "--dir is required")
	}
	if strings.TrimSpace(opts.Name) == "" {
		return NewExitErr(ExitBadArg, "--name is required")
	}
	if strings.ContainsAny(opts.Name, ";'\"") {
		return NewExitErr(ExitBadArg, fmt.Sprintf("name must not contain ';', single quote, or double quote: %s", opts.Name))
	}
	if strings.ContainsAny(opts.Title, ";\"") {
		return NewExitErr(ExitBadArg, "title must not contain ';' or double quote")
	}
	trimmedDir := strings.TrimRight(opts.Dir, `\/`)
	if reDriveRoot.MatchString(trimmedDir) {
		return NewExitErr(ExitBadArg, fmt.Sprintf("drive root is not supported as --dir: %s", opts.Dir))
	}
	opts.Dir = trimmedDir
	if opts.Resume != "" && !IsValidGUID(opts.Resume) {
		return NewExitErr(ExitBadArg, fmt.Sprintf("--resume must be a session id (GUID): %s", opts.Resume))
	}
	if opts.PermissionMode != "" && !validPermissionModes[opts.PermissionMode] {
		return NewExitErr(ExitBadArg, fmt.Sprintf("invalid --permission-mode %q (allowed: acceptEdits, auto, bypassPermissions, default, dontAsk, plan)", opts.PermissionMode))
	}
	if opts.WaitSec <= 0 {
		opts.WaitSec = 20
	}
	if opts.Title == "" {
		base := filepath.Base(opts.Dir)
		if base == "" || base == "." || base == string(filepath.Separator) {
			base = "session"
		}
		opts.Title = "RC-" + base
	}
	return nil
}

// BuildInnerCommand constructs the inner PowerShell command executed inside the new Windows Terminal tab.
func BuildInnerCommand(name, resume, permMode string) string {
	var b strings.Builder
	b.WriteString("claude ")
	if resume != "" {
		b.WriteString("--resume ")
		b.WriteString(resume)
		b.WriteString(" ")
	}
	b.WriteString("-n '")
	b.WriteString(name)
	b.WriteString("' --remote-control '")
	b.WriteString(name)
	b.WriteString("'")
	if permMode != "" {
		b.WriteString(" --permission-mode ")
		b.WriteString(permMode)
	}
	return b.String()
}

// BuildWTCommandLine builds the exact Win32 command line for launching Windows Terminal
// with a graceful exit-0 wrapper so closing claude closes the tab cleanly.
func BuildWTCommandLine(wtExe, dir, title, innerCmd string) string {
	return fmt.Sprintf(
		`"%s" -w 0 new-tab -d "%s" --title "%s" pwsh -NoLogo -Command "%s" \; exit 0`,
		wtExe, dir, title, innerCmd,
	)
}

// BuildManualFallbackCommand generates a safe single-line command the user can paste into
// their own Windows Terminal when rcctl is invoked from an isolated non-interactive desktop.
func BuildManualFallbackCommand(dir, name, resume, permMode string) string {
	inner := BuildInnerCommand(name, resume, permMode)
	return fmt.Sprintf(`Set-Location -LiteralPath "%s"; %s`, dir, inner)
}

// EncodeClaudeProjectDir converts a local directory path to Claude Code's ~/.claude/projects/<name> slug.
// Non-alphanumeric characters (except '-') are replaced with '-'.
func EncodeClaudeProjectDir(dir string) string {
	cleaned := strings.TrimRight(dir, `\/`)
	return reEncodeNonAlnum.ReplaceAllString(cleaned, "-")
}
