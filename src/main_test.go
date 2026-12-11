package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/AcaiHi/using-rc/src/internal/rc"
)

func TestVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"--version"}, rc.NewBackend(), &out, &errBuf)
	if code != rc.ExitOK {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if !strings.Contains(out.String(), "rcctl ") {
		t.Fatalf("unexpected version output: %q", out.String())
	}

	out.Reset()
	code = run([]string{"unknown-cmd"}, rc.NewBackend(), &out, &errBuf)
	if code != rc.ExitBadArg {
		t.Fatalf("expected exit %d for unknown command, got %d", rc.ExitBadArg, code)
	}
}
