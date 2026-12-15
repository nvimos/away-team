// tick-all wiring (away-spec.md section 6.2): the CLI builds the seams
// and hands off to internal/tick. Single-instance guard per the spec: a
// second concurrent tick-all refuses with "already running (pid N)".
//
// Gates: wave E wires the REAL sources here — idle.Source()
// (GetLastInputInfo on Windows; non-Windows stub reports always-idle)
// and power.Checker() (GetSystemPowerStatus on Windows; non-Windows
// stub reports unknown = no restriction). Runtime fail-closed states
// stay loud per job: an unknown/zero last-input time fails the idle
// start gate (gate_idle), a checker error fails closed (gate_power_error),
// and an unknown battery percent warns once per session (spec 7.1).
// Every tick-all start logs a gate_mode line naming the wired
// implementations, so away.log can always distinguish gated from
// ungated runs.
//
// Test-only seam (D32): AWAY_FAKE_IDLE=1 wires tick.FakeIdleSource so
// the idle start gate always passes (and, for the harness, a fake
// always-allow power source alongside it). The fake wins over the real
// sources. Without the variable the real sources are wired.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	awayconfig "away/internal/config"
	"away/internal/idle"
	"away/internal/job"
	"away/internal/log"
	"away/internal/power"
	"away/internal/store"
	"away/internal/tick"
)

// newIdleSource / newPowerSource resolve the production seams; package
// vars so tests can substitute deterministic fakes. realIdleSource /
// realPowerSource are fixed references to the constructors: the
// gate_mode reporters use them to decide whether the wired source is
// the platform's real implementation, even when a test has swapped
// newIdleSource/newPowerSource.
var (
	newIdleSource   = idle.Source
	newPowerSource  = power.Checker
	realIdleSource  = idle.Source
	realPowerSource = power.Checker
)

// runTickAll runs one tick session to completion.
func runTickAll(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	if code := noArgsCmd("tick-all", argv, "away tick-all", out, errw); code != -1 {
		return code
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away tick-all: %v\n", err)
		return ExitRejected
	}

	// Stop watcher (TASK-317): register BEFORE the tick lock, so a
	// `terminate`/`stop` can reach this supervisor even while it is
	// still starting. Cleanup runs on every exit path below.
	stopCtx, cleanupStop, reg := startStopWatcher(ctx, errw, dir, "tick-all")
	defer cleanupStop()

	// Single-instance guard: a session-wide lock named "tick", held for
	// the whole run, with the store's stale reap covering crashed holders.
	guard := &store.Store{Dir: dir, LockTimeout: 100 * time.Millisecond}
	lk, err := guard.AcquireLock("tick")
	if err != nil {
		if errors.Is(err, store.ErrLockBusy) {
			fmt.Fprintf(errw, "already running (pid %s)\n", holderPID(dir, "tick"))
			return ExitRejected
		}
		fmt.Fprintf(errw, "away tick-all: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = lk.Release() }()

	logger := log.New(dir)
	// Wire the hook watchdog's logger to away.log (v1.1 hook source).
	idle.SetHookLogger(logger)
	// Config knobs (idle-only mode, hang-around, restart interval).
	// A missing/unusable config falls back to the built-in defaults.
	cfgFile, _ := awayconfig.Load(dir)
	idleOnly := true
	hangAround := false
	restartEvery := time.Duration(awayconfig.DefaultRestartEveryMinutes) * time.Minute
	if cfgFile != nil {
		if cfgFile.Idle.IdleOnly != nil {
			idleOnly = *cfgFile.Idle.IdleOnly
		}
		if cfgFile.Idle.HangAround != nil {
			hangAround = *cfgFile.Idle.HangAround
		}
		if cfgFile.Task.RestartEveryMinutes > 0 {
			restartEvery = time.Duration(cfgFile.Task.RestartEveryMinutes) * time.Minute
		}
	}
	idleSrc := idleSource()
	if !idleOnly {
		// Disable idle-only mode: run regardless of input activity.
		idleSrc = tick.FakeIdleSource{}
	}
	pwSrc := powerSource()
	// Loud, once per start: which gate implementations are wired —
	// away.log must never be ambivalent about gating. Modes are
	// derived from the ACTUAL wired implementation (the D32 fake seam,
	// the constructor-reported platform source, or — for a substituted
	// test source — the concrete type); runtime fail-closed states
	// stay loud per job (gate_idle / gate_power_error /
	// gate_power_unknown).
	logger.Log("gate_mode", "",
		job.KV{Key: "idle", Value: idleMode(idleSrc)},
		job.KV{Key: "power", Value: powerMode(pwSrc)})
	ver := cfg.Version
	if ver == "" {
		ver = VersionFallback
	}
	startHook := hookStarterFor(idleSrc)
	opts := tick.Options{
		StartHook:    startHook,
		Store:        st,
		Log:          logger,
		Idle:         idleSrc,
		Power:        pwSrc,
		Away:         ver,
		ToolConfig:   cfg.toolConfig,
		HangAround:   hangAround,
		RestartEvery: restartEvery,
	}
	if reg != nil {
		// Registry tracks the job this supervisor is running, so
		// `away stop <id>` finds it (TASK-317).
		opts.OnRunJob = func(id string) { _ = reg.SetJob(id) }
	}
	if err := tick.Run(stopCtx, opts); err != nil {
		if code := abortExitCode(stopCtx); code != -1 {
			return code
		}
		if errors.Is(err, context.Canceled) {
			return ExitSignal
		}
		fmt.Fprintf(errw, "away tick-all: %v\n", err)
		return ExitRejected
	}
	if code := abortExitCode(stopCtx); code != -1 {
		return code
	}
	fmt.Fprintln(out, "tick complete")
	return ExitOK
}

// fakeIdleEnv reports the D32 test seam switch.
func fakeIdleEnv() bool { return os.Getenv("AWAY_FAKE_IDLE") == "1" }

// idleMode names the wired idle implementation for the gate_mode log:
// the D32 fake seam, the constructor-reported platform mode when the
// real source is wired, or the concrete type for any other (test)
// source — the log names what is actually running, never a GOOS/env
// guess.
func idleMode(src job.IdleSource) string {
	if _, ok := src.(tick.FakeIdleSource); ok {
		return "fake_idle_seam"
	}
	if reflect.TypeOf(src) == reflect.TypeOf(realIdleSource()) {
		return idle.SourceMode()
	}
	return fmt.Sprintf("%T", src)
}

// powerMode is idleMode's counterpart for the power checker.
func powerMode(src job.PowerChecker) string {
	if _, ok := src.(fakeAllowPower); ok {
		return "fake_power_seam"
	}
	if reflect.TypeOf(src) == reflect.TypeOf(realPowerSource()) {
		return power.CheckerMode()
	}
	return fmt.Sprintf("%T", src)
}

// idleSource resolves the idle seam: AWAY_FAKE_IDLE=1 selects the
// always-idle fake (D32, test-only, wins over real sources); anything
// else wires the real source — GetLastInputInfo on Windows, the
// always-idle stub elsewhere (D30).
func idleSource() job.IdleSource {
	if fakeIdleEnv() {
		return tick.FakeIdleSource{}
	}
	return newIdleSource()
}

// powerSource resolves the power seam: under the D32 test seam it
// selects a fake always-on-AC checker (harness/e2e only, wins over the
// real checker); otherwise the real source — GetSystemPowerStatus on
// Windows, an unknown-reporting stub elsewhere (D30).
func powerSource() job.PowerChecker {
	if fakeIdleEnv() {
		return fakeAllowPower{}
	}
	return newPowerSource()
}

// fakeAllowPower is the test-seam PowerChecker: always on AC.
type fakeAllowPower struct{}

// Status implements job.PowerChecker (test seam only).
func (fakeAllowPower) Status() (job.PowerStatus, error) {
	return job.PowerStatus{OnAC: true}, nil
}

// holderPID reads the pid of the lock holder from the sidecar file the
// acquirer writes (<name>.lock.pid — the lock file itself is unreadable
// while its byte range is held). Stale sidecars happen after a crash,
// so the pid is liveness-checked; best effort "unknown" otherwise.
func holderPID(dir, lockName string) string {
	data, err := os.ReadFile(filepath.Join(dir, lockName+".lock.pid"))
	if err != nil {
		return "unknown"
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return "unknown"
	}
	if alive := (&store.Store{Dir: dir}).PIDAlive(pid, 0); !alive {
		return "unknown"
	}
	return fmt.Sprint(pid)
}

// hookStarterFor returns the hook starter for --ui runs: nil for the fake
// idle seam (AWAY_FAKE_IDLE=1 never installs hooks, TASK-353).
func hookStarterFor(idleSrc job.IdleSource) func() (job.IdleSource, func()) {
	if _, fake := idleSrc.(tick.FakeIdleSource); fake {
		return nil
	}
	return idle.StartHook
}
