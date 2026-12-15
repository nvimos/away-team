package scenario

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"away/internal/job"
	"away/internal/runner"
)

// TASK-360 scenario 4: re-add with new vars / checker between ticks, and
// the next run uses them.
func TestScenarioReAddBetweenTicks(t *testing.T) {
	t.Parallel()
	t.Run("new vars make a new job that runs with them", func(t *testing.T) {
		t.Parallel()
		s := New(t)
		s.AddMakeTarget("build")
		var seen []string
		s.SetRunner(func(_ context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			seen = append(seen, j.Vars["V"])
			return runner.RunResult{ExitCode: 0, Remaining: "no"}, nil
		})
		id1 := s.Add("build", "V=1")
		s.Tick()
		s.ExpectState(id1, job.StateDone)
		id2 := s.Add("build", "V=2")
		if id1 == id2 {
			t.Fatalf("re-add with new vars reused id %s, want a new job", id1)
		}
		s.Tick()
		s.ExpectState(id2, job.StateDone)
		s.ExpectRuns("build", 2)
		if len(seen) != 2 || seen[0] != "1" || seen[1] != "2" {
			t.Fatalf("runner saw vars %v, want [1 2]", seen)
		}
	})

	t.Run("new checker applies on the next tick", func(t *testing.T) {
		t.Parallel()
		s := New(t)
		s.AddMakeTarget("build")
		s.AddMakeTarget("check")
		silent := Step{Lines: []string{"main silent"}, Exit: 0}
		s.Script("build", silent, silent)
		id := s.Add("build")
		s.Tick()
		s.ExpectState(id, job.StateActive)
		s.ExpectRuns("build", 1)

		readded := s.Add("build", "--checker", "check")
		if readded != id {
			t.Fatalf("re-add without vars changed id %s -> %s", id, readded)
		}
		s.Script("check", Step{Lines: []string{"remaining work = no [count=0]"}, Exit: 0})
		s.Tick()
		s.ExpectState(id, job.StateDone)
		s.ExpectRuns("check", 1)
	})
}

// TASK-360 scenario 5: cancel then resume: no run while cancelled, runs
// after resume.
func TestScenarioCancelThenResume(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	id := s.Add("build")
	s.MustCLI("cancel", id)
	s.ExpectState(id, job.StateCancelled)
	s.Tick()
	s.ExpectRuns("build", 0)
	s.ExpectState(id, job.StateCancelled)

	s.Script("build", Step{Lines: []string{"remaining work = no [count=0]"}, Exit: 0})
	s.MustCLI("resume", id)
	s.ExpectState(id, job.StateActive)
	s.Tick()
	s.ExpectRuns("build", 1)
	s.ExpectState(id, job.StateDone)
}

// TASK-360 scenario 6: remove between ticks: never runs again, logs kept.
func TestScenarioRemoveBetweenTicks(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build", Step{Lines: []string{"first run, no status line"}, Exit: 0})
	id := s.Add("build")
	s.Tick()
	s.ExpectState(id, job.StateActive)
	s.ExpectRuns("build", 1)
	first := s.Job(id)
	logPath := filepath.Join(s.State, first.LastRunLog)
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("first run log missing at %s: %v", logPath, err)
	}

	s.MustCLI("remove", "--id", id)
	if jobs := s.Jobs(); len(jobs) != 0 {
		t.Fatalf("jobs after remove = %v, want empty", jobs)
	}
	s.Tick()
	s.ExpectRuns("build", 1)
	if len(s.Jobs()) != 0 {
		t.Fatal("removed job reappeared after a tick")
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("first run log removed with the job: %v", err)
	}
}
