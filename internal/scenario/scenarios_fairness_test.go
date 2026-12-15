package scenario

import (
	"context"
	"io"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// TASK-361 scenario 7: --ui and plain jobs side by side across ticks; the
// UI lock skips the other kind each cycle and logs the skip, and both
// jobs still make progress.
func TestScenarioUIFairness(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("uiwork")
	s.AddMakeTarget("plainwork")
	silent := Step{Lines: []string{"silent"}, Exit: 0}
	done := Step{Lines: []string{"remaining work = no [count=0]"}, Exit: 0}
	s.Script("uiwork", silent, done)
	s.Script("plainwork", silent, done)
	uiID := s.Add("uiwork", "--ui")
	plainID := s.Add("plainwork")

	s.Tick() // one cycle per kind: both run once, one skipped by the UI lock
	s.ExpectState(uiID, job.StateActive)
	s.ExpectState(plainID, job.StateActive)
	s.ExpectRuns("uiwork", 1)
	s.ExpectRuns("plainwork", 1)
	if n := s.Log.Count("job_skipped", ""); n < 1 {
		t.Fatalf("job_skipped log lines = %d, want at least 1", n)
	}
	if s.Log.Count("gate_idle", "") == 0 {
		t.Fatal("no gate_idle log lines for the tick")
	}

	s.Tick() // next tick: both finish
	s.ExpectState(uiID, job.StateDone)
	s.ExpectState(plainID, job.StateDone)
	s.ExpectRuns("uiwork", 2)
	s.ExpectRuns("plainwork", 2)
}

// TASK-361 scenario 8: a gate closing mid-tick stops the pass; the job
// runs on a later tick once the gate opens again.
func TestScenarioGateClosesMidTick(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		close func(s *Sim)
		open  func(s *Sim)
		event string
	}{
		{
			name:  "idle",
			close: func(s *Sim) { s.Idle.Set(s.Clock.Now()) },
			open:  func(s *Sim) { s.Idle.Set(s.Clock.Now().Add(-time.Hour)) },
			event: "gate_idle",
		},
		{
			name: "power",
			close: func(s *Sim) {
				s.Power.Set(job.PowerStatus{OnAC: false, Percent: 10})
			},
			open:  func(s *Sim) { s.Power.Set(job.PowerStatus{OnAC: true, Percent: 100}) },
			event: "gate_power",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := New(t)
			s.AddMakeTarget("one")
			s.AddMakeTarget("two")
			idOne := s.Add("one")
			idTwo := s.Add("two")
			calls := 0
			s.SetRunner(func(_ context.Context, _ job.Job, _ io.Writer) (runner.RunResult, error) {
				calls++
				if calls == 1 {
					// First job in the cycle succeeds but leaves no
					// material change; the gate closes for the next one.
					tc.close(s)
					return runner.RunResult{ExitCode: 0, Remaining: "unknown"}, nil
				}
				return runner.RunResult{ExitCode: 0, Remaining: "no"}, nil
			})
			s.Tick()
			if got := s.Runs("one") + s.Runs("two"); got != 1 {
				t.Fatalf("runs in gated tick = %d, want 1 (pass stopped after gate closed)", got)
			}
			if s.Log.Count(tc.event, "") == 0 {
				t.Fatalf("missing %s log line for the closed gate", tc.event)
			}
			s.ExpectState(idOne, job.StateActive)
			s.ExpectState(idTwo, job.StateActive)

			// Reopen the gate: the next tick runs both to done.
			tc.open(s)
			s.Clock.Advance(time.Minute)
			s.Tick()
			s.ExpectState(idOne, job.StateDone)
			s.ExpectState(idTwo, job.StateDone)
			if got := s.Runs("one") + s.Runs("two"); got != 3 {
				t.Fatalf("runs after reopening = %d, want 3 (both jobs)", got)
			}
		})
	}
}
