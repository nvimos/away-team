// tick-all wiring (away-spec.md section 6.2): the CLI builds the real seams
// and hands off to internal/tick. Single-instance guard per the spec: a
// second concurrent tick-all refuses with "already running (pid N)".
//
// Test-only seam (D32): AWAY_FAKE_IDLE=1 wires tick.FakeIdleSource so the
// idle start gate always passes. Production invocations ignore the variable;
// the real IdleSource arrives with wave E (until then the gate is open).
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

	opts := tick.Options{
		Store: st,
		Log:   log.New(dir),
		Idle:  idleSource(),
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

// idleSource resolves the idle seam: AWAY_FAKE_IDLE=1 selects the always-idle
// fake (D32, test-only); anything else leaves the gate open until wave E
// provides the real input source.
func idleSource() job.IdleSource {
	if os.Getenv("AWAY_FAKE_IDLE") == "1" {
		return tick.FakeIdleSource{}
	}
	return nil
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
