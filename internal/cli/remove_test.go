// Tests for `away remove` (D40): state-flag deletion, combined flags,
// --all override, no-flag refusal, running guard, and list integration.
package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// seedRemove writes four jobs (active, rejected, cancelled, rejected) into
// a fresh store and returns the store.
func seedRemove(t *testing.T) *store.Store {
	t.Helper()
	st := &store.Store{Dir: t.TempDir()}
	for _, j := range []job.Job{
		{Dir: filepath.Join(st.Dir, "a"), Target: "all", State: job.StateActive},
		{Dir: filepath.Join(st.Dir, "b"), Target: "all", State: job.StateRejected},
		{Dir: filepath.Join(st.Dir, "c"), Target: "all", State: job.StateCancelled},
		{Dir: filepath.Join(st.Dir, "d"), Target: "build", State: job.StateRejected},
	} {
		if _, _, err := st.Add(j); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func TestRemoveByStateFlag(t *testing.T) {
	for _, tc := range []struct {
		flag    string
		state   job.State
		wantN   int
		wantSum string
	}{
		{"--rejected", job.StateRejected, 2, "removed 2 (rejected:2)"},
		{"--cancelled", job.StateCancelled, 1, "removed 1 (cancelled:1)"},
		{"--active", job.StateActive, 1, "removed 1 (active:1)"},
	} {
		st := seedRemove(t)
		code, out, errw := runMain(Config{StateDir: st.Dir}, "remove", tc.flag)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (stderr %s)", tc.flag, code, errw.String())
		}
		if !strings.Contains(out.String(), tc.wantSum) {
			t.Fatalf("%s: summary missing from %q", tc.flag, out.String())
		}
		jobs, _ := st.Load()
		for _, j := range jobs {
			if j.State == tc.state {
				t.Errorf("%s: %s record survived", tc.flag, tc.state)
			}
		}
		if got := len(jobs); got != 4-tc.wantN {
			t.Errorf("%s: %d jobs left, want %d", tc.flag, got, 4-tc.wantN)
		}
	}
}

func TestRemoveCombinedFlags(t *testing.T) {
	st := seedRemove(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected", "--cancelled")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "removed 3 (cancelled:1, rejected:2)") {
		t.Fatalf("combined summary: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateActive {
		t.Fatalf("survivors = %+v, want the active job", jobs)
	}
}

func TestRemoveAllOverrides(t *testing.T) {
	st := seedRemove(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected", "--all")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "removed 4 (") {
		t.Fatalf("--all summary: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 0 {
		t.Fatalf("--all left %d jobs", len(jobs))
	}
}

func TestRemoveNoFlagRefused(t *testing.T) {
	st := seedRemove(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "remove")
	if code != ExitUsage {
		t.Fatalf("no-flag exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(errw.String(), "--rejected") || !strings.Contains(errw.String(), "--all") {
		t.Fatalf("refusal must name the flags: %q", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 4 {
		t.Fatalf("refusal deleted records: %d left", len(jobs))
	}
}

func TestRemoveRunningJobRefused(t *testing.T) {
	st := seedRemove(t)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].State == job.StateActive {
			jobs[i].RunningSince = &now
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"remove", "--active"}, {"remove", "--all"}} {
		code, _, errw := runMain(Config{StateDir: st.Dir}, argv...)
		if code != ExitUsage {
			t.Fatalf("%v: exit = %d, want %d (stderr %s)", argv, code, ExitUsage, errw.String())
		}
		if !strings.Contains(errw.String(), "running") {
			t.Fatalf("%v: refusal must name the running job: %q", argv, errw.String())
		}
		// Non-running removals still work despite the live marker.
	}
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--cancelled")
	if code != ExitOK || !strings.Contains(out.String(), "removed 1") {
		t.Fatalf("unrelated live marker blocked --cancelled: %d %q", code, out.String())
	}
}

func TestRemoveNothingMatches(t *testing.T) {
	st := &store.Store{Dir: t.TempDir()}
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out.String()) != "removed 0" {
		t.Fatalf("empty removal output: %q", out.String())
	}
}

func TestRemoveThenListDoesNotShowRemoved(t *testing.T) {
	st := seedRemove(t)
	if code, _, errw := runMain(Config{StateDir: st.Dir}, "remove", "--all"); code != ExitOK {
		t.Fatalf("remove exit = %d (stderr %s)", code, errw.String())
	}
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list")
	if code != ExitOK {
		t.Fatalf("list exit = %d", code)
	}
	if !strings.Contains(out.String(), "no jobs") {
		t.Fatalf("list after remove-all: %q", out.String())
	}
}
