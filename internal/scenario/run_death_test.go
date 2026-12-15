package scenario

import (
	"os"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runlogs"
	"away/internal/store"
)

// TASK-364 scenario 9: a run dies mid-recipe (no log footer); the next
// tick detects the dead pid, marks the job failed and closes the log.
func TestScenarioRunDiesMidRecipe(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build", Step{Lines: []string{"partial output before death"}, Die: true})
	id := s.Add("build")
	s.Tick() // simulated death unwinds the tick

	dead := s.Job(id)
	if dead.State != job.StateActive || dead.RunningSince == nil {
		t.Fatalf("after simulated death: state=%s marker=%v, want active with marker", dead.State, dead.RunningSince)
	}
	logPath, err := runlogs.Resolve(s.State, dead.LastRunLog)
	if err != nil {
		t.Fatalf("run log path: %v", err)
	}
	if runlogs.HasFooter(logPath) {
		t.Fatal("log after simulated death must have no footer")
	}

	s.Tick()
	s.ExpectState(id, job.StateFailed)
	got := s.Job(id)
	if !strings.Contains(got.Reason, "run died") {
		t.Fatalf("reason = %q, want it to name the dead run", got.Reason)
	}
	if got.RunningSince != nil || got.RunPID != 0 {
		t.Fatalf("marker not cleared: since=%v pid=%d", got.RunningSince, got.RunPID)
	}
	s.ExpectRuns("build", 1)
	if !runlogs.HasFooter(logPath) {
		t.Fatal("dead run log got no footer")
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "run died: pid ") || !strings.Contains(string(data), "partial output before death") {
		t.Fatalf("dead log missing reason/output:\n%s", data)
	}
}

// TASK-364: `away list` shows the dead run as failed without a tick.
func TestScenarioAwayListShowsFailedWithoutTick(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	s.Script("build", Step{Lines: []string{"partial"}, Die: true})
	id := s.Add("build")
	s.Tick()

	out := s.MustCLI("list")
	s.ExpectState(id, job.StateFailed)
	if !strings.Contains(out, "failed") {
		t.Fatalf("away list did not show a failed section:\n%s", out)
	}
	got := s.Job(id)
	if got.RunningSince != nil {
		t.Fatal("list left the running marker in place")
	}
	logPath, err := runlogs.Resolve(s.State, got.LastRunLog)
	if err != nil {
		t.Fatalf("run log path: %v", err)
	}
	if !runlogs.HasFooter(logPath) {
		t.Fatal("list detection did not write the died footer")
	}
}

// TASK-364: a reused pid (alive process started after the run marker)
// is not mistaken for the live run.
func TestScenarioReusedPIDIsDead(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	id := s.Add("build")
	old := time.Now().UTC().Add(-time.Hour)
	err := (&store.Store{Dir: s.State}).Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == s.ResolveID(id) {
				t := old
				cur[i].RunningSince = &t
				cur[i].RunPID = os.Getpid()
			}
		}
		return cur, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Tick()
	s.ExpectState(id, job.StateFailed)
	if r := s.Job(id).Reason; !strings.Contains(r, "reused") {
		t.Fatalf("reason = %q, want pid reused", r)
	}
	s.ExpectRuns("build", 0)
}
