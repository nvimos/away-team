package scenario

import (
	"os"
	"strings"
	"testing"

	"away/internal/job"
)

// healingScheduler models a task whose action exe is missing; Enable
// re-registers it from this binary (the TASK-365 repair path).
type healingScheduler struct {
	exists    bool
	enabled   bool
	exe       string
	actionExe string
	enabledBy int
}

func (h *healingScheduler) Enable() error {
	h.enabledBy++
	h.exists = true
	h.enabled = true
	h.exe, _ = os.Executable()
	h.actionExe = ""
	return nil
}
func (h *healingScheduler) Disable() error { h.enabled = false; return nil }
func (h *healingScheduler) Status() (job.TaskStatus, error) {
	return job.TaskStatus{Exists: h.exists, Enabled: h.enabled}, nil
}
func (h *healingScheduler) RegisteredExe() string { return h.exe }
func (h *healingScheduler) ActionExe() string     { return h.actionExe }

// TASK-366 scenario 10: a scheduled task action naming a missing exe is
// warned in list and info, and the enable path repairs it.
func TestScenarioTaskMissingExe(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := New(t)
	h := &healingScheduler{
		exists:    true,
		enabled:   true,
		exe:       self,
		actionExe: `C:\missing\away-tick-hidden.exe`,
	}
	s.Scheduler = h
	want := "warning: task action exe does not exist: C:/missing/away-tick-hidden.exe"

	_, out, _ := s.CLI("list")
	if !strings.Contains(out, want) {
		t.Fatalf("list does not warn about the missing action exe:\n%s", out)
	}
	_, info, _ := s.CLI("info")
	if !strings.Contains(info, want) {
		t.Fatalf("info does not warn about the missing action exe:\n%s", info)
	}

	// `away enable` re-registers from this binary and clears the drift.
	if code, out, errw := s.CLI("enable"); code != 0 {
		t.Fatalf("enable exit %d out %q stderr %q", code, out, errw)
	}
	if h.enabledBy != 1 || h.actionExe != "" {
		t.Fatalf("enable did not repair the scheduler: %+v", h)
	}
	_, out, _ = s.CLI("list")
	if strings.Contains(out, "task action exe does not exist") {
		t.Fatalf("list still warns after enable:\n%s", out)
	}
	_, info, _ = s.CLI("info")
	if strings.Contains(info, "task action exe does not exist") {
		t.Fatalf("info still warns after enable:\n%s", info)
	}
}
