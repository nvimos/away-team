// TASK-353: the input hook exists only while a --ui run lives. Seam
// fakes only; no real hook is installed.
package tick

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// hookProbe records StartHook/stop calls and whether the run was in
// flight at each moment.
type hookProbe struct {
	starts, stops atomic.Int32
	running       atomic.Bool
	startedIdle   atomic.Bool // run was NOT in flight at start
	stoppedAfter  atomic.Bool // run had returned at stop
}

func (p *hookProbe) start() (job.IdleSource, func()) {
	p.starts.Add(1)
	p.startedIdle.Store(!p.running.Load())
	return FakeIdleSource{}, func() {
		p.stops.Add(1)
		p.stoppedAfter.Store(!p.running.Load())
	}
}

func runWithHook(t *testing.T, ui bool, runnerFn func(p *hookProbe) RunFunc, ctx context.Context) *hookProbe {
	t.Helper()
	j := activeJob(t, "hook001")
	j.UI = ui
	st, _ := newTestStore(t, j)
	p := &hookProbe{}
	opts := Options{
		Store: st, Idle: FakeIdleSource{}, StartHook: p.start,
		Runner: runnerFn(p), Infra: map[string]int{}, SettleDelay: time.Millisecond,
	}
	_ = Run(ctx, opts)
	return p
}

func okRunner(p *hookProbe) RunFunc {
	return func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
		p.running.Store(true)
		defer p.running.Store(false)
		return res(0, "no", nil, ""), nil
	}
}

func TestHookNotStartedForNonUIRun(t *testing.T) {
	t.Parallel()
	p := runWithHook(t, false, okRunner, context.Background())
	if p.starts.Load() != 0 || p.stops.Load() != 0 {
		t.Fatalf("hook starts=%d stops=%d for a non-UI run, want 0/0", p.starts.Load(), p.stops.Load())
	}
}

func TestHookStartsAndStopsAroundUIRun(t *testing.T) {
	t.Parallel()
	p := runWithHook(t, true, okRunner, context.Background())
	if p.starts.Load() != 1 || p.stops.Load() != 1 {
		t.Fatalf("hook starts=%d stops=%d, want 1/1", p.starts.Load(), p.stops.Load())
	}
	if !p.startedIdle.Load() || !p.stoppedAfter.Load() {
		t.Fatalf("hook must start before the run and stop after it (before=%v after=%v)",
			p.startedIdle.Load(), p.stoppedAfter.Load())
	}
}

func TestHookStopsWhenUIRunIsKilled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := runWithHook(t, true, func(p *hookProbe) RunFunc {
		return func(rc context.Context, _ job.Job, _ io.Writer) (runner.RunResult, error) {
			p.running.Store(true)
			defer p.running.Store(false)
			cancel() // kill/cancel path
			<-rc.Done()
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		}
	}, ctx)
	if p.starts.Load() != 1 || p.stops.Load() != 1 || !p.stoppedAfter.Load() {
		t.Fatalf("hook starts=%d stops=%d afterRun=%v on kill, want 1/1/true",
			p.starts.Load(), p.stops.Load(), p.stoppedAfter.Load())
	}
}

func TestHookStopsWhenUIRunTimesOut(t *testing.T) {
	t.Parallel()
	p := runWithHook(t, true, func(p *hookProbe) RunFunc {
		return func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			p.running.Store(true)
			defer p.running.Store(false)
			return res(1, "unknown", nil, runner.KilledByCap), nil
		}
	}, context.Background())
	// A failed run is retried, so starts may exceed 1; each start must stop.
	if p.starts.Load() < 1 || p.starts.Load() != p.stops.Load() || !p.stoppedAfter.Load() {
		t.Fatalf("hook starts=%d stops=%d afterRun=%v on timeout, want starts>=1, equal stops, true",
			p.starts.Load(), p.stops.Load(), p.stoppedAfter.Load())
	}
}
