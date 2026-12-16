package scenario

import (
	"testing"

	"away/internal/job"
)

// TASK-359 scenario 1: progress to done (52 -> 51 -> 0).
func TestScenarioProgressToDone(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build",
		Step{Lines: []string{"working: 52 left", "remaining work = yes, count=52"}, Exit: 0},
		Step{Lines: []string{"working: 51 left", "remaining work = yes [count=51]"}, Exit: 0},
		Step{Lines: []string{"all done", "remaining work = no [count=0]"}, Exit: 0},
	)
	id := s.Add("build")
	s.ExpectCount(id, nil)

	s.Tick()
	s.ExpectState(id, job.StateDone)
	s.ExpectCount(id, Int(0))
	s.ExpectRuns("build", 3)
	s.ExpectLog("run_end", id)
	s.ExpectLog("state_changed", id)
}

// TASK-359 scenario 2: stall after three stall ticks (D61; the first
// run sets the count baseline, the next three equal counts tick).
func TestScenarioStallIdenticalOutput(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	same := Step{Lines: []string{"still at 5", "remaining work = yes [count=5]"}, Exit: 0}
	s.Script("build", same, same, same, same)
	id := s.Add("build")
	s.Tick()
	s.ExpectState(id, job.StateStalled)
	s.ExpectReason(id, "no-progress")
	s.ExpectCount(id, Int(5))
	s.ExpectRuns("build", 4)
	s.ExpectLog("job_stalled", id)
}

// TASK-359 scenario 3: checker fallback (main target silent, checker
// answers).
func TestScenarioCheckerFallback(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.AddMakeTarget("check")
	s.Script("build", Step{Lines: []string{"main printed no status line"}, Exit: 0})
	s.Script("check", Step{Lines: []string{"remaining work = no [count=0]"}, Exit: 0})
	id := s.Add("build", "--checker", "check")
	s.Tick()
	s.ExpectState(id, job.StateDone)
	s.ExpectCount(id, Int(0))
	s.ExpectRuns("build", 1)
	s.ExpectRuns("check", 1)
	s.ExpectLog("run_start", id)
}

// TASK-359 scenario 3: when neither the main target nor the checker
// prints a status line, the job stays scheduled (active) with no count.
func TestScenarioCheckerFallbackNeitherAnswers(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.AddMakeTarget("check")
	s.Script("build", Step{Lines: []string{"main silent"}, Exit: 0})
	s.Script("check", Step{Lines: []string{"checker silent"}, Exit: 0})
	id := s.Add("build", "--checker", "check")
	s.Tick()
	s.ExpectState(id, job.StateActive)
	s.ExpectCount(id, nil)
	s.ExpectRuns("build", 1)
	s.ExpectRuns("check", 1)
	s.ExpectLog("no-status-line", id)
}
