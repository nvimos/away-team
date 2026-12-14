//go:build windows

package main

import (
	"os"
	"testing"
)

// The launcher starts a real process, waits for it and reports its
// exit code, so the scheduled task's LastTaskResult reflects the tick's
// own result. The no-window flags (CREATE_NO_WINDOW + SW_HIDE) are
// exercised by the launcher probe recorded with TASK-341, not by this
// fast test.
func TestRunHiddenWaitsAndReturnsExitCode(t *testing.T) {
	comspec := os.Getenv("ComSpec")
	if comspec == "" {
		t.Skip("ComSpec is not set")
	}
	code, err := runHidden([]string{comspec, "/c", "exit 7"})
	if err != nil {
		t.Fatalf("runHidden: %v", err)
	}
	if code != 7 {
		t.Fatalf("exit code %d, want 7", code)
	}
}

// A missing program is reported as an error (exit 1 in main), never as
// a silent success: Task Scheduler then shows a failed last result.
func TestRunHiddenMissingProgram(t *testing.T) {
	if _, err := runHidden([]string{`C:\no\such\program-341.exe`}); err == nil {
		t.Fatal("runHidden of a missing program should fail")
	}
}
