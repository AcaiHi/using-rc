//go:build !windows

package rc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// StubBackend provides graceful degradation on non-Windows platforms.
type StubBackend struct{}

// NewBackend returns the platform-native Backend.
func NewBackend() Backend { return &StubBackend{} }

func (s *StubBackend) Supported() bool { return false }

func (s *StubBackend) SelfPID() uint32 { return uint32(os.Getpid()) }

func (s *StubBackend) Sleep(d time.Duration) { time.Sleep(d) }

func (s *StubBackend) Now() time.Time { return time.Now() }

func (s *StubBackend) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (s *StubBackend) ClaudeProjectsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects") // skill-lint:allow:no-hardcoded-engine-dir
}

func (s *StubBackend) ListProcesses() ([]ProcessInfo, error) {
	return nil, errors.New("process enumeration requires Windows")
}

func (s *StubBackend) GetMemory() (MemoryInfo, error) {
	return MemoryInfo{}, errors.New("memory query requires Windows")
}

func (s *StubBackend) CheckInteractiveDesktop(_ []ProcessInfo) DesktopInfo {
	return DesktopInfo{Interactive: false, Reason: "not running on Windows"}
}

func (s *StubBackend) IsPersistentEnv(_ string) bool { return false }

func (s *StubBackend) LaunchWT(_, _, _, _ string, _ []string) error {
	return errors.New("launching Windows Terminal requires Windows")
}

func (s *StubBackend) TerminateProcess(_ uint32) error {
	return errors.New("terminating Windows processes requires Windows")
}
