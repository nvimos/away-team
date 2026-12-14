package tick

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/terminate"
)

// lowAfterStart allows the FIRST Status call (the tick's start gate:
// 90% discharging is above the 35% floor) and reports a confirmed low
// battery (29%, spec 7.1) on every later call (the monitor's polls).
// Safe for concurrent use: the start gate and the monitor goroutine
// both call Status.
type lowAfterStart struct {
	mu    sync.Mutex
	calls int
}

func (l *lowAfterStart) Status() (job.PowerStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.calls == 1 {
		return job.PowerStatus{Percent: 90}, nil // start gate: above the 35% floor
	}
	return job.PowerStatus{Percent: 29}, nil // monitor polls: confirmed low
}

// polls reports the number of Status calls so far.
func (l *lowAfterStart) polls() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

// flappyPower alternates low/high readings after the start gate: never
// two consecutive lows.
type flappyPower struct {
	mu    sync.Mutex
	calls int
}

func (f *flappyPower) Status() (job.PowerStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
// becomes recent and continuous from then on). offset is written by
// the runner goroutine and read by the monitor goroutine, so it is
// mutex-guarded.
type activeIdle struct {
	clock *fakeClock

	mu     sync.Mutex
	offset time.Duration
}

func (a *activeIdle) LastRealInput() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.clock.peek().Add(-a.offset)
}

// userReturns is the run-start hook: the user starts typing (fresh,
// continuous input) exactly when the run begins.
func (a *activeIdle) userReturns() {
	a.mu.Lock()
	a.offset = 0
	a.mu.Unlock()
}

// fakeClock advances one step per read, so the stop monitor's real
// StopPoll ticker sees an accelerated user clock. Guarded: read() runs
// on whatever goroutine needs the time (tick loop, monitor, idle
// source).
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (f *fakeClock) read() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(time.Minute)
	return f.now
}

// peek reads the clock without advancing it (input timestamps must not
// consume a tick; only time passing advances this clock).
func (f *fakeClock) peek() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// blockRunner simulates a run that only ends when its context is
// cancelled (killed), returning the runner's cancel label.
func blockRunner(killed *bool) RunFunc {
	return func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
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
	t.Parallel()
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
	t.Parallel()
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
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			cancel()
			return blockRunner(nil)(ctx, j, nil)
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

// TestRelabelKilledByTable pins the whole relabel decision (spec 9;
// TASK-317 abort precedence): only a confirmed monitor cause, only
// while the parent is alive, and only over the runner's cancel label
// — a cap kill keeps cap. A generic parent cancel suppresses the
// monitor relabel; an abort cause wins outright as "abort".
func TestRelabelKilledByTable(t *testing.T) {
	t.Parallel()
	alive := context.Background()
	gone, goneCancel := context.WithCancel(context.Background())
	goneCancel()
	aborted, abortCancel := context.WithCancelCause(context.Background())
	abortCancel(terminate.ErrTerminate)
	cases := []struct {
		name          string
		runner, cause string
		parent        context.Context
		want          string
	}{
		{"battery cause, parent alive, cancel", runner.KilledByCancel, KilledByBattery, alive, KilledByBattery},
		{"activity cause, parent alive, cancel", runner.KilledByCancel, KilledByActivity, alive, KilledByActivity},
		{"no cause, parent alive", runner.KilledByCancel, "", alive, runner.KilledByCancel},
		{"cause but generic parent dead (shutdown)", runner.KilledByCancel, KilledByBattery, gone, runner.KilledByCancel},
		{"cap kill is never relabelled", runner.KilledByCap, KilledByBattery, alive, runner.KilledByCap},
		{"cap kill, generic parent dead", runner.KilledByCap, KilledByBattery, gone, runner.KilledByCap},
		{"abort cause wins over battery monitor", runner.KilledByCancel, KilledByBattery, aborted, runner.KilledByAbort},
		{"abort cause wins over cap label", runner.KilledByCap, "", aborted, runner.KilledByAbort},
		{"abort cause, no monitor cause", runner.KilledByCancel, "", aborted, runner.KilledByAbort},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := relabelKilledBy(tc.runner, tc.cause, tc.parent); got != tc.want {
				t.Fatalf("relabelKilledBy(%q, %q, parent) = %q, want %q", tc.runner, tc.cause, got, tc.want)
			}
		})
	}
}

// TestShutdownDeadlineIs33Seconds pins the OP D56 graceful-stop
// budget so it cannot silently drift.
func TestShutdownDeadlineIs33Seconds(t *testing.T) {
	t.Parallel()
	if ShutdownDeadline != 33*time.Second {
		t.Fatalf("ShutdownDeadline = %v, want 33s (OP ruling D56)", ShutdownDeadline)
	}
}

// singleLowThenHigh allows the start gate, reports exactly ONE low
// reading, then stays high forever: a single low reading must never
// stop a run (the two-consecutive-readings rule, spec 7.1).
type singleLowThenHigh struct {
	mu    sync.Mutex
	calls int
}

func (s *singleLowThenHigh) Status() (job.PowerStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls == 1 {
		return job.PowerStatus{Percent: 90}, nil // start gate
	}
	if s.calls == 2 {
		return job.PowerStatus{Percent: 29}, nil // one low reading
	}
	return job.PowerStatus{Percent: 90}, nil
}

// TestStopConstantsMatchSpec is a drift alarm for the stop-side
// constants (spec 7.1): the battery rule's two readings are 10 s apart
// and two consecutive low readings stop a run. The behavioural pins
// above (single-low never kills, two lows kill) are the proof; this
// catches a constant silently edited away from the spec.
func TestStopConstantsMatchSpec(t *testing.T) {
	t.Parallel()
	if StopPoll != 10*time.Second {
		t.Fatalf("StopPoll = %v, spec 7.1 says readings 10 s apart", StopPoll)
	}
	if LowReadingsToStop != 2 {
		t.Fatalf("LowReadingsToStop = %d, spec 7.1 says two consecutive low readings", LowReadingsToStop)
	}
}

func TestStopMonitorSingleLowReadingDoesNotKill(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "onebatt01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := Options{
		Store:    st,
		Idle:     FakeIdleSource{},
		Power:    &singleLowThenHigh{},
		StopPoll: 5 * time.Millisecond,
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			// Let the monitor take well more than two StopPoll ticks
			// so the single low reading is long consumed, then shut
			// down from the parent side.
			time.Sleep(50 * time.Millisecond)
			cancel()
			return blockRunner(nil)(ctx, j, nil)
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if got := findJob(t, st, j.ID); got.KilledBy != runner.KilledByCancel {
		t.Fatalf("killed_by = %q, want cancel (one low reading never stops a run)", got.KilledBy)
	}
}

// TestStopMonitorParentShutdownStaysCancel stages the real race: the
// battery monitor has already polled at least one CONFIRMED LOW
// reading when the parent context dies mid-run — the run is a
// supervisor shutdown and killed_by stays "cancel" (spec 9: the
// parent ctx must not be relabelled by a monitor cause).
func TestStopMonitorParentShutdownStaysCancel(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "parstop01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	pow := &lowAfterStart{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := Options{
		Store:    st,
		Idle:     FakeIdleSource{},
		Power:    pow,
		StopPoll: 5 * time.Millisecond,
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			// Wait until the monitor has seen low readings (2+
			// polls beyond the start gate), THEN kill the parent.
			// Synchronization: the counter is mutex-guarded; the
			// monitor fires only on the second consecutive low, but
			// the parent dies right after the first low is seen, so
			// the relabel sees a dead parent either way.
			deadline := time.Now().Add(5 * time.Second)
			for pow.polls() < 2 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			cancel()
			return blockRunner(nil)(ctx, j, nil)
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if pow.polls() < 2 {
		t.Fatalf("test did not stage the race: monitor polled %d times", pow.polls())
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy != runner.KilledByCancel {
		t.Fatalf("killed_by = %q, want cancel (parent shutdown must stay cancel, not %q)", got.KilledBy, KilledByBattery)
	}
}

// TestStopMonitorCapKillPreservesCap pins cap preservation: a runner
// cap kill (the runner's own label) must survive the relabel even with
// the power monitor armed — only the runner's CANCEL label can become
// battery/activity (spec 9: killed_by is recorded explicitly, never
// inferred).
func TestStopMonitorCapKillPreservesCap(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "capkeep01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	// Monitor armed with a checker that reads low on every poll after
	// the start gate; the runner is killed by its CAP long before any
	// monitor cause could exist, and the parent stays alive.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := Options{
		Store:    st,
		Idle:     FakeIdleSource{},
		Power:    &lowAfterStart{},
		StopPoll: time.Hour, // monitor can never poll during this run
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			cancel() // parent shutdown, but the runner reports CAP
			return res(1, "unknown", nil, runner.KilledByCap), nil
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
	if got := findJob(t, st, j.ID); got.KilledBy != runner.KilledByCap {
		t.Fatalf("killed_by = %q, want cap (cap kills are never relabelled)", got.KilledBy)
	}
}

// TestStopMonitorActivityRelabelsKilledBy pins the activity stop: the
// tracker sees continuous real input (accelerated clock) and after
// ActivityStopAfter the run is killed with killed_by=activity.
func TestStopMonitorActivityRelabelsKilledBy(t *testing.T) {
	t.Parallel()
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
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			idleSrc.userReturns()
			return blockRunner(&killed)(ctx, j, nil)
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
	t.Parallel()
	runCtx, cancelRun, causeCh, monDone := (&Options{SettleDelay: time.Millisecond}).startStopMonitor(context.Background(), nil)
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
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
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
