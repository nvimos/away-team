// Tests for `away reschedule <id> --vars` (TASK-350).
package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/store"
)

func seedReschedule(t *testing.T) (*store.Store, job.Job, job.Job) {
	t.Helper()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	first, _, err := st.Add(job.Job{
		Dir: filepath.Join(dir, "proj"), Target: "build",
		Vars: map[string]string{"n": "1"}, State: job.StateActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := st.Add(job.Job{
		Dir: filepath.Join(dir, "other"), Target: "lint",
		Vars: map[string]string{"wet": "1"}, State: job.StateActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	return st, first, second
}

func TestRescheduleReplacesVars(t *testing.T) {
	t.Parallel()
	st, j, other := seedReschedule(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "reschedule", j.ID, "--vars", "n=1 wet=1")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "rescheduled "+j.ID) {
		t.Errorf("output = %q", out.String())
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range jobs {
		switch got.ID {
		case j.ID:
			if len(got.Vars) != 2 || got.Vars["n"] != "1" || got.Vars["wet"] != "1" {
				t.Fatalf("vars = %v, want n=1 wet=1", got.Vars)
			}
		case other.ID:
			if len(got.Vars) != 1 || got.Vars["wet"] != "1" {
				t.Fatalf("other job vars changed: %v", got.Vars)
			}
		}
	}
	code, listOut, errw := runMain(Config{StateDir: st.Dir}, "list", "-t")
	if code != ExitOK {
		t.Fatalf("list -t exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(listOut.String(), "n=1 wet=1") {
		t.Errorf("list -t missing new vars:\n%s", listOut.String())
	}
	// Empty --vars clears the variables; dry=1 is dropped like add.
	code, _, errw = runMain(Config{StateDir: st.Dir}, "reschedule", j.ID, "--vars", "")
	if code != ExitOK {
		t.Fatalf("clear exit = %d (stderr %s)", code, errw.String())
	}
	jobs, _ = st.Load()
	for _, got := range jobs {
		if got.ID == j.ID && len(got.Vars) != 0 {
			t.Fatalf("vars after clear = %v, want empty", got.Vars)
		}
	}
	code, _, errw = runMain(Config{StateDir: st.Dir}, "reschedule", j.ID, "--vars", "dry=1 dry2=0")
	if code != ExitOK {
		t.Fatalf("dry exit = %d (stderr %s)", code, errw.String())
	}
	jobs, _ = st.Load()
	for _, got := range jobs {
		if got.ID == j.ID {
			if _, ok := got.Vars["dry"]; ok || got.Vars["dry2"] != "0" {
				t.Fatalf("dry vars = %v, want only dry2=0", got.Vars)
			}
		}
	}
}

func TestRescheduleBadSyntaxLeavesJobUnchanged(t *testing.T) {
	t.Parallel()
	st, j, _ := seedReschedule(t)
	before, _ := st.Load()
	cases := [][]string{
		{"reschedule", j.ID},
		{"reschedule", j.ID, "--vars"},
		{"reschedule", j.ID, "--vars", "a"},
		{"reschedule", j.ID, "--vars", "=1"},
		{"reschedule", j.ID, "--vars", "a=1", "--vars", "b=2"},
		{"reschedule", j.ID, "extra", "--vars", "a=1"},
		{"reschedule", "--vars", "a=1"},
	}
	for _, argv := range cases {
		code, _, _ := runMain(Config{StateDir: st.Dir}, argv...)
		if code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d", argv, code, ExitUsage)
		}
	}
	after, _ := st.Load()
	for i := range before {
		if before[i].ID == j.ID {
			got := after[i]
			if len(got.Vars) != 1 || got.Vars["n"] != "1" {
				t.Fatalf("job vars changed by bad syntax: %v", got.Vars)
			}
		}
	}
}

func TestRescheduleUnknownAndCollision(t *testing.T) {
	t.Parallel()
	st, j, other := seedReschedule(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "reschedule", "zzzz", "--vars", "a=1")
	if code != ExitRejected || !strings.Contains(errw.String(), "no job with id") {
		t.Fatalf("unknown id: exit %d stderr %q", code, errw.String())
	}
	// Make the other job share folder and target, different vars; then
	// rescheduling into its identity must be refused.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == other.ID {
				cur[i].Dir = j.Dir
				cur[i].Target = j.Target
				cur[i].Vars = map[string]string{"wet": "1"}
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	code, _, errw = runMain(Config{StateDir: st.Dir}, "reschedule", j.ID, "--vars", "wet=1")
	if code != ExitRejected || !strings.Contains(errw.String(), "same folder, target and vars") {
		t.Fatalf("collision: exit %d stderr %q", code, errw.String())
	}
	jobs, _ := st.Load()
	for _, got := range jobs {
		if got.ID == j.ID && (len(got.Vars) != 1 || got.Vars["n"] != "1") {
			t.Fatalf("collision changed vars: %v", got.Vars)
		}
	}
}

func TestRescheduleHelpAndCompletion(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, out, _ := runMain(Config{StateDir: state}, "reschedule", "--help")
	if code != ExitOK || !strings.Contains(out.String(), "--vars") {
		t.Errorf("reschedule help missing --vars:\n%s", out.String())
	}
	for _, level := range []string{"-hh", "-hhh"} {
		_, out, _ := runMain(Config{StateDir: state}, level)
		if !strings.Contains(out.String(), "reschedule") {
			t.Errorf("%s missing reschedule:\n%s", level, out.String())
		}
	}
	_, out, _ = runMain(Config{StateDir: state}, "__complete", "")
	if !strings.Contains(out.String(), "reschedule\n") {
		t.Errorf("first-word completion missing reschedule:\n%s", out.String())
	}
	_, out, _ = runMain(Config{StateDir: state}, "__complete", "reschedule", "")
	if !strings.Contains(out.String(), "--vars\n") {
		t.Errorf("reschedule completion missing --vars:\n%s", out.String())
	}
}
