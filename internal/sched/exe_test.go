package sched

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A test build in the temp folder must never become the scheduled binary
// (D54): no PowerShell script may even be generated for it.
func TestEnableRefusesTempExe(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "away.exe")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &fakePS{}
	err := (&Task{ExePath: exe, PS: f}).Enable()
	if !errors.Is(err, ErrTempExe) {
		t.Fatalf("err %v, want ErrTempExe", err)
	}
	if len(f.scripts) != 0 {
		t.Fatalf("scripts were run: %v", f.scripts)
	}
}

func TestStatusReadsRegisteredExe(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"\\nvimos-away-team\\alice\\|away-tick\n", "EXISTS=yes\r\nSTATE=Ready\r\nEXE=\"C:\\old dir\\away.exe\"\r\nWAKE=True\r\n"}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil || !ts.Exists || !ts.Enabled || !ts.WakeToRun {
		t.Fatalf("status %+v err %v", ts, err)
	}
	if got := task.RegisteredExe(); got != `C:\old dir\away.exe` {
		t.Fatalf("RegisteredExe %q", got)
	}
}
