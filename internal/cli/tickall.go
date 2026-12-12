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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"away/internal/idle"
	"away/internal/job"
	"away/internal/log"
	"away/internal/power"
	"away/internal/store"
	"away/internal/tick"
)

// newIdleSource / newPowerSource resolve the production seams; package
// vars so tests can substitute deterministic fakes.
var (
	newIdleSource  = idle.Source
	newPowerSource = power.Checker
)

// runTickAll runs one tick session to completion.
func runTickAll(ctx context.Context, cfg Config, out, errw io.Writer) int {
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

	// Single-instance guard: a session-wide lock named "tick", held for
	// the whole run, with the store's stale reap covering crashed holders.
	guard := &store.Store{Dir: dir, LockTimeout: 100 * time.Millisecond}
	lk, err := guard.AcquireLock("tick")
	if err != nil {
		if errors.Is(err, store.ErrLockBusy) {
			fmt.Fprintf(errw, "already running (pid %s)\n", holderPID(dir))
			return ExitRejected
		}
		fmt.Fprintf(errw, "away tick-all: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = lk.Release() }()

	logger := log.New(dir)
	idleSrc := idleSource()
	pwSrc := powerSource()
	// Loud, once per start: which gate implementations are wired —
	// away.log must never be ambivalent about gating. Modes name the
	// actual implementation (real per-platform source, stub, or the
	// D32 fake seam); runtime fail-closed states stay loud per job
	// (gate_idle / gate_power_error / gate_power_unknown).
	idleMode, powerMode := idlePowerModes()
	logger.Log("gate_mode", "",
		job.KV{Key: "idle", Value: idleMode},
		job.KV{Key: "power", Value: powerMode})
	opts := tick.Options{
		Store: st,
		Log:   logger,
		Idle:  idleSrc,
		Power: pwSrc,
	}
	if err := tick.Run(ctx, opts); err != nil {
		if errors.Is(err, context.Canceled) {
			return ExitSignal
		}
		fmt.Fprintf(errw, "away tick-all: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintln(out, "tick complete")
	return ExitOK
}

// fakeIdleEnv reports the D32 test seam switch.
func fakeIdleEnv() bool { return os.Getenv("AWAY_FAKE_IDLE") == "1" }

// idlePowerModes names the wired implementations for the gate_mode log
// line: the D32 fake seams when AWAY_FAKE_IDLE=1 (the fake wins over
// the real sources), otherwise the platform's real source or stub.
func idlePowerModes() (idleMode, powerMode string) {
	if fakeIdleEnv() {
		return "fake_idle_seam", "fake_power_seam"
	}
	if runtime.GOOS == "windows" {
		return "lastinput_info", "get_system_power_status"
	}
	return "stub_always_idle", "stub_unknown"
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

// holderPID reads the pid from tick.lock's metadata for the refusal message.
// Best effort: "unknown" when unreadable.
func holderPID(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "tick.lock"))
	if err != nil {
		return "unknown"
	}
	var meta struct {
		PID int `json:"pid"`
	}
	if json.Unmarshal(data, &meta) != nil || meta.PID <= 0 {
		return "unknown"
	}
	return fmt.Sprint(meta.PID)
}
