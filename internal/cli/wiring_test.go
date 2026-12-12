package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"away/internal/idle"
	"away/internal/job"
	"away/internal/power"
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

// zeroIdleSource is a deterministic fail-closed idle source for tests:
// the frozen contract defines the zero time as unknown -> "not idle".
type zeroIdleSource struct{}

func (zeroIdleSource) LastRealInput() time.Time { return time.Time{} }

// errPowerChecker is a deterministic fail-closed power checker for
// tests: checker errors fail closed (D35b).
type errPowerChecker struct{}

func (errPowerChecker) Status() (job.PowerStatus, error) {
	return job.PowerStatus{}, errors.New("injected checker failure")
}

// TestTickAllFailClosedSourcesPin pins the fail-closed behaviour through
// the real CLI path with injected unknown-reading sources: the job is
// untouched and the per-job gate lines are loud in away.log.
func TestTickAllFailClosedSourcesPin(t *testing.T) {
	// Clear the ambient fake-idle switch: these scenarios wire their
	// own sources explicitly.
	t.Setenv("AWAY_FAKE_IDLE", "")
	// Scenario 1: unknown last-input time fails the idle start gate
	// closed; the cycle stops there, so the log shows gate_idle (and
	// the job is untouched).
	newIdleSource = func() job.IdleSource { return zeroIdleSource{} }
	t.Cleanup(func() { newIdleSource, newPowerSource = idle.Source, power.Checker })
	runTickAllUntouchedJob := func(t *testing.T) string {
		t.Helper()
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
			t.Fatalf("job = %+v, want untouched active (unknown readings must fail closed)", got)
		}
		logData, err := os.ReadFile(filepath.Join(stateDir, "away.log"))
		if err != nil {
			t.Fatalf("read away.log: %v", err)
		}
		return string(logData)
	}

	logText := runTickAllUntouchedJob(t)
	// gate_mode must be honest about the substituted source: the log
	// names the actual wired idle type, never a real idle mode it is
	// not running. Power is still the real checker here, so its
	// constructor-reported mode is correct.
	if !strings.Contains(logText, "gate_mode") ||
		!strings.Contains(logText, "idle=cli.zeroIdleSource") ||
		strings.Contains(logText, "idle=lastinput_info") ||
		!strings.Contains(logText, "power="+power.CheckerMode()) {
		t.Fatalf("away.log gate_mode must name the substituted idle type and the real power mode:\n%s", logText)
	}
	if !strings.Contains(logText, "gate_idle") {
		t.Fatalf("away.log must keep the fail-closed idle state loud (gate_idle):\n%s", logText)
	}

	// Scenario 2: a checker ERROR (as opposed to an unknown reading)
	// fails closed too — with the idle gate open the cycle reaches the
	// power gate and logs gate_power_error.
	newIdleSource = func() job.IdleSource { return tick.FakeIdleSource{} }
	newPowerSource = func() job.PowerChecker { return errPowerChecker{} }
	logText = runTickAllUntouchedJob(t)
	if !strings.Contains(logText, "gate_power_error") {
		t.Fatalf("away.log must keep the fail-closed power state loud (gate_power_error):\n%s", logText)
	}
	if !strings.Contains(logText, "idle=fake_idle_seam") ||
		!strings.Contains(logText, "power=cli.errPowerChecker") {
		t.Fatalf("gate_mode must name the wired fake seam and the substituted checker:\n%s", logText)
	}
}

// TestTickAllGateModeNamesRealSources runs the default (no fake env)
// path with the real source constructors against an empty queue and
// asserts the gate_mode line names the platform's real modes.
func TestTickAllGateModeNamesRealSources(t *testing.T) {
	t.Setenv("AWAY_FAKE_IDLE", "")
	stateDir := t.TempDir()
	var out, errw bytes.Buffer
	cfg := Config{Args: []string{"tick-all"}, StateDir: stateDir, Stdout: &out, Stderr: &errw, Context: context.Background()}
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("tick-all exit = %d, stderr %s", got, errw.String())
	}
	logData, err := os.ReadFile(filepath.Join(stateDir, "away.log"))
	if err != nil {
		t.Fatalf("read away.log: %v", err)
	}
	logText := string(logData)
	// Platform-independent: the mode names come from the constructors'
	// own reporters, compared against what the constructors report on
	// THIS host (no GOOS branching).
	wantIdle, wantPower := idle.SourceMode(), power.CheckerMode()
	if !strings.Contains(logText, "gate_mode") ||
		!strings.Contains(logText, "idle="+wantIdle) ||
		!strings.Contains(logText, "power="+wantPower) {
		t.Fatalf("away.log gate_mode = want idle=%s power=%s, got:\n%s", wantIdle, wantPower, logText)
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
	src := idleSource()
	if _, ok := src.(tick.FakeIdleSource); !ok {
		t.Fatalf("AWAY_FAKE_IDLE=1 must select tick.FakeIdleSource, got %T", src)
	}
	if src.LastRealInput().IsZero() {
		t.Fatal("fake idle must report a non-zero past timestamp")
	}
	if ps, err := powerSource().Status(); err != nil || !ps.OnAC {
		t.Fatalf("fake power under AWAY_FAKE_IDLE = %+v, %v; want on-AC allow", ps, err)
	}

	// Without the seam the REAL sources are wired (wave E): the same
	// dynamic types idle.Source()/power.Checker() return, per platform.
	t.Setenv("AWAY_FAKE_IDLE", "")
	src = idleSource()
	if src == nil {
		t.Fatal("without AWAY_FAKE_IDLE the real idle source must be wired, got nil")
	}
	if reflect.TypeOf(src) != reflect.TypeOf(newIdleSource()) {
		t.Fatalf("idle source = %T, want the real idle.Source() type %T", src, newIdleSource())
	}
	pw := powerSource()
	if pw == nil {
		t.Fatal("without AWAY_FAKE_IDLE the real power source must be wired, got nil")
	}
	if reflect.TypeOf(pw) != reflect.TypeOf(newPowerSource()) {
		t.Fatalf("power source = %T, want the real power.Checker() type %T", pw, newPowerSource())
	}

	// The mode names follow the wired implementation on this host, and
	// the D32 fake wins over the real sources in the mode log too.
	if got := idleMode(idleSource()); got != idle.SourceMode() {
		t.Fatalf("real idle mode = %q, want the constructor-reported %q", got, idle.SourceMode())
	}
	if got := powerMode(powerSource()); got != power.CheckerMode() {
		t.Fatalf("real power mode = %q, want the constructor-reported %q", got, power.CheckerMode())
	}
	t.Setenv("AWAY_FAKE_IDLE", "1")
	if got := idleMode(idleSource()); got != "fake_idle_seam" {
		t.Fatalf("fake idle mode = %q, want fake_idle_seam (D32 fake must win)", got)
	}
	if got := powerMode(powerSource()); got != "fake_power_seam" {
		t.Fatalf("fake power mode = %q, want fake_power_seam (D32 fake must win)", got)
	}
}
