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

func TestRunByID(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo remaining work = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (int, string) {
		var b bytes.Buffer
		code := Main(Config{StateDir: state, Stdout: &b, Stderr: &b, Args: args})
		return code, b.String()
	}
	if code, out := call("run", added.ID); code != ExitOK || !strings.Contains(out, "ran "+added.ID+" done") {
		t.Fatalf("code %d, output %q", code, out)
	}
	if code, out := call("run", added.ID); code != ExitRejected || !strings.Contains(out, "not started") {
		t.Fatalf("done job: code %d, output %q", code, out)
	}
	if code, _ := call("run"); code != ExitUsage {
		t.Fatalf("missing id: code %d", code)
	}
}
