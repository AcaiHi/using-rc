package rc

import (
	"strings"
	"testing"
)

func TestParseRCName(t *testing.T) {
	cases := []struct {
		name    string
		cmdLine string
		want    string
	}{
		{
			name:    "unquoted no-space name (regression for PR #2 / Issue #1)",
			cmdLine: `"C:\Users\dev\.local\bin\claude.exe" -n api-refactor --remote-control api-refactor`,
			want:    "api-refactor",
		},
		{
			name:    "double-quoted name with spaces",
			cmdLine: `claude.exe -n "my-app api refactor" --remote-control "my-app api refactor"`,
			want:    "my-app api refactor",
		},
		{
			name:    "single-quoted CJK name",
			cmdLine: `claude.exe -n '核心模組 重構' --remote-control '核心模組 重構'`,
			want:    "核心模組 重構",
		},
		{
			name:    "fallback to -n when --remote-control has no argument",
			cmdLine: `claude.exe -n fallback-tab --remote-control`,
			want:    "fallback-tab",
		},
		{
			name:    "fallback to --name with quotes",
			cmdLine: `claude.exe --name "named session" --remote-control`,
			want:    "named session",
		},
		{
			name:    "flag immediately after --remote-control yields empty",
			cmdLine: `claude.exe --remote-control --permission-mode auto`,
			want:    "",
		},
		{
			name:    "server mode without name",
			cmdLine: `"C:\Users\dev\.local\bin\claude.exe" remote-control`,
			want:    "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseRCName(tc.cmdLine)
			if got != tc.want {
				t.Fatalf("ParseRCName(%q) = %q, want %q", tc.cmdLine, got, tc.want)
			}
		})
	}
}

func TestIsRCCommandAndInteractive(t *testing.T) {
	if !IsRCCommand(`claude.exe --remote-control api`) {
		t.Fatal("expected interactive --remote-control to be RC command")
	}
	if !IsRCCommand(`claude.exe remote-control`) {
		t.Fatal("expected server mode remote-control to be RC command")
	}
	if IsRCCommand(`claude.exe --bg-pty-host \\.\pipe\cc --remote-control api`) {
		t.Fatal("expected --bg-pty-host to be excluded")
	}
	if IsRCCommand("") {
		t.Fatal("empty command line must return false")
	}
	if IsInteractiveRCCommand(`claude.exe remote-control`) {
		t.Fatal("server mode must not match IsInteractiveRCCommand")
	}
	if !IsInteractiveRCCommand(`claude.exe -n test --remote-control test`) {
		t.Fatal("expected --remote-control to match IsInteractiveRCCommand")
	}
}

func TestValidateOpenArgs(t *testing.T) {
	validGUID := "12345678-1234-5678-9abc-1234567890ab"

	t.Run("valid defaults", func(t *testing.T) {
		opts := OpenOptions{Dir: `/work/my-app/`, Name: "api-worker"}
		if err := ValidateOpenArgs(&opts); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if opts.Title != "RC-my-app" {
			t.Fatalf("expected default title RC-my-app, got %q", opts.Title)
		}
		if opts.WaitSec != 20 {
			t.Fatalf("expected default WaitSec 20, got %d", opts.WaitSec)
		}
	})

	t.Run("valid resume and permission mode", func(t *testing.T) {
		opts := OpenOptions{
			Dir:            `/work/my-app`,
			Name:           "api worker",
			Title:          "Custom",
			Resume:         validGUID,
			PermissionMode: "auto",
			WaitSec:        15,
		}
		if err := ValidateOpenArgs(&opts); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	badCases := []struct {
		name string
		opts OpenOptions
	}{
		{"missing dir", OpenOptions{Name: "a"}},
		{"missing name", OpenOptions{Dir: "/work/a"}},
		{"semicolon in name", OpenOptions{Dir: "/work/a", Name: "a;b"}},
		{"single quote in name", OpenOptions{Dir: "/work/a", Name: "a'b"}},
		{"double quote in name", OpenOptions{Dir: "/work/a", Name: `a"b`}},
		{"semicolon in title", OpenOptions{Dir: "/work/a", Name: "ok", Title: "t;1"}},
		{"double quote in title", OpenOptions{Dir: "/work/a", Name: "ok", Title: `t"1`}},
		{"drive root C:\\", OpenOptions{Dir: `C:\`, Name: "ok"}},
		{"drive root D:", OpenOptions{Dir: `D:`, Name: "ok"}},
		{"invalid GUID", OpenOptions{Dir: "/work/a", Name: "ok", Resume: "not-a-guid"}},
		{"invalid permission mode", OpenOptions{Dir: "/work/a", Name: "ok", PermissionMode: "sudo"}},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.opts
			err := ValidateOpenArgs(&o)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			ee, ok := err.(*ExitErr)
			if !ok || ee.Code != ExitBadArg {
				t.Fatalf("expected ExitBadArg, got %v", err)
			}
		})
	}
}

func TestCommandBuildersAndEncoding(t *testing.T) {
	guid := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	inner := BuildInnerCommand("my-app api", guid, "auto")
	wantInner := "claude --resume aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee -n 'my-app api' --remote-control 'my-app api' --permission-mode auto"
	if inner != wantInner {
		t.Fatalf("BuildInnerCommand = %q, want %q", inner, wantInner)
	}

	wtCmd := BuildWTCommandLine(`C:\WindowsApps\wt.exe`, `D:\work\my-app`, "RC-my-app", inner)
	if !strings.Contains(wtCmd, `\; exit 0`) || !strings.Contains(wtCmd, `-w 0 new-tab`) {
		t.Fatalf("unexpected WT command line: %q", wtCmd)
	}

	manual := BuildManualFallbackCommand(`D:\work\my-app`, "api", "", "")
	if !strings.Contains(manual, `Set-Location -LiteralPath "D:\work\my-app"`) || !strings.Contains(manual, `claude -n 'api' --remote-control 'api'`) {
		t.Fatalf("unexpected manual fallback: %q", manual)
	}

	if got := EncodeClaudeProjectDir(`D:\Project\my_app.v2\`); got != "D--Project-my-app-v2" {
		t.Fatalf("EncodeClaudeProjectDir = %q, want %q", got, "D--Project-my-app-v2")
	}
}
