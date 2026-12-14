package rc

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFindLatestUserSessionGUID(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(t.TempDir(), "my-app")
	projDir := filepath.Join(root, EncodeClaudeProjectDir(targetDir))
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	oldGUID := "11111111-1111-1111-1111-111111111111"
	newUserGUID := "22222222-2222-2222-2222-222222222222"
	newestEmptySysGUID := "33333333-3333-3333-3333-333333333333"
	zeroByteGUID := "44444444-4444-4444-4444-444444444444"

	writeFile := func(name, content string, mtime time.Time) {
		p := filepath.Join(projDir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now()
	writeFile(oldGUID+".jsonl", `{"type":"user","content":"first"}`+"\n", now.Add(-3*time.Hour))
	writeFile(newUserGUID+".jsonl", "{\"type\":\"system\"}\n{\"type\": \"user\", \"content\": \"latest real turn\"}\n", now.Add(-2*time.Hour))
	writeFile(newestEmptySysGUID+".jsonl", `{"type":"system","subtype":"init"}`+"\n", now.Add(-1*time.Hour))
	writeFile(zeroByteGUID+".jsonl", "", now)
	writeFile("not-a-guid.jsonl", `{"type":"user"}`+"\n", now)
	writeFile("notes.txt", `{"type":"user"}`+"\n", now)

	got, err := FindLatestUserSessionGUID(root, targetDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != newUserGUID {
		t.Fatalf("FindLatestUserSessionGUID = %q, want %q", got, newUserGUID)
	}

	// Non-existent project directory should gracefully return empty string without error.
	got, err = FindLatestUserSessionGUID(root, filepath.Join(t.TempDir(), "unknown-project"))
	if err != nil || got != "" {
		t.Fatalf("expected empty result for unknown dir, got (%q, %v)", got, err)
	}

	// Empty inputs should return ("", nil).
	got, err = FindLatestUserSessionGUID("", targetDir)
	if err != nil || got != "" {
		t.Fatalf("expected empty result for empty root, got (%q, %v)", got, err)
	}
}
