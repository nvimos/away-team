package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
)

type triggerScheduler struct {
	exists, enabled bool
	exe, actionExe  string
	interval        time.Duration
	args, user      string
	known           bool
}

func (s *triggerScheduler) Enable() error  { return nil }
func (s *triggerScheduler) Disable() error { return nil }
func (s *triggerScheduler) Status() (job.TaskStatus, error) {
	return job.TaskStatus{Exists: s.exists, Enabled: s.enabled}, nil
}
func (s *triggerScheduler) RegisteredExe() string { return s.exe }
func (s *triggerScheduler) ActionExe() string     { return s.actionExe }
func (s *triggerScheduler) TriggerInfo() (time.Duration, string, string, bool) {
	return s.interval, s.args, s.user, s.known
}

func validTriggerScheduler(t *testing.T) *triggerScheduler {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	user := os.Getenv("USERNAME")
	if user == "" {
		user = os.Getenv("USER")
	}
	return &triggerScheduler{
		exists: true, enabled: true, exe: self,
		interval: 15 * time.Minute, args: "tick-all", user: user, known: true,
	}
}

// TASK-367 scenario 11: disabled, wrong interval, wrong args, wrong user and
// active jobs left unticked past the interval each produce a warning in
// list and info.
func TestScenarioTriggerMisconfig(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*triggerScheduler)
		untick  bool
		warning string
	}{
		{"disabled", func(s *triggerScheduler) { s.enabled = false }, false, "warning: scheduled task is disabled: run away enable"},
		{"wrong interval", func(s *triggerScheduler) { s.interval = 5 * time.Minute }, false, "warning: task repeat interval is 5m, config says 15m: run away enable"},
		{"wrong args", func(s *triggerScheduler) { s.args = "wrong-arg" }, false, "warning: task action arguments are \"wrong-arg\", want \"tick-all\": run away enable"},
		{"wrong user", func(s *triggerScheduler) { s.user = `DOMAIN\someoneelse` }, false, `warning: task runs under user DOMAIN\someoneelse`},
		{"active job unticked past interval", func(s *triggerScheduler) {}, true, "warning: 1 active job has not been ticked for 12h (interval 15m)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New(t)
			s.Version = "v1.0.0-dev-gNEW"
			sched := validTriggerScheduler(t)
			tc.mutate(sched)
			s.Scheduler = sched
			if tc.untick {
				s.Add("all")
				logPath := filepath.Join(s.State, "away.log")
				line := "2026-12-16T00:00:00.000Z tick_start pid=1 away=v1.0.0-dev-gNEW\n"
				if err := os.WriteFile(logPath, []byte(line), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			_, out, _ := s.CLI("list")
			if !strings.Contains(out, tc.warning) {
				t.Fatalf("list lacks %q:\n%s", tc.warning, out)
			}
			_, info, _ := s.CLI("info")
			if !strings.Contains(info, tc.warning) {
				t.Fatalf("info lacks %q:\n%s", tc.warning, info)
			}
		})
	}
}
