package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"away/internal/envcap"
	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/store"
)

// TestAddCapturesEnvAndTickUsesStoredPath pins TASK-378: add records PATH,
// the resolved make and the scrubbed environment in EnvRef's sidecar; a
// later tick run still uses that make and PATH after the ambient PATH and
// environment changed.
func TestAddCapturesEnvAndTickUsesStoredPath(t *testing.T) {
	stateDir := t.TempDir()
	jobDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(jobDir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	makeName := "make"
	if runtime.GOOS == "windows" {
		makeName = "make.exe"
	}
	fake := buildFake(t, "make", "away/internal/runner/testdata/fakemake")
	data, err := os.ReadFile(fake)
	if err != nil {
		t.Fatalf("read fakemake: %v", err)
	}
	dirA := t.TempDir()
	makeA := filepath.Join(dirA, makeName)
	if err := os.WriteFile(makeA, data, 0o755); err != nil {
		t.Fatalf("write make A: %v", err)
	}

	t.Setenv("PATH", dirA)
	t.Setenv("MAKEFLAGS", "-n")
	t.Setenv("MFLAGS", "-j8")
	t.Setenv("MAKELEVEL", "2")
	t.Setenv("FAKE_LINES", "remaining work = no count=0")
	t.Setenv("FAKE_SHOWPATH", "1")

	cfg := Config{
		StateDir:   stateDir,
		WorkDir:    jobDir,
		ToolConfig: map[string][]string{},
	}
	code, out, errw := runMain(cfg, "add", "all")
	if code != ExitOK {
		t.Fatalf("add exit = %d (stderr: %s, stdout: %s)", code, errw.String(), out.String())
	}

	st := &store.Store{Dir: stateDir}
	jobs, err := st.Load()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("load after add: %v (%+v)", err, jobs)
	}
	added := jobs[0]
	if added.EnvRef == "" || !strings.HasPrefix(added.EnvRef, "env/") {
		t.Fatalf("EnvRef = %q, want an env/ sidecar ref", added.EnvRef)
	}
	cap, err := envcap.Load(stateDir, added.EnvRef)
	if err != nil {
		t.Fatalf("load capture: %v", err)
	}
	wantDirA, err := pathutil.Normalize(dirA)
	if err != nil {
		t.Fatalf("normalize dirA: %v", err)
	}
	if cap.Path != wantDirA {
		t.Fatalf("captured PATH = %q, want %q", cap.Path, wantDirA)
	}
	if !pathutil.EqualFold(cap.Make, makeA) {
		t.Fatalf("captured make = %q, want %q", cap.Make, makeA)
	}
	for _, entry := range cap.Env {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "MAKEFLAGS", "MFLAGS", "MAKELEVEL":
			t.Fatalf("captured env still has %q", entry)
		}
	}

	// Change the ambient environment: the tick run must replay the capture.
	dirB := t.TempDir()
	t.Setenv("PATH", dirB)
	t.Setenv("FAKE_SHOWPATH", "")
	t.Setenv("FAKE_LINES", "remaining work = yes count=99")
	t.Setenv("AWAY_FAKE_IDLE", "1")

	code, out, errw = runMain(Config{
		StateDir:   stateDir,
		ToolConfig: map[string][]string{},
		Context:    context.Background(),
	}, "tick-all")
	if code != ExitOK {
		t.Fatalf("tick-all exit = %d (stderr: %s, stdout: %s)", code, errw.String(), out.String())
	}
	jobs, err = st.Load()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("load after tick: %v (%+v)", err, jobs)
	}
	after := jobs[0]
	if after.ID != added.ID || after.State != job.StateDone {
		t.Fatalf("job after tick = %+v, want done", after)
	}
	if after.LastRunLog == "" {
		t.Fatal("no run log recorded")
	}
	logData, err := os.ReadFile(filepath.Join(stateDir, filepath.FromSlash(after.LastRunLog)))
	if err != nil {
		t.Fatalf("read run log: %v", err)
	}
	logText := string(logData)
	var pathLine string
	for _, line := range strings.Split(logText, "\n") {
		if v, ok := strings.CutPrefix(line, "PATH "); ok {
			pathLine = v
			break
		}
	}
	if pathLine == "" {
		t.Fatalf("run printed no PATH line:\n%s", logText)
	}
	pathEntries := filepath.SplitList(pathLine)
	hasA, hasB := false, false
	for _, entry := range pathEntries {
		if pathutil.EqualFold(entry, wantDirA) {
			hasA = true
		}
		if pathutil.EqualFold(entry, pathutil.ToWindows(dirB)) || entry == dirB {
			hasB = true
		}
	}
	if !hasA || hasB {
		t.Fatalf("child PATH = %q, want captured dirA %q and not ambient dirB %q:\n%s", pathLine, wantDirA, dirB, logText)
	}
	if !strings.Contains(logText, `"make":"`+filepath.ToSlash(cap.Make)+`"`) {
		t.Fatalf("run log header did not record stored make %q:\n%s", cap.Make, logText)
	}
}
