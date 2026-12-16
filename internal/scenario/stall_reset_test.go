package scenario

import (
	"testing"

	"away/internal/job"
	"away/internal/store"
)

// TASK-376 AC3 (D61): away resume and re-adding the job reset stall
// ticks to 0, both for an active job with partial stall ticks and for a
// stalled job.
func TestScenarioResumeAndReAddResetStallTicks(t *testing.T) {
	t.Parallel()
	s := New(t)
	s.AddMakeTarget("build")
	id := s.Add("build")
	st := &store.Store{Dir: s.State}
	set := func(state job.State, reason string, stall int) {
		t.Helper()
		if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
			for i := range cur {
				if cur[i].ID == id {
					cur[i].State = state
					cur[i].Reason = reason
					cur[i].StallTicks = stall
				}
			}
			return cur, nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Re-adding an active job with partial stall ticks resets them.
	set(job.StateActive, "", 2)
	if got := s.Job(id); got.StallTicks != 2 {
		t.Fatalf("seed stall ticks = %d, want 2", got.StallTicks)
	}
	s.MustCLI("add", "build")
	if got := s.Job(id); got.StallTicks != 0 || got.State != job.StateActive {
		t.Fatalf("re-add active: state %s stall %d, want active 0", got.State, got.StallTicks)
	}

	// away resume resets stall ticks on a stalled job.
	set(job.StateStalled, "no-progress", 3)
	s.MustCLI("resume", id)
	if got := s.Job(id); got.StallTicks != 0 || got.State != job.StateActive {
		t.Fatalf("resume stalled: state %s stall %d, want active 0", got.State, got.StallTicks)
	}

	// Re-adding a stalled job also resets stall ticks and revives it.
	set(job.StateStalled, "no-progress", 3)
	s.MustCLI("add", "build")
	if got := s.Job(id); got.StallTicks != 0 || got.State != job.StateActive {
		t.Fatalf("re-add stalled: state %s stall %d, want active 0", got.State, got.StallTicks)
	}
}
