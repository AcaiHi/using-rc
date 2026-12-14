# using-rc (`rcctl`): Launch and Manage Claude Code Remote Control Cleanly in Windows Terminal

[![CI](https://github.com/AcaiHi/using-rc/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-rc/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-rc)](https://github.com/AcaiHi/using-rc/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

[繁體中文](README.md) | **English**

Asking an AI agent on Windows to spin up Claude Code Remote Control sessions (so you can continue from `claude.ai/code` or your phone) sounds simple until you hit the real-world edges: spawning `claude remote-control` inside a background shell gets mass-killed by the low-memory reaper; hand-rolling `wt new-tab` leaks the caller's `CLAUDE*` variables and `NO_COLOR=1` into the new tab, hijacking its title and turning the UI monochrome; killing `pwsh` leaves dead tabs behind; and reopening an offline RC without `--resume` drops your prior conversation context.

This repository packages a **zero-runtime-dependency pure-Go Win32 CLI (`rcctl`)** and an **Agent Skill**: it opens clean Windows Terminal tabs, strips transient inherited variables while respecting persistent Registry entries, automatically finds the latest user-turn session GUID with `--auto-resume`, verifies the live process tree via native Win32 PEB inspection, and closes sessions gracefully without leaving dead tabs.

**Contents**: [What It Does](#what-it-does) · [How It Works](#how-it-works) · [From PowerShell to Pure Go](#from-powershell-to-pure-go) · [Benchmarks](#benchmarks) · [CLI Quick Reference](#cli-quick-reference) · [FAQ](#faq) · [Project Layout](#project-layout) · [Installation](#installation) · [Changelog](CHANGELOG.md)

---

## What It Does

| What you want | Just ask your agent |
|---|---|
| Open an RC in a repo or git worktree | "Open an RC in `worktrees/rc-api` named `my-app api` with `--rc`" |
| Audit running RCs and free memory | "List all running RCs on this machine and check free memory" |
| Diagnose why an RC went offline | "The RC you opened earlier went offline, can you check why?" |
| Reopen and pick up where you left off | "Reopen that offline RC and resume the previous conversation" |
| Close a tab cleanly without dead panes | "Close the `my-app api` RC" |
| Check Windows Terminal & desktop readiness | "Run `rcctl doctor` to verify desktop and terminal readiness" |

> **Scope boundary**: This skill strictly manages local Claude Code CLI Remote Control tabs hosted by Windows Terminal. Non-interactive multi-agent CLI orchestration, remote SSH host administration, and Antigravity (`agy --remote-control`) mobile or WebRTC disconnect diagnostics are outside the scope of this tool.

---

## How It Works

![using-rc (rcctl) Preflight, Launch, and Lifecycle Flow](docs/diagrams/architecture-en.png)

> Architecture diagram compiled from declarative YAML by the native Go tool `actflow` ([view pure-vector SVG](docs/diagrams/architecture-en.svg) | [YAML source](docs/diagrams/architecture-en.yaml)).

`rcctl` enforces a three-phase pipeline inside a single native binary:

1. **Validation and Win32 Preflight (Sub-millisecond Fail-Fast)**:
   - Rejects characters that break `wt.exe` parsing or quoting (`;`, `'`, `"`, drive roots) along with malformed GUIDs or invalid `--permission-mode` values.
   - Queries physical RAM directly via `GlobalMemoryStatusEx` and refuses to launch below 2048 MB unless `--force` is explicitly approved.
   - Checks `GetProcessWindowStation`, `GetThreadDesktop`, and `EnumWindows` to detect isolated non-interactive desktops (such as sandboxed `exebox-*` desktops or Session 0). When `wt.exe -w 0` cannot reach the user's desktop terminal, `rcctl open` **exits immediately with code 8 and prints a paste-ready command** instead of silently hanging for 20 seconds.
   - With `--auto-resume`, scans `~/.claude/projects/<encoded-dir>/*.jsonl`, ignores empty/system-only files, and picks the most recent GUID containing a `"type":"user"` turn.
2. **Environment Sanitization and Tab Launch**:
   - Inspects Windows Registry (`HKCU\Environment` and `HKLM\...\Environment`) so persistent user/machine settings stay intact while transient `CLAUDE*`, `NO_COLOR`, `FORCE_COLOR`, `TERM`, `COLORTERM`, `WT_SESSION`, and `WT_PROFILE_ID` entries are stripped.
   - Launches `claude -n '<Name>' --remote-control '<Name>' ; exit 0` in Windows Terminal so the tab title matches the RC name and exiting `claude` closes the tab cleanly under `closeOnExit=graceful`.
3. **Remote PEB Verification and Safe Shutdown**:
   - Replaces slow WMI/CIM (`Get-CimInstance Win32_Process`) with `CreateToolhelp32Snapshot` + `NtQueryInformationProcess` + `ReadProcessMemory` to read remote PEB `CommandLine`, matching both **unquoted** (`--remote-control api-refactor`) and **quoted** (`--remote-control "my-app api"`) names accurately.
   - Walks up to 8 ancestor levels (tolerating `OpenConsole.exe` / `conhost.exe` hops) to verify `WindowsTerminal.exe` hosting; `close` also protects a 12-level self-ancestor set so it never terminates the caller's own session tree.

---

## From PowerShell to Pure Go

Every safeguard in `rcctl` traces directly back to a real-world failure mode:

| Incident Observed | Root Cause | Resolution (Version) |
|---|---|---|
| **7 RCs killed in the same second** | Background shell RCs were swept by the low-memory reaper while the parent session was idle | Host each RC in its own `WindowsTerminal.exe` tab (`v0.1.0`) |
| **Wrong tab titles, monochrome UI, dead tabs** | `wt.exe` inherited `CLAUDE*` and `NO_COLOR=1`; killing `pwsh` returned non-zero under `closeOnExit=graceful` | Registry-aware env sanitization + `; exit 0` wrapper + stop only `claude.exe` (`v0.1.0`) |
| **3 consecutive false exit 5 timeouts on no-space names** | PowerShell omits double quotes on single-token Win32 args (`--remote-control api-refactor`), breaking legacy `.Contains("--remote-control \"$Name\"")` | Unified regex matching double-quoted, single-quoted, and unquoted Win32 command lines (`v0.2.0` / `v1.0.0`) |
| **`pwsh -File ~/.claude/...` failed immediately** | `pwsh.exe -File` does not expand `~` | Fixed path guidance and replaced scripts with native `rcctl.exe` (`v0.2.0` / `v1.0.0`) |
| **20-second silent hang in isolated agent desktop** | `wt.exe -w 0` could not cross desktop isolation boundaries | Sub-millisecond Win32 desktop preflight returning exit 8 + manual command (`v1.0.0`) |
| **Reopened RCs forgot prior conversation** | Manual `.jsonl` scanning for `--resume` GUID was tedious and skipped | Built-in `--auto-resume` transcript discovery (`v1.0.0`) |

See [CHANGELOG.md](CHANGELOG.md) for the full PowerShell-to-Go architectural rationale and [evals/eval-record.json](evals/eval-record.json) for baseline vs. candidate evidence.

---

## Benchmarks

Measured with `go test -run=^$ -bench=. -benchmem ./internal/rc` on `windows/amd64` (Intel Core i7-14700F, Go 1.24). Total statement coverage is **86.3%** (`src` 94.3% / `internal/rc` 84.1%), passing `go test -race` on both Ubuntu and Windows CI:

| Benchmark | Time / op | Bytes / op | Allocs / op | Workload |
|---|---:|---:|---:|---|
| `BenchmarkParseRCName` | **257.9 ns/op** | 128 B/op | 2 allocs/op | Parse quoted & unquoted Win32 command lines |
| `BenchmarkFindRCSessions_1000Procs` | **37.0 us/op** | 201 KB/op | 21 allocs/op | Scan 1,000 processes and classify all 4 host types |
| `BenchmarkFilterCloseTargets_1000Procs` | **33.3 us/op** | 201 KB/op | 13 allocs/op | Match WT targets across 1,000 processes with self-tree guard |
| `BenchmarkFilterInheritedEnv` | **4.3 us/op** | 903 B/op | 1 alloc/op | Sanitize 54 inherited environment variables |
| `BenchmarkFindLatestUserSessionGUID` | **428.8 us/op** | 358 KB/op | 127 allocs/op | Scan 20 `.jsonl` transcripts to find latest user turn GUID |

---

## CLI Quick Reference

```powershell
# 1. Check environment readiness (supports --json)
rcctl doctor

# 2. List all active Claude RC sessions (supports --json)
rcctl list

# 3. Open a new Windows Terminal RC tab
rcctl open --dir "C:\work\my-app" --name "my-app api" --auto-resume
rcctl open --dir "C:\work\my-app" --name "api-refactor" --permission-mode auto --wait 25
rcctl open --dir "C:\work\my-app" --name "hotfix" --resume 12345678-1234-5678-9abc-1234567890ab

# 4. Preview and close Windows Terminal RC tabs
rcctl close --name "my-app api" --dry-run
rcctl close --name "my-app api"
rcctl close --name "my-app" --partial --all
rcctl close --id 34012

# 5. Print version metadata
rcctl --version
```

---

## FAQ

**Q: Why does `rcctl open` return exit code 8 inside some sandboxed agent terminals?**
Windows isolates non-interactive or sandboxed desktops from your foreground `WindowsTerminal.exe`. Rather than attempting to bypass OS isolation or hanging 20 seconds, `rcctl` fails fast in milliseconds and prints a clean single-line `Set-Location ...; claude -n '...' --remote-control '...'` command you can paste directly into your terminal.

**Q: Does `rcctl` build and run on Linux / macOS?**
Yes—4-platform cross-compilation and all offline unit tests pass on Linux, macOS, and Windows. Live terminal/process actions (`open`/`list`/`close`) rely on Windows Terminal and Win32 APIs, so invoking them on non-Windows platforms exits cleanly with code 3 and an explanatory message.

**Q: Why can't two `claude remote-control` servers share one folder?**
Server-mode `claude remote-control` enforces a single server per directory (a second one exits with code 69). When running multiple parallel module RCs on one repository, create one git worktree per RC.

---

## Project Layout

```text
using-rc/
├── SKILL.md                          # Agent Skill definition and workflow
├── README.md                         # Traditional Chinese documentation
├── README.en.md                      # English documentation
├── CHANGELOG.md                      # Release history and refactoring trade-offs
├── LICENSE                           # MIT License
├── docs/diagrams/
│   ├── architecture-zh.{yaml,svg,png}# Chinese UML activity diagram (actflow v1.1.0)
│   └── architecture-en.{yaml,svg,png}# English UML activity diagram (actflow v1.1.0)
├── reference/
│   └── wt-internals.md               # Windows Terminal pitfalls & Win32 PEB notes
├── evals/
│   ├── evals.json                    # Positive & negative trigger evaluation suite
│   └── eval-record.json              # Empirical Baseline vs. Candidate record
├── src/
│   ├── go.mod / go.sum               # Go 1.24 module (only golang.org/x/sys)
│   ├── main.go / main_test.go        # CLI dispatcher and integration tests
│   └── internal/rc/                  # Parser, process tree, env filter, transcript scanner, Win32 backend
└── .github/workflows/
    ├── ci.yml                        # Ubuntu + Windows race tests and 4-platform cross-compile
    └── release.yml                   # Tag-driven 4-platform release binaries + SHA256 checksums
```

---

## Installation

### Option 1: Download Prebuilt Binary from GitHub Releases and Add to `PATH`

Grab `rcctl-<tag>-windows-amd64.exe` (with `checksums.txt`) from the [Releases page](https://github.com/AcaiHi/using-rc/releases), rename it to `rcctl.exe`, and place it in any directory on your `PATH` (for example `%USERPROFILE%\bin` or `~/.local/bin`).

### Option 2: Build from Source into `PATH` (Go 1.24+)

```powershell
git clone https://github.com/AcaiHi/using-rc.git
cd using-rc/src
# Install directly into GOPATH/bin (ensure $(go env GOPATH)\bin is on your PATH)
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)\bin\rcctl.exe" .
rcctl doctor
```

### Install as an Agent Skill

Place this repository in your Agent skills directory, ensure `rcctl` is available on `PATH`, and ask your agent in plain language to open, list, diagnose, or close RC tabs.

---

## License

Released under the [MIT License](LICENSE).
