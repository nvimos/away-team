package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/store"
)

// TestRunDot: "." starts one background run for the folder's jobs, is
// not combinable with ids, and fails with a message in a folder without
// jobs. Sequential: it changes the working directory.
func TestRunDot(t *testing.T) {
	dir := t.TempDir()
	st := &store.Store{Dir: t.TempDir()}
	here := filepath.Join(dir, "here")
	empty := filepath.Join(dir, "empty")
	for _, d := range []string{here, empty} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.Add(job.Job{Dir: here, Target: "all", State: job.StateActive}); err != nil {
		t.Fatal(err)
	}
	var got []string
	cfg := Config{StateDir: st.Dir, BackgroundRun: func(id string) (int, error) {
		got = append(got, id)
		return 42, nil
	}}

	chdir(t, here)
	code, out, errw := runMain(cfg, "run", ".")
	if code != ExitOK {
		t.Fatalf("run . exit = %d (stderr %s)", code, errw.String())
	}
	if len(got) != 1 || got[0] != "." {
		t.Fatalf("run . background ids = %v, want [.]", got)
	}
	if !strings.Contains(out.String(), "1 job(s)") {
		t.Errorf("run . output %q should count the folder's jobs", out.String())
	}
	if code, _, _ := runMain(cfg, "run", ".", "x"); code != ExitUsage {
		t.Errorf("run . x exit = %d, want usage", code)
	}

	chdir(t, empty)
	code, _, errw = runMain(cfg, "run", ".")
	if code != ExitRejected || !strings.Contains(errw.String(), "no job registered") {
		t.Errorf("run . in empty folder: exit %d stderr %q", code, errw.String())
	}
}
