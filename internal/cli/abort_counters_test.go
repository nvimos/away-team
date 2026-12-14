//go:build slow

// TASK-317 counter display/reset tests at the CLI seam.
package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

func seedCounters(t *testing.T, st *store.Store, mutate func(j *job.Job)) job.Job {
	t.Helper()
	stored, _, err := st.Add(job.Job{Dir: t.TempDir(), Target: "all", State: job.StateActive})
	if err != nil {
		t.Fatal(err)
	}
	err = st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == stored.ID {
				mutate(&cur[i])
			}
		}
		return cur, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	return jobs[0]
}

func TestListVerboseAbortedLineAndJSONFields(t *testing.T) {
	state := t.TempDir()
	st := &store.Store{Dir: state}
	last := time.Date(2026, 12, 13, 14, 5, 11, 0, time.UTC)
	seedCounters(t, st, func(j *job.Job) {
		j.Aborts = 2
		j.LastAbort = &last
		j.LastAbortCause = "terminate"
		j.BatteryStops = 3
	})

	code, out, errw := runMain(Config{StateDir: state}, "list", "-v")
	if code != ExitOK {
		t.Fatalf("list -v exit = %d (%s)", code, errw.String())
	}
	want := "aborted: 2 times, last " + last.Local().Format("2006-01-02 15:04:05") + " (local), terminate"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("list -v missing %q:\n%s", want, out.String())
	}

	code, out, errw = runMain(Config{StateDir: state}, "list", "--json")
	if code != ExitOK {
		t.Fatalf("list --json exit = %d (%s)", code, errw.String())
	}
	for _, want := range []string{`"aborts": 2`, `"last_abort_cause": "terminate"`, `"battery_stops": 3`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("json missing %s:\n%s", want, out.String())
		}
	}
}

func TestCancelResetsStopCounters(t *testing.T) {
	state := t.TempDir()
	st := &store.Store{Dir: state}
	j := seedCounters(t, st, func(j *job.Job) {
		j.Aborts = 4
		j.LastAbortCause = "terminate"
		j.BatteryStops, j.ActivityStops, j.CapKills = 1, 2, 3
	})
	code, _, errw := runMain(Config{StateDir: state}, "cancel", j.ID)
	if code != ExitOK {
		t.Fatalf("cancel exit = %d (%s)", code, errw.String())
	}
	got, err := findJob(st, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != job.StateCancelled {
		t.Fatalf("state = %s, want cancelled", got.State)
	}
	if got.Aborts != 0 || got.LastAbort != nil || got.LastAbortCause != "" ||
		got.BatteryStops != 0 || got.ActivityStops != 0 || got.CapKills != 0 {
		t.Fatalf("counters not reset on cancel: %+v", got)
	}
}

func TestReviveOnReaddResetsStopCounters(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	stubRemaining(t, func(ctx context.Context, opts runner.Options) (runner.RunResult, error) {
		return runner.RunResult{ExitCode: 0, Remaining: "unknown"}, nil
	})
	code, out, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("first add exit = %d (%s)", code, errw.String())
	}
	id := lastLine(out.String())
	// Finish the job with abort history, then re-add: revive resets.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == id {
				cur[i].State = job.StateDone
				cur[i].Aborts = 7
				cur[i].LastAbortCause = "ctrl-c"
				cur[i].BatteryStops = 2
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	code, _, errw = runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("re-add exit = %d (%s)", code, errw.String())
	}
	got, err := findJob(st, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != job.StateActive {
		t.Fatalf("state = %s, want active after revive", got.State)
	}
	if got.Aborts != 0 || got.LastAbortCause != "" || got.BatteryStops != 0 {
		t.Fatalf("counters not reset on revive: %+v", got)
	}
}
