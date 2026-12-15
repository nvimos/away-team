package scenario

import (
	"testing"

	"away/internal/job"
)

// TASK-358: a target script returns the scripted output and exit code
// per call, in order.
func TestScriptedMakePerTarget(t *testing.T) {
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build",
		Step{Lines: []string{"step one", "remaining work = yes, count=52"}, Exit: 0},
		Step{Lines: []string{"step two", "remaining work = yes [count=51]"}, Exit: 0},
		Step{Lines: []string{"step three", "remaining work = no [count=0]"}, Exit: 0},
	)
	id := s.Add("build")
	s.Tick()
	s.ExpectState(id, job.StateDone)
	s.ExpectCount(id, Int(0))
	s.ExpectRuns("build", 3)
}

// TASK-358: a scripted nonzero exit fails the job and stops the script
// consumption at that call.
func TestScriptedMakeExitFailsJob(t *testing.T) {
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build",
		Step{Lines: []string{"boom"}, Exit: 2},
		Step{Lines: []string{"remaining work = no"}, Exit: 0},
	)
	id := s.Add("build")
	s.Tick()
	s.ExpectState(id, job.StateFailed)
	s.ExpectRuns("build", 1)
}

// TASK-358: scripts are per target; the checker target gets its own
// scripted reply when the main target is silent.
func TestScriptedMakePerTargetSeparateScripts(t *testing.T) {
	s := New(t)
	s.AddMakeTarget("build")
	s.AddMakeTarget("check")
	silent := Step{Lines: []string{"no status here"}, Exit: 0}
	answer := Step{Lines: []string{"remaining work = yes [count=4]"}, Exit: 0}
	s.Script("build", silent, silent, silent)
	s.Script("check", answer, answer, answer)
	id := s.Add("build", "--checker", "check")
	s.Tick()
	s.ExpectState(id, job.StateStalled)
	s.ExpectReason(id, "no-progress")
	s.ExpectCount(id, Int(4))
	s.ExpectRuns("build", 3)
	s.ExpectRuns("check", 3)
}
