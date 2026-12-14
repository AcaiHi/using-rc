package rc

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildSyntheticProcessTree(n int) []ProcessInfo {
	procs := make([]ProcessInfo, 0, n+4)
	procs = append(procs,
		ProcessInfo{PID: 10, PPID: 1, Name: "WindowsTerminal.exe"},
		ProcessInfo{PID: 11, PPID: 10, Name: "OpenConsole.exe"},
		ProcessInfo{PID: 12, PPID: 11, Name: "pwsh.exe"},
		ProcessInfo{PID: 13, PPID: 12, Name: "claude.exe", CommandLine: `claude.exe -n api-refactor --remote-control api-refactor`, WorkingSetMB: 290},
	)
	for i := 0; i < n; i++ {
		pid := uint32(1000 + i)
		procs = append(procs, ProcessInfo{
			PID:  pid,
			PPID: 1,
			Name: "svchost.exe",
		})
	}
	return procs
}

func BenchmarkParseRCName(b *testing.B) {
	cmd := `"C:\Users\<user>\.local\bin\claude.exe" --resume 12345678-1234-5678-9abc-1234567890ab -n "my-app api" --remote-control "my-app api"`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := ParseRCName(cmd); got != "my-app api" {
			b.Fatalf("unexpected %q", got)
		}
	}
}

func BenchmarkFindRCSessions_1000Procs(b *testing.B) {
	procs := buildSyntheticProcessTree(1000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := FindRCSessions(procs)
		if len(res) != 1 {
			b.Fatalf("expected 1 session, got %d", len(res))
		}
	}
}

func BenchmarkFilterCloseTargets_1000Procs(b *testing.B) {
	procs := buildSyntheticProcessTree(1000)
	opts := CloseOptions{Name: "api-refactor"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		targets := FilterCloseTargets(procs, 99999, opts)
		if len(targets) != 1 {
			b.Fatalf("expected 1 target, got %d", len(targets))
		}
	}
}

func BenchmarkFilterInheritedEnv(b *testing.B) {
	env := make([]string, 0, 60)
	for i := 0; i < 50; i++ {
		env = append(env, fmt.Sprintf("APP_VAR_%d=value_%d", i, i))
	}
	env = append(env,
		"CLAUDE_CODE_BRIDGE_SESSION_ID=123",
		"CLAUDE_CODE_CHILD_SESSION=1",
		"NO_COLOR=1",
		"WT_SESSION=abc",
	)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = FilterInheritedEnv(env, nil)
	}
}

func BenchmarkFindLatestUserSessionGUID(b *testing.B) {
	root := b.TempDir()
	target := filepath.Join(root, "bench-app")
	projDir := filepath.Join(root, EncodeClaudeProjectDir(target))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < 20; i++ {
		guid := fmt.Sprintf("00000000-0000-0000-0000-%012d", i)
		p := filepath.Join(projDir, guid+".jsonl")
		body := `{"type":"system"}` + "\n"
		if i == 15 {
			body += `{"type":"user","content":"resume me"}` + "\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		tm := now.Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, tm, tm)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := FindLatestUserSessionGUID(root, target)
		if err != nil || got != "00000000-0000-0000-0000-000000000015" {
			b.Fatalf("unexpected (%q, %v)", got, err)
		}
	}
}
