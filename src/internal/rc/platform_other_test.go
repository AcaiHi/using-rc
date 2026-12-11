//go:build !windows

package rc

import "testing"

func TestStubBackendDegradation(t *testing.T) {
	b := NewBackend()
	if b.Supported() {
		t.Fatal("StubBackend must report Supported() == false")
	}
	if b.SelfPID() == 0 {
		t.Fatal("expected non-zero SelfPID")
	}
	if _, err := b.ListProcesses(); err == nil {
		t.Fatal("expected ListProcesses error on non-Windows")
	}
	if _, err := b.GetMemory(); err == nil {
		t.Fatal("expected GetMemory error on non-Windows")
	}
	if d := b.CheckInteractiveDesktop(nil); d.Interactive {
		t.Fatal("expected Interactive == false on non-Windows")
	}
	if b.IsPersistentEnv("PATH") {
		t.Fatal("expected IsPersistentEnv == false on non-Windows")
	}
	if err := b.LaunchWT("wt", ".", "t", "cmd", nil); err == nil {
		t.Fatal("expected LaunchWT error on non-Windows")
	}
	if err := b.TerminateProcess(1); err == nil {
		t.Fatal("expected TerminateProcess error on non-Windows")
	}
}
