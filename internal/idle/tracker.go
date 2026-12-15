package idle

import (
	"time"

	"away/internal/job"
)

// Activity-run constants (this wave; the 60 s gap is the D-noted OPEN
// kept at 60 s as a named constant).
const (
	// ActivityGap is the maximum gap between real-input events for
	// them to belong to the same activity run. A longer gap ends the
	// run: the next event starts a new one, and the old run's clock
	// no longer drives the stop gate.
	ActivityGap = 60 * time.Second
	// ActivityStopAfter is how long the current activity run must
	// last before the tick stop gate ends a running job
	// (killed_by=activity). The run's length is measured from its
	// first event.
	ActivityStopAfter = 5 * time.Minute
)

// Tracker tracks activity runs from an IdleSource's LastRealInput
// stream (v1: GetLastInputInfo on Windows — injected input counts, see
// the package comment; the v1.1 hook filter slots in behind the same
// seam). The zero Tracker is ready to use but must be used with a
// non-nil Source; New enforces that.
type Tracker struct {
	src job.IdleSource

	// lastSeen is the newest input time observed so far (advanced
	// monotonically by Observe). runStart is the first event of the
	// current activity run; lastEvent is the run's newest event. The
	// run is "current" while now is within ActivityGap of lastEvent.
	lastSeen  time.Time
	runStart  time.Time
	lastEvent time.Time
}

// NewTracker builds a Tracker over src. src must be non-nil: a nil
// source is a programming error (there is no meaningful "no input"
// default — the frozen contract defines the zero time as unknown, and
// a nil source cannot even report that), so this panics. The tick
// loop only builds a tracker when its idle seam is wired (tick.go:
// newActivityTracker); production never passes nil.
func NewTracker(src job.IdleSource) *Tracker {
	if src == nil {
		panic("idle: NewTracker called with a nil IdleSource (programming error; the tick loop guards this with opts.Idle != nil)")
	}
	return &Tracker{src: src}
}

// WithSource returns a copy of t reading from src, keeping the activity-run
// state (grace) so swapping in a hook source does not forget a current run.
func (t *Tracker) WithSource(src job.IdleSource) *Tracker {
	c := *t
	c.src = src
	return &c
}

// Observe polls the idle source and updates the activity-run state at
// now. It returns the current run's start time (zero when no run is
// current). A new input event later than lastSeen starts a new run
// when it is more than ActivityGap after the previous event, else it
// extends the current one.
func (t *Tracker) Observe(now time.Time) time.Time {
	li := t.src.LastRealInput()
	if li.IsZero() || !li.After(t.lastSeen) {
		return t.currentRun(now)
	}
	if t.runStart.IsZero() || li.Sub(t.lastEvent) > ActivityGap {
		t.runStart = li // new run: the 61 s gap ended the previous one
	}
	t.lastEvent = li
	t.lastSeen = li
	return t.currentRun(now)
}

// currentRun reports runStart while the run is still current (its last
// event is within ActivityGap of now); an old run that has gone silent
// longer than ActivityGap is over (runStart stays recorded until the
// next event replaces it, but the stop gate no longer sees it).
func (t *Tracker) currentRun(now time.Time) time.Time {
	if t.runStart.IsZero() {
		return time.Time{}
	}
	if now.Sub(t.lastEvent) > ActivityGap {
		return time.Time{}
	}
	return t.runStart
}

// ShouldStop reports whether the current activity run has reached
// ActivityStopAfter at now (killed_by=activity). It polls the source
// first, so callers may treat it as the single stop-gate probe.
func (t *Tracker) ShouldStop(now time.Time) bool {
	t.Observe(now)
	start := t.currentRun(now)
	return !start.IsZero() && now.Sub(start) >= ActivityStopAfter
}
