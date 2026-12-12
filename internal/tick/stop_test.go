package tick

import (
	"context"
	"errors"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// lowAfterStart allows the FIRST Status call (the tick's start gate:
// 90% discharging is above the 35% floor) and reports a confirmed low
// battery (29%, spec 7.1) on every later call (the monitor's polls).
type lowAfterStart struct{ calls int }

func (l *lowAfterStart) Status() (job.PowerStatus, error) {
	l.calls++
	if l.calls == 1 {
		return job.PowerStatus{Percent: 90}, nil // start gate: above the 35% floor
	}
	return job.PowerStatus{Percent: 29}, nil // monitor polls: confirmed low
}

// flappyPower alternates low/high readings after the start gate: never
// two consecutive lows.
type flappyPower struct{ calls int }

func (f *flappyPower) Status() (job.PowerStatus, error) {
	f.calls++
	if f.calls == 1 {
		return job.PowerStatus{Percent: 90}, nil // start gate: allowed
	}
	if f.calls%2 == 0 {
		return job.PowerStatus{Percent: 29}, nil
	}
	return job.PowerStatus{Percent: 90}, nil
}

// activeIdle models a user who is idle 11 minutes at the start gate
// and comes back the moment the run starts: LastRealInput returns
// clock.now - offset, and the run-start hook sets offset to 0 (input
// becomes recent and continuous from then on).
type activeIdle struct {
	clock  *fakeClock
	offset time.Duration
}

func (a *activeIdle) LastRealInput() time.Time { return a.clock.now.Add(-a.offset) }

// userReturns is the run-start hook: the user starts typing (fresh,
// continuous input) exactly when the run begins.
func (a *activeIdle) userReturns() { a.offset = 0 }

// fakeClock advances one step per read, so the stop monitor's real
// StopPoll ticker sees an accelerated user clock.
type fakeClock struct{ now time.Time }

func (f *fakeClock) read() time.Time {
	f.now = f.now.Add(time.Minute)
	return f.now
}

// blockRunner simulates a run that only ends when its context is
// cancelled (killed), returning the runner's cancel label.
func blockRunner(killed *bool) RunFunc {
	return func(ctx context.Context, j job.Job) (runner.RunResult, error) {
		<-ctx.Done()
		if killed != nil {
			*killed = true
		}
		return res(1, "unknown", nil, runner.KilledByCancel), nil
	}
}

// TestStopMonitorBatteryRelabelsKilledBy pins the battery stop rule end
// to end: two consecutive low readings (StopPoll apart) cancel the run
// and the supervisor relabels killed_by=battery — only because the
// PARENT context is still alive (the runner's cancel label is replaced
// by the confirmed monitor cause, spec 9).
func TestStopMonitorBatteryRelabelsKilledBy(t *testing.T) {
	j := activeJob(t, "battstop1")
	st, stored := newTestStore(t, j)
	j = stored[0]
	killed := false
	opts := Options{
		Store:       st,
		Idle:        FakeIdleSource{},
		Power:       &lowAfterStart{},
		StopPoll:    10 * time.Millisecond,
		Runner:      blockRunner(&killed),
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if !killed {
		t.Fatal("runner was never cancelled by the battery monitor")
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy != KilledByBattery {
		t.Fatalf("killed_by = %q, want %q (monitor cause must relabel the runner's cancel)", got.KilledBy, KilledByBattery)
	}
	// A battery kill is stall-neutral: the job stays active.
	if got.State != job.StateActive {
		t.Fatalf("battery kill changed state to %s, want active (stall-neutral)", got.State)
	}
}

// TestStopMonitorNotTwoReadingsYetDoesNotKill: one low reading (and a
// high reading in between) must not kill — the two-consecutive rule.
func TestStopMonitorNotTwoReadingsYetDoesNotKill(t *testing.T) {
	j := activeJob(t, "battalt01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	// Alternate low/high after the start gate: never two consecutive
	// lows. Dozens of polls happen before the parent cancel lands.

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := Options{
		Store:    st,
		Idle:     FakeIdleSource{},
		Power:    &flappyPower{},
		StopPoll: 5 * time.Millisecond,
		Runner: func(ctx context.Context, j job.Job) (runner.RunResult, error) {
			cancel()
			return blockRunner(nil)(ctx, j)
		},
		SettleDelay: time.Millisecond,
	}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy == KilledByBattery {
		t.Fatalf("flapping readings produced a battery kill: killed_by=%q", got.KilledBy)
	}
	if got.KilledBy != runner.KilledByCancel {
		t.Fatalf("killed_by = %q, want cancel (parent shutdown, never 2 consecutive lows)", got.KilledBy)
	}
}

// TestStopMonitorParentShutdownStaysCancel pins the "cancel wins" rule:
// when the parent context dies during the run, the run is a supervisor
// shutdown — killed_by stays "cancel" even though the battery monitor
// has seen low readings.
func TestStopMonitorParentShutdownStaysCancel(t *testing.T) {
	j := activeJob(t, "parstop01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	killed := false
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := Options{
		Store:    st,
		Idle:     FakeIdleSource{},
		Power:    &lowAfterStart{},
		StopPoll: 100 * time.Millisecond,
		Runner: func(ctx context.Context, j job.Job) (runner.RunResult, error) {
			cancel()
			return blockRunner(&killed)(ctx, j)
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy != runner.KilledByCancel {
		t.Fatalf("killed_by = %q, want cancel (parent shutdown must stay cancel, not %q)", got.KilledBy, KilledByBattery)
	}
}

// TestStopMonitorActivityRelabelsKilledBy pins the activity stop: the
// tracker sees continuous real input (accelerated clock) and after
// ActivityStopAfter the run is killed with killed_by=activity.
func TestStopMonitorActivityRelabelsKilledBy(t *testing.T) {
	j := activeJob(t, "actstop01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	clk := &fakeClock{now: time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)}
	idleSrc := &activeIdle{clock: clk, offset: 11 * time.Minute}
	killed := false
	opts := Options{
		Store:    st,
		Idle:     idleSrc,
		Now:      clk.read,
		StopPoll: 10 * time.Millisecond,
		Runner: func(ctx context.Context, j job.Job) (runner.RunResult, error) {
			idleSrc.userReturns()
			return blockRunner(&killed)(ctx, j)
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if !killed {
		t.Fatal("runner was never cancelled by the activity monitor")
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy != KilledByActivity {
		t.Fatalf("killed_by = %q, want %q (5 minutes of continuous activity)", got.KilledBy, KilledByActivity)
	}
}

// TestStopMonitorInertWithoutSeams pins the inert case: with neither
// the power seam nor the idle seam wired the monitor never fires and a
// killed run keeps the runner's own label.
func TestStopMonitorInertWithoutSeams(t *testing.T) {
	runCtx, cancelRun, causeCh, monDone := (&Options{}).startStopMonitor(context.Background(), nil)
	if runCtx == nil {
		t.Fatal("runCtx must be the parent ctx when inert")
	}
	if cancelRun != nil || causeCh != nil || monDone != nil {
		t.Fatalf("inert monitor returned non-nil cancel/cause/done: %v %v %v", cancelRun, causeCh, monDone)
	}
	if got := stopCause(causeCh); got != "" {
		t.Fatalf("stopCause(nil) = %q, want empty", got)
	}

	// End to end: a runner-side cancel (e.g. a cap kill) with no seams
	// wired stays cancel — nothing relabels it.
	j := activeJob(t, "inert001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{
		Store: st,
		Runner: func(context.Context, job.Job) (runner.RunResult, error) {
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		},
		SettleDelay: time.Millisecond,
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got := findJob(t, st, j.ID); got.KilledBy != runner.KilledByCancel {
		t.Fatalf("killed_by = %q, want the runner's own cancel (no seams wired)", got.KilledBy)
	}
}
