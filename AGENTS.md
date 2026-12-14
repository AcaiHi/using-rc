# AGENTS.md — using-rc

## Mission & Scope
- Single responsibility: open, list, auto-resume, and cleanly close interactive Claude Code Remote Control tabs via `rcctl`.
- Core deliverables: `rcctl` Go CLI (`src/`), `SKILL.md`, `reference/`, bilingual docs, and `actflow` diagrams.
- Source of truth: modify Win32/WT/PEB session management in `src/` and lifecycle rules in `SKILL.md`; keep `evals/eval-record.json` current.

## Non-Goals (Out of Scope)
- Do not run non-interactive `-p` agent invocations (use `calling-agents`) or manage remote SSH hosts.
- Do not troubleshoot mobile/WebRTC disconnects for `agy --remote-control` or launch RC inside background shells.
- Move Windows Terminal command-line internals and diagnostic recipes to `reference/` instead of bloating `SKILL.md`.

## Engineering & Hygiene Red Lines
- Run `go vet ./...` and `go test -race -count=1 ./...` in `src/` before pushing.
- Run `skill-lint check . --profile oss-skill --git-log --strict` (zero Emoji, zero PII, zero `Co-Authored-By`).
- Never push binaries or machine-local paths; keep `SKILL.md` concise and `PATH`-based.
