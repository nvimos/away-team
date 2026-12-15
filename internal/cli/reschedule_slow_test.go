//go:build slow

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/store"
)

// TestRescheduleNextRunUsesNewVars proves the rescheduled vars reach the
// next make invocation, not only the stored record.
func TestRescheduleNextRunUsesNewVars(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	mf := "work:\n\t@echo \"VAR=$(n) $(wet)\" > out.txt\n\t@echo \"remaining work = no\"\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mf), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work", Vars: map[string]string{"n": "1"}})
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (int, string) {
		var b bytes.Buffer
		code := Main(Config{StateDir: state, Stdout: &b, Stderr: &b, Args: args})
		return code, b.String()
	}
	if code, out := call("reschedule", added.ID, "--vars", "n=2 wet=1"); code != ExitOK {
		t.Fatalf("reschedule: code %d, output %q", code, out)
	}
	t.Setenv("AWAY_RUN_CHILD", "1")
	if code, out := call("run", added.ID, "--wait"); code != ExitOK {
		t.Fatalf("run: code %d, output %q", code, out)
	}
	body, err := os.ReadFile(filepath.Join(dir, "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(body)); got != "VAR=2 1" {
		t.Fatalf("next run saw %q, want VAR=2 1", got)
	}
}
