// Stop-side monitors (this wave): while a run is in flight the tick
// loop polls the power and idle seams every StopPoll (10 s) and cancels
// the run's own context when a stop condition fires. The runner then
// kills the process tree exactly as for a cap/cancel kill; the
// supervisor owns the killed_by label (battery/activity — the runner
// only ever produces "cap"/"cancel"), set here from the confirmed
// monitor cause, never inferred from exit codes (spec section 9).
package tick

import (
	"context"
	"time"

	"away/internal/idle"
	"away/internal/job"
	"away/internal/power"
	"away/internal/runner"
	"away/internal/terminate"
)

// Stop-side tunables.
const (
	// StopPoll is the stop-side polling cadence during a run: the
	// battery rule wants readings 10 s apart (spec section 7.1), and
	// the activity stop gate polls at the same cadence.
	StopPoll = 10 * time.Second
	// LowReadingsToStop is the number of consecutive low battery
	// readings (StopPoll apart) after which a running job stops
	// (spec section 7.1).
	LowReadingsToStop = 2
)

// KilledBy values produced by the stop monitors (the supervisor-owned
// part of the killed_by vocabulary; "cap"/"cancel" come from the
// runner).
const (
	KilledByBattery  = "battery"
	KilledByActivity = "activity"
)

// stopWatcher polls the injected seams while one run is in flight and
// cancels runCtx exactly once, sending the confirmed cause ("battery"
// or "activity") on cause (buffered, so the send never blocks even if
// the caller never reads).
type stopWatcher struct {
	opts    Options
	tracker *idle.Tracker
	cause   chan string
}

// startStopMonitor arms the stop monitors for one run: it returns a
// derived run context plus a cause channel. When neither seam is wired
// it returns the parent ctx unchanged and a nil channel. The caller
// MUST call the returned cancel when the run returns (normally or not):
// the watcher's only other exit is a stop it fired itself, so without
// the explicit cancel a completed run would leave the watcher parked on
// runCtx forever. The watcher goroutine is waited on via the returned
// done channel after cancel.
func (o *Options) startStopMonitor(ctx context.Context, tracker *idle.Tracker) (runCtx context.Context, cancel context.CancelFunc, cause <-chan string, done chan struct{}) {
	if o.Power == nil && tracker == nil {
		return ctx, nil, nil, nil
	}
	runCtx, cancel = context.WithCancel(ctx)
	w := &stopWatcher{opts: *o, tracker: tracker, cause: make(chan string, 1)}
	done = make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		interval := o.stopPoll()
		t := time.NewTicker(interval)
		defer t.Stop()
		low := 0
		for {
			select {
			case <-runCtx.Done():
				return
			case <-t.C:
				if w.tracker != nil && w.tracker.ShouldStop(o.now()) {
					w.cause <- KilledByActivity
					return
				}
				if o.Power != nil {
					ps, err := o.Power.Status()
					if ps.Unknown && err == nil {
						// Warn-once covers the monitor path too: an
						// unknown percent can first appear mid-run
						// (spec section 7.1 wants one warning per
						// session, not only at the start gate).
						power.WarnUnknownOnce(func(msg string) {
							o.logf("gate_power_unknown", "", job.KV{Key: "note", Value: msg})
						})
					}
					if power.LowReading(ps, err) {
						low++
						if low >= LowReadingsToStop {
							w.cause <- KilledByBattery
							return
						}
					} else {
						low = 0
					}
				}
			}
		}
	}()
	return runCtx, cancel, w.cause, done
}

// stopCause drains the monitor's cause channel after the run returned:
// non-empty only when a monitor fired.
func stopCause(ch <-chan string) string {
	if ch == nil {
		return ""
	}
	select {
	case c := <-ch:
		return c
	default:
		return ""
	}
}

// relabelKilledBy is the whole killed_by relabel decision (spec
// section 9, never inferred; TASK-317 abort precedence):
//
//   - an abort cause on the parent context (terminate/stop/Ctrl-C)
//     wins outright: killed_by=abort, never battery/activity — the
//     relabel is suppressed for an abort cause by giving the abort
//     its own label;
//   - a GENERIC parent cancel (no abort cause) suppresses the
//     battery/activity relabel: a supervisor shutdown stays
//     "cancel";
//   - otherwise a confirmed monitor cause replaces the runner's
//     "cancel" only, and only while the parent is alive — a runner
//     "cap" kill is never relabelled.
//
// cause is the stop monitor's confirmed cause ("" when none fired).
func relabelKilledBy(runnerLabel, cause string, parent context.Context) string {
	if terminate.AbortCauseString(parent) != "" {
		return runner.KilledByAbort
	}
	if parent != nil && parent.Err() != nil {
		return runnerLabel // generic parent cancel: no relabel
	}
	if cause == "" || runnerLabel != runner.KilledByCancel {
		return runnerLabel
	}
	return cause
}

func (o *Options) stopPoll() time.Duration {
	if o.StopPoll > 0 {
		return o.StopPoll
	}
	return StopPoll
}

// newActivityTracker builds the activity-run tracker for one Run
// cycle when the idle seam is wired. It is recreated every cycle (and
// every Run), not kept across cycles: the 10-minute idle START gate
// already blocks runs until the user has been idle that long, so any
// pre-cycle activity run is expired by construction, and activity
// tracking only needs cycle-local memory.
func newActivityTracker(opts Options) *idle.Tracker {
	if opts.Idle == nil {
		return nil
	}
	return idle.NewTracker(opts.Idle)
}
