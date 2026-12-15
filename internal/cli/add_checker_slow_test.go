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

// TestCheckerFallbackEndToEnd runs real make through `away run`: the main
// target prints no status line, the checker does, the job ends done and
// the run log holds the checker output behind its marker.
func TestCheckerFallbackEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	mk := "work:\n\t@echo working\n\nchk:\n\t@echo remaining work = no\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work", Checker: "chk"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWAY_RUN_CHILD", "1")
	var b bytes.Buffer
	code := Main(Config{StateDir: state, Stdout: &b, Stderr: &b, Args: []string{"run", added.ID}})
	if code != ExitOK || !strings.Contains(b.String(), "ran "+added.ID+" done") {
		t.Fatalf("code %d, output %q", code, b.String())
	}
	jobs, _ := st.Load()
	data, err := os.ReadFile(filepath.Join(state, jobs[0].LastRunLog))
	if err != nil {
		t.Fatalf("run log: %v", err)
	}
	if s := string(data); !strings.Contains(s, "--- checker ---") || !strings.Contains(s, "remaining work = no") {
		t.Fatalf("run log lacks the checker section: %q", s)
	}
}
