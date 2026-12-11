package rc

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TranscriptCandidate describes a discovered Claude Code session transcript file.
type TranscriptCandidate struct {
	SessionID string
	Path      string
	ModTime   time.Time
}

// FindLatestUserSessionGUID searches `<claudeProjectsRoot>/<encodedDir>/*.jsonl` for the most recently
// modified session transcript that contains at least one user message (`"type":"user"`).
// Returns ("", nil) when no matching transcript exists.
func FindLatestUserSessionGUID(claudeProjectsRoot, targetDir string) (string, error) {
	if claudeProjectsRoot == "" || targetDir == "" {
		return "", nil
	}
	encoded := EncodeClaudeProjectDir(targetDir)
	projDir := filepath.Join(claudeProjectsRoot, encoded)

	entries, err := os.ReadDir(projDir)
	if err != nil {
		// Try case-insensitive fallback on the directory name inside claudeProjectsRoot.
		parentEntries, perr := os.ReadDir(claudeProjectsRoot)
		if perr != nil {
			return "", nil
		}
		found := ""
		for _, pe := range parentEntries {
			if pe.IsDir() && strings.EqualFold(pe.Name(), encoded) {
				found = filepath.Join(claudeProjectsRoot, pe.Name())
				break
			}
		}
		if found == "" {
			return "", nil
		}
		projDir = found
		entries, err = os.ReadDir(projDir)
		if err != nil {
			return "", nil
		}
	}

	var candidates []TranscriptCandidate
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".jsonl") {
			continue
		}
		stem := name[:len(name)-len(".jsonl")]
		if !IsValidGUID(stem) {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil || info.Size() == 0 {
			continue
		}
		candidates = append(candidates, TranscriptCandidate{
			SessionID: stem,
			Path:      filepath.Join(projDir, name),
			ModTime:   info.ModTime(),
		})
	}

	// Newest modified first; tie-break by session ID descending for determinism.
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].ModTime.Equal(candidates[j].ModTime) {
			return candidates[i].ModTime.After(candidates[j].ModTime)
		}
		return candidates[i].SessionID > candidates[j].SessionID
	})

	for _, c := range candidates {
		hasUser, rerr := transcriptHasUserTurn(c.Path)
		if rerr == nil && hasUser {
			return c.SessionID, nil
		}
	}
	return "", nil
}

func transcriptHasUserTurn(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, `"type":"user"`) || strings.Contains(line, `"type": "user"`) {
			return true, nil
		}
	}
	return false, sc.Err()
}
