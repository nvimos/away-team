// tick-all wiring (away-spec.md section 6.2): the CLI builds the seams
// and hands off to internal/tick. Single-instance guard per the spec: a
// second concurrent tick-all refuses with "already running (pid N)".
//
// Gates (D35b, F3): until wave E supplies the real input/power sources,
// the CLI wires FAIL-CLOSED placeholders — an IdleSource returning the
// zero time (the frozen contract defines zero as fail-closed, "not
// idle") and a PowerChecker that logs loudly and errors (the tick
// power gate fails closed on checker errors). Every tick-all start
// logs a gate_unwired line naming the mode, so away.log can always
// distinguish gated from ungated runs. Production tick-all therefore
// runs nothing until wave E lands; no enable-able task can fire an
// ungated run in the interim.
//
// Test-only seam (D32): AWAY_FAKE_IDLE=1 wires tick.FakeIdleSource so
// the idle start gate always passes (and, for the harness, a fake
// always-allow power source alongside it). Without the variable the
// fail-closed placeholders above are wired.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"away/internal/job"
	"away/internal/log"
	"away/internal/store"
	"away/internal/tick"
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
	idle := idleSource()
	power := powerSource(logger)
	// Loud, once per start: which gate implementations are (not) wired
	// (D35b) — away.log must never be ambivalent about gating.
	idleMode, powerMode := "zero_time_fail_closed", "unwired_fail_closed"
	if fakeIdleEnv() {
		idleMode, powerMode = "fake_idle_seam", "fake_power_seam"
	}
	logger.Log("gate_unwired", "",
		job.KV{Key: "idle", Value: idleMode},
		job.KV{Key: "power", Value: powerMode})
	opts := tick.Options{
		Store: st,
		Log:   logger,
		Idle:  idle,
		Power: power,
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

// idleSource resolves the idle seam: AWAY_FAKE_IDLE=1 selects the
// always-idle fake (D32, test-only); anything else wires the
// fail-closed placeholder (zero time = unknown = not idle per the
// frozen contract) until wave E provides the real input source (D35b).
func idleSource() job.IdleSource {
	if fakeIdleEnv() {
		return tick.FakeIdleSource{}
	}
	return zeroIdleSource{}
}

// zeroIdleSource is the fail-closed placeholder IdleSource (D35b): it
// reports unknown input forever, so the tick start gate never passes
// on it. Wave E replaces it with the real GetLastInputInfo source.
type zeroIdleSource struct{}

// LastRealInput implements job.IdleSource with the zero time
// (unknown -> start gate fails closed).
func (zeroIdleSource) LastRealInput() time.Time { return time.Time{} }

// powerSource resolves the power seam: under the D32 test seam it
// selects a fake always-on-AC checker (harness/e2e only); otherwise
// the fail-closed placeholder (D35b) until wave E lands the real
// GetSystemPowerStatus checker.
func powerSource(l job.Logger) job.PowerChecker {
	if fakeIdleEnv() {
		return fakeAllowPower{}
	}
	return unwiredPowerChecker{log: l}
}

// fakeAllowPower is the test-seam PowerChecker: always on AC.
type fakeAllowPower struct{}

// Status implements job.PowerChecker (test seam only).
func (fakeAllowPower) Status() (job.PowerStatus, error) {
	return job.PowerStatus{OnAC: true}, nil
}

// unwiredPowerChecker is the fail-closed placeholder PowerChecker
// (D35b): it logs loudly and returns an error; the tick power gate
// fails closed on checker errors. Unknown battery (255) reported
// successfully via PowerStatus.Unknown remains "no restriction".
type unwiredPowerChecker struct{ log job.Logger }

// Status implements job.PowerChecker (placeholder until wave E).
func (p unwiredPowerChecker) Status() (job.PowerStatus, error) {
	if p.log != nil {
		p.log.Log("gate_unwired", "",
			job.KV{Key: "gate", Value: "power"},
			job.KV{Key: "error", Value: "power checker not wired (wave E pending); failing closed"})
	}
	return job.PowerStatus{}, errors.New("power checker not wired (wave E pending); failing closed")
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
