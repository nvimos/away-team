package scenario

import (
	"testing"

	"away/internal/job"
)

// TASK-358: per-target scripted fake make: outputs and exit codes are
// consumed in order, calls are recorded with target and vars, and a
// nonzero exit fails the job.
func TestScriptedMakePerTarget(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.AddMakeTarget("fail")
	s.Script("build",
		Step{Lines: []string{"step one", "remaining work = yes, count=52"}, Exit: 0},
		Step{Lines: []string{"step two", "remaining work = yes [count=51]"}, Exit: 0},
		Step{Lines: []string{"step three", "remaining work = no [count=0]"}, Exit: 0},
	)
	s.Script("fail", Step{Lines: []string{"boom"}, Exit: 2})
	idBuild := s.Add("build", "V=7")
	idFail := s.Add("fail")
	s.Tick()

	s.ExpectState(idBuild, job.StateDone)
	s.ExpectCount(idBuild, Int(0))
	s.ExpectState(idFail, job.StateFailed)
	s.ExpectRuns("build", 3)
	s.ExpectRuns("fail", 1)

	calls := s.Calls()
	if len(calls) != 4 {
		t.Fatalf("recorded calls = %v, want 4", calls)
	}
	seenVars := ""
	buildCalls := 0
	for _, c := range calls {
		switch c.Target {
		case "build":
			buildCalls++
			if c.Vars["V"] != "7" {
				t.Fatalf("build call vars = %v, want V=7", c.Vars)
			}
			seenVars = c.Vars["V"]
		case "fail":
		default:
			t.Fatalf("unexpected recorded target %q", c.Target)
		}
	}
	if buildCalls != 3 || seenVars != "7" {
		t.Fatalf("build calls = %d vars %q, want 3 calls with V=7", buildCalls, seenVars)
	}
}
