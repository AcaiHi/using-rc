package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/AcaiHi/using-rc/src/internal/rc"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(run(os.Args[1:], rc.NewBackend(), os.Stdout, os.Stderr))
}

func run(args []string, backend rc.Backend, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return rc.ExitOK
	}

	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "rcctl %s (commit %s, built %s)\n", version, commit, date)
		return rc.ExitOK
	case "help", "--help", "-h":
		printUsage(stdout)
		return rc.ExitOK
	case "list":
		return cmdList(args[1:], backend, stdout, stderr)
	case "open":
		return cmdOpen(args[1:], backend, stdout, stderr)
	case "close":
		return cmdClose(args[1:], backend, stdout, stderr)
	case "doctor":
		return cmdDoctor(args[1:], backend, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "rcctl: unknown subcommand %q\n\n", args[0])
		printUsage(stderr)
		return rc.ExitBadArg
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `rcctl - Windows Terminal Remote Control manager for Claude Code

Usage:
  rcctl open   --dir <path> --name <rc-name> [--title <tab-title>] [--resume <guid> | --auto-resume]
               [--permission-mode <mode>] [--wait <sec>] [--force] [--skip-desktop-check] [--json]
  rcctl list   [--json]
  rcctl close  (--id <pid> | --name <rc-name> [--partial]) [--all] [--dry-run] [--json]
  rcctl doctor [--json]
  rcctl version

Exit codes:
  0 ok, 1 runtime error, 2 bad argument, 3 missing dependency (wt.exe),
  4 low free memory (< 2048 MB), 5 process did not appear or not hosted by Windows Terminal,
  6 no matching RC, 7 ambiguous match without --all, 8 non-interactive isolated desktop.`)
}

func exitCodeOf(err error) int {
	var ee *rc.ExitErr
	if errors.As(err, &ee) {
		return ee.Code
	}
	return rc.ExitError
}

func writeJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return rc.ExitError
	}
	return rc.ExitOK
}

func cmdList(args []string, backend rc.Backend, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return rc.ExitBadArg
	}

	sessions, mem, err := rc.RunList(backend)
	if err != nil {
		fmt.Fprintf(stderr, "rcctl list: %v\n", err)
		return exitCodeOf(err)
	}

	if *asJSON {
		return writeJSON(stdout, map[string]any{
			"sessions": sessions,
			"free_mb":  mem.FreeMB,
			"total_mb": mem.TotalMB,
		})
	}

	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "PID\tHOST\tMB\tSTARTED\tNAME")
	for _, s := range sessions {
		fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\n", s.PID, s.Host, s.MB, s.Started, s.Name)
	}
	tw.Flush()
	fmt.Fprintf(stdout, "FreeMB=%d / TotalMB=%d\n", mem.FreeMB, mem.TotalMB)
	return rc.ExitOK
}

func cmdOpen(args []string, backend rc.Backend, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts rc.OpenOptions
	fs.StringVar(&opts.Dir, "dir", "", "working directory for the RC session")
	fs.StringVar(&opts.Name, "name", "", "Remote Control display name")
	fs.StringVar(&opts.Title, "title", "", "initial Windows Terminal tab title (default RC-<dirname>)")
	fs.StringVar(&opts.Resume, "resume", "", "session GUID to resume")
	fs.BoolVar(&opts.AutoResume, "auto-resume", false, "automatically locate and resume latest session with user messages")
	fs.StringVar(&opts.PermissionMode, "permission-mode", "", "Claude Code --permission-mode value")
	fs.IntVar(&opts.WaitSec, "wait", 20, "seconds to wait for claude process to appear")
	fs.BoolVar(&opts.Force, "force", false, "bypass low free memory guard")
	fs.BoolVar(&opts.SkipDesktopCheck, "skip-desktop-check", false, "bypass interactive desktop preflight")
	fs.BoolVar(&opts.JSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return rc.ExitBadArg
	}

	res, err := rc.RunOpen(backend, opts)
	if err != nil {
		fmt.Fprintf(stderr, "rcctl open: %v\n", err)
		return exitCodeOf(err)
	}

	if opts.JSON {
		return writeJSON(stdout, res)
	}

	fmt.Fprintf(stdout, "Pid              : %d\n", res.PID)
	fmt.Fprintf(stdout, "Name             : %s\n", res.Name)
	fmt.Fprintf(stdout, "Dir              : %s\n", res.Dir)
	if res.Resume != "" {
		fmt.Fprintf(stdout, "Resume           : %s\n", res.Resume)
	}
	fmt.Fprintf(stdout, "Chain            : %s\n", res.Chain)
	fmt.Fprintf(stdout, "HostedByTerminal : %t\n", res.HostedByTerminal)
	fmt.Fprintf(stdout, "FreeMB           : %d\n", res.FreeMB)
	return rc.ExitOK
}

func cmdClose(args []string, backend rc.Backend, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("close", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts rc.CloseOptions
	var idVal uint
	fs.UintVar(&idVal, "id", 0, "PID of the claude.exe RC process to stop")
	fs.StringVar(&opts.Name, "name", "", "RC name to match (case-insensitive exact match unless --partial)")
	fs.BoolVar(&opts.All, "all", false, "allow closing multiple matched RC sessions")
	fs.BoolVar(&opts.Partial, "partial", false, "match --name as substring")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "preview targets without stopping processes")
	fs.BoolVar(&opts.JSON, "json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return rc.ExitBadArg
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "id" {
			opts.HasID = true
			opts.ID = uint32(idVal)
		}
	})

	targets, err := rc.RunClose(backend, opts)
	if err != nil {
		if exitCodeOf(err) == rc.ExitAmbiguousMatch && len(targets) > 0 {
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "PID\tNAME\tCMD")
			for _, t := range targets {
				fmt.Fprintf(tw, "%d\t%s\t%s\n", t.PID, t.Name, t.CommandLine)
			}
			tw.Flush()
		}
		fmt.Fprintf(stderr, "rcctl close: %v\n", err)
		return exitCodeOf(err)
	}

	if opts.JSON {
		return writeJSON(stdout, map[string]any{
			"dry_run": opts.DryRun,
			"targets": targets,
		})
	}

	for _, t := range targets {
		if opts.DryRun {
			fmt.Fprintf(stdout, "would stop claude %d: %s\n", t.PID, t.CommandLine)
			continue
		}
		note := ""
		if t.Legacy {
			note = " (legacy -NoExit tab: shell stays open at a prompt; close the tab by hand)"
		}
		fmt.Fprintf(stdout, "stopped claude %d: %s%s\n", t.PID, t.CommandLine, note)
	}
	return rc.ExitOK
}

func cmdDoctor(args []string, backend rc.Backend, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return rc.ExitBadArg
	}

	rep := rc.RunDoctor(backend)
	if *asJSON {
		writeJSON(stdout, rep)
		if !rep.OK {
			return rc.ExitError
		}
		return rc.ExitOK
	}

	fmt.Fprintf(stdout, "OS / Arch      : %s/%s (supported=%t)\n", rep.OS, rep.Arch, rep.Supported)
	if rep.Supported {
		fmt.Fprintf(stdout, "wt.exe         : %s\n", valueOrMissing(rep.WTPath))
		fmt.Fprintf(stdout, "pwsh           : %s\n", valueOrMissing(rep.PWSHPath))
		fmt.Fprintf(stdout, "claude         : %s\n", valueOrMissing(rep.ClaudePath))
		fmt.Fprintf(stdout, "Desktop        : interactive=%t (station=%s, desktop=%s, visible_windows=%d)\n",
			rep.Desktop.Interactive, rep.Desktop.WindowStation, rep.Desktop.DesktopName, rep.Desktop.VisibleWindows)
		fmt.Fprintf(stdout, "Memory         : FreeMB=%d / TotalMB=%d\n", rep.Memory.FreeMB, rep.Memory.TotalMB)
		fmt.Fprintf(stdout, "Active RCs     : %d total (%d hosted by Windows Terminal)\n", rep.ActiveRCCount, rep.TerminalRCCount)
	}
	if len(rep.Issues) > 0 {
		fmt.Fprintf(stdout, "Issues         :\n")
		for _, issue := range rep.Issues {
			fmt.Fprintf(stdout, "  - %s\n", strings.TrimSpace(issue))
		}
		return rc.ExitError
	}
	fmt.Fprintln(stdout, "Status         : OK")
	return rc.ExitOK
}

func valueOrMissing(s string) string {
	if s == "" {
		return "MISSING"
	}
	return s
}
