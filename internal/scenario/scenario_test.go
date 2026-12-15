package scenario

import (
	"context"
	"io"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// TASK-357: a scenario of add + tick + expect runs in under 1 s with no
// process, sleep, real LOCALAPPDATA or Task Scheduler.
func TestScenarioAddTickExpect(t *testing.T) {
	start := time.Now()
	s := New(t)
	s.AddMakeTarget("build")
	s.SetRunner(func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
		return runner.RunResult{ExitCode: 0, Remaining: "no"}, nil
	})

	id := s.Add("build")
	s.ExpectState(id, job.StateActive)
	s.Tick()

	s.ExpectState(id, job.StateDone)
	s.ExpectCount(id, nil)
	s.ExpectRuns("build", 1)
	s.ExpectLog("run_start", id)
	s.ExpectLog("state_changed", id)
	s.ExpectLog("tick_end", "")
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("scenario took %v, want under 1 s", elapsed)
	}
}

// TASK-357: the fake clock and idle/power seams gate the tick without
// touching the host clock or input/power devices.
func TestScenarioFakeGates(t *testing.T) {
	s := New(t)
	s.AddMakeTarget("build")
	id := s.Add("build")

	// Active user (last input just now): idle gate stops the run.
	s.Idle.Set(s.Clock.Now())
	s.Tick()
	s.ExpectRuns("build", 0)
	s.ExpectState(id, job.StateActive)

	// Idle again but battery below the floor: power gate stops it.
	s.Idle.Set(s.Clock.Now().Add(-time.Hour))
	s.Power.Set(job.PowerStatus{OnAC: false, Percent: 10})
	s.Tick()
	s.ExpectRuns("build", 0)
	s.ExpectState(id, job.StateActive)

	// On AC after the fake clock advances: the job runs and finishes.
	s.Power.Set(job.PowerStatus{OnAC: true, Percent: 100})
	s.Clock.Advance(time.Minute)
	s.Tick()
	s.ExpectRuns("build", 1)
	s.ExpectState(id, job.StateDone)
}
