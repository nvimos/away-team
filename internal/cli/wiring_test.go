package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
	"away/internal/tick"
)

var errBoom = errors.New("boom")

// failingScheduler fails every operation.
type failingScheduler struct{}

func (failingScheduler) Enable() error  { return errBoom }
func (failingScheduler) Disable() error { return errBoom }
func (failingScheduler) Status() (job.TaskStatus, error) {
	return job.TaskStatus{}, errBoom
}

func TestEnableDisableWiring(t *testing.T) {
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"enable"}, StateDir: t.TempDir(), Stdout: &out, Stderr: &errw, Scheduler: stubScheduler{}}
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("enable exit = %d, stderr %s", got, errw.String())
	}
	if !strings.Contains(out.String(), "scheduled task registered") {
		t.Fatalf("enable output: %q", out.String())
	}
	if !strings.Contains(out.String(), WakeReminder) {
		t.Fatal("enable must print the wake-to-run reminder (set at enable, preserved on re-enable)")
	}

	out.Reset()
	cfg.Args = []string{"disable"}
	cfg.Stdout = &out
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("disable exit = %d", got)
	}
	if !strings.Contains(out.String(), "disabled") {
		t.Fatalf("disable output: %q", out.String())
	}
}

func TestEnableFailureExitCode(t *testing.T) {
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"enable"}, StateDir: t.TempDir(), Stdout: &out, Stderr: &errw, Scheduler: failingScheduler{}}
	if got := Main(cfg); got != ExitRejected {
		t.Fatalf("enable failure exit = %d, want %d (stderr %s)", got, ExitRejected, errw.String())
	}
}

func TestTickAllEmptyQueue(t *testing.T) {
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"tick-all"}, StateDir: t.TempDir(), Stdout: &out, Stderr: &errw}
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("tick-all exit = %d, stderr %s", got, errw.String())
	}
	if !strings.Contains(out.String(), "tick complete") {
		t.Fatalf("tick-all output: %q", out.String())
	}
}

func TestTickAllSecondInstanceRefuses(t *testing.T) {
	dir := t.TempDir()
	// Hold the session lock like a first tick-all would.
	guard := &store.Store{Dir: dir}
	lk, err := guard.AcquireLock("tick")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()

	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"tick-all"}, StateDir: dir, Stdout: &out, Stderr: &errw, Context: context.Background()}
	if got := Main(cfg); got != ExitRejected {
		t.Fatalf("second tick-all exit = %d, want %d (stderr %s)", got, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "already running (pid ") {
		t.Fatalf("stderr: %q", errw.String())
	}
}

// TestTickAllProductionGatesFailClosed pins D35b through the real
// CLI path: without AWAY_FAKE_IDLE the wired placeholders block the
// run (job untouched) and the start is logged as gate_unwired.
func TestTickAllProductionGatesFailClosed(t *testing.T) {
	t.Setenv("AWAY_FAKE_IDLE", "")
	stateDir := t.TempDir()
	jobDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(jobDir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: stateDir}
	seeded, _, err := st.Add(job.Job{
		Dir: jobDir, Target: "all", State: job.StateActive, Created: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"tick-all"}, StateDir: stateDir, Stdout: &out, Stderr: &errw, Context: context.Background()}
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("tick-all exit = %d, want %d (stderr %s)", got, ExitOK, errw.String())
	}
	jobs, err := st.Load()
	if err != nil || len(jobs) != 1 {
		t.Fatalf("load: %v (%+v)", err, jobs)
	}
	got := jobs[0]
	if got.ID != seeded.ID || got.State != job.StateActive || got.LastRun != nil {
		t.Fatalf("job = %+v, want untouched active (fail-closed placeholders must not run it)", got)
	}
	logData, err := os.ReadFile(filepath.Join(stateDir, "away.log"))
	if err != nil {
		t.Fatalf("read away.log: %v", err)
	}
	if !strings.Contains(string(logData), "gate_unwired") {
		t.Fatalf("away.log lacks the gate_unwired start line:\n%s", logData)
	}
}

func TestTickAllCtxCancelledIs130(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"tick-all"}, StateDir: t.TempDir(), Stdout: &out, Stderr: &errw, Context: ctx}
	if got := Main(cfg); got != ExitSignal {
		t.Fatalf("cancelled tick-all exit = %d, want 130 (stderr %s)", got, errw.String())
	}
}

func TestIdleSourceFakeEnv(t *testing.T) {
	t.Setenv("AWAY_FAKE_IDLE", "1")
	idle := idleSource()
	if _, ok := idle.(tick.FakeIdleSource); !ok {
		t.Fatalf("AWAY_FAKE_IDLE=1 must select tick.FakeIdleSource, got %T", idle)
	}
	if idle.LastRealInput().IsZero() {
		t.Fatal("fake idle must report a non-zero past timestamp")
	}
	// D35b: without the seam the placeholders fail closed — zero-time
	// idle (never "idle") and a power checker that errors, never an
	// open nil gate.
	t.Setenv("AWAY_FAKE_IDLE", "")
	idle = idleSource()
	if idle == nil {
		t.Fatal("without AWAY_FAKE_IDLE the idle placeholder must be wired (fail-closed), got nil")
	}
	if !idle.LastRealInput().IsZero() {
		t.Fatal("placeholder idle must report zero time (unknown -> fails closed)")
	}
	pw := powerSource(nil)
	if _, err := pw.Status(); err == nil {
		t.Fatal("placeholder power checker must error (fail-closed), got nil error")
	}
	// Under the seam the fake power checker allows runs (harness).
	t.Setenv("AWAY_FAKE_IDLE", "1")
	ps, err := powerSource(nil).Status()
	if err != nil || !ps.OnAC {
		t.Fatalf("fake power under AWAY_FAKE_IDLE = %+v, %v; want on-AC allow", ps, err)
	}
}
