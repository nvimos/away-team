package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
)

func selfExe(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// TestDriftWarningsEach checks one warning line per drift and none when
// the task, tick version, store schema and locks all agree.
func TestDriftWarningsEach(t *testing.T) {
	self := selfExe(t)
	writeLog := func(t *testing.T, dir, line string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "away.log"), []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := func(t *testing.T) (string, Config) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(`{"schema_version":1,"jobs":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		writeLog(t, dir, "2026-12-16T03:00:00.000Z tick_start pid=1 away=v1.0.0-dev-gNEW\n")
		cfg := Config{
			StateDir:  dir,
			Version:   "v1.0.0-dev-gNEW",
			Scheduler: stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}, exe: self},
		}
		return dir, cfg
	}

	t.Run("all agree", func(t *testing.T) {
		_, cfg := base(t)
		if got := driftWarnings(cfg); len(got) != 0 {
			t.Fatalf("warnings = %v, want none", got)
		}
	})

	t.Run("task runs another away", func(t *testing.T) {
		_, cfg := base(t)
		other := filepath.Join(t.TempDir(), "old-away.exe")
		if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg.Scheduler = stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}, exe: other}
		got := driftWarnings(cfg)
		if len(got) != 1 || !strings.Contains(got[0], "task runs another away: "+filepath.ToSlash(other)) {
			t.Fatalf("warnings = %v", got)
		}
	})

	t.Run("task action exe missing", func(t *testing.T) {
		_, cfg := base(t)
		cfg.Scheduler = stubScheduler{
			status:    job.TaskStatus{Exists: true, Enabled: true},
			exe:       self,
			actionExe: `C:\missing\away-tick-hidden.exe`,
		}
		got := driftWarnings(cfg)
		if len(got) != 1 || !strings.Contains(got[0], "task action exe does not exist: C:/missing/away-tick-hidden.exe") {
			t.Fatalf("warnings = %v", got)
		}
	})

	t.Run("last tick older build", func(t *testing.T) {
		dir, cfg := base(t)
		writeLog(t, dir, "2026-12-16T03:00:00.000Z tick_start pid=1 away=v1.0.0-dev-gOLD\n")
		got := driftWarnings(cfg)
		if len(got) != 1 || !strings.Contains(got[0], "last tick ran away v1.0.0-dev-gOLD") {
			t.Fatalf("warnings = %v", got)
		}
	})

	t.Run("store schema newer", func(t *testing.T) {
		dir, cfg := base(t)
		if err := os.WriteFile(filepath.Join(dir, "jobs.json"), []byte(`{"schema_version":2,"jobs":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		got := driftWarnings(cfg)
		if len(got) != 1 || !strings.Contains(got[0], "schema_version 2 is newer") {
			t.Fatalf("warnings = %v", got)
		}
	})

	t.Run("leftover dead-pid lock", func(t *testing.T) {
		dir, cfg := base(t)
		cfg.Alive = func(int, int64) bool { return false }
		if err := os.WriteFile(filepath.Join(dir, "tick.lock.pid"), []byte("999999"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := driftWarnings(cfg)
		if len(got) != 1 || !strings.Contains(got[0], "leftover lock file tick.lock from dead pid 999999") {
			t.Fatalf("warnings = %v", got)
		}
	})
}

func TestListAndInfoPrintDriftWarnings(t *testing.T) {
	self := selfExe(t)
	other := filepath.Join(t.TempDir(), "old-away.exe")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "warning: task runs another away: " + filepath.ToSlash(other)
	dir := t.TempDir()
	cfg := Config{
		StateDir:  dir,
		Scheduler: stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}, exe: other},
	}
	code, out, _ := runMain(cfg, "list")
	if code != ExitOK || !strings.Contains(out.String(), want) {
		t.Fatalf("list code %d out %q", code, out.String())
	}
	code, out, _ = runMain(cfg, "info")
	if code != ExitOK || !strings.Contains(out.String(), want) {
		t.Fatalf("info code %d out %q", code, out.String())
	}
	// Matching task produces no warning line on either surface.
	cfg.Scheduler = stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}, exe: self}
	_, out, _ = runMain(cfg, "list")
	if strings.Contains(out.String(), "warning:") {
		t.Fatalf("list warned with agreeing task:\n%s", out.String())
	}
	_, out, _ = runMain(cfg, "info")
	if strings.Contains(out.String(), "warning:") {
		t.Fatalf("info warned with agreeing task:\n%s", out.String())
	}
}
