package idle

import (
	"testing"
	"time"
)

// pollSource feeds Tracker a scripted last-input stream: the caller
// sets the value Observe should see at the next poll (GetLastInputInfo
// semantics: the newest real-input timestamp, repeating when silent).
type pollSource struct{ at time.Time }

func (s *pollSource) LastRealInput() time.Time { return s.at }

func TestTrackerNewRunAfterLongGap(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	src := &pollSource{at: t0}
	tr := NewTracker(src)

	// First event: a run starts at t0 and stays current at t0+30s
	// (within the 60 s ActivityGap, OPEN-3).
	if got := tr.Observe(t0); !got.Equal(t0) {
		t.Fatalf("Observe(%v) run start = %v, want %v", t0, got, t0)
	}
	if got := tr.Observe(t0.Add(30 * time.Second)); !got.Equal(t0) {
		t.Fatalf("30 s after the event, run start = %v, want %v (gap not exceeded)", got, t0)
	}

	// A new event 61 s after the previous one starts a NEW run: the
	// stop gate then measures from the new first event, not the old.
	t2 := t0.Add(30*time.Second + 61*time.Second)
	src.at = t2
	if got := tr.Observe(t2); !got.Equal(t2) {
		t.Fatalf("after a 61 s gap, run start = %v, want the new event %v", got, t2)
	}
}

func TestTrackerExtendsRunWithinGap(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	src := &pollSource{at: t0}
	tr := NewTracker(src)

	if got := tr.Observe(t0); !got.Equal(t0) {
		t.Fatalf("first event run start = %v, want %v", got, t0)
	}
	// Continuous typing: the input timestamp keeps advancing, each
	// event within ActivityGap of the previous one extends the run,
	// and the run start stays at the FIRST event.
	for i := 1; i <= 4; i++ {
		e := t0.Add(time.Duration(i) * 30 * time.Second)
		src.at = e
		if got := tr.Observe(e); !got.Equal(t0) {
			t.Fatalf("event at +%d s within the gap: run start = %v, want the SAME run %v", i*30, got, t0)
		}
	}
	// Still current 59 s after the newest event.
	latest := t0.Add(2 * time.Minute)
	if got := tr.Observe(latest.Add(59 * time.Second)); !got.Equal(t0) {
		t.Fatalf("run current at +59 s past the last event: Observe = %v, want %v", got, t0)
	}
	// Past ActivityGap with no new input the run expires.
	if got := tr.Observe(latest.Add(61 * time.Second)); !got.IsZero() {
		t.Fatalf("run expired after a silent 61 s, Observe returned %v, want zero", got)
	}
}

func TestTrackerShouldStopAfterConfiguredDuration(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	src := &pollSource{at: t0}
	tr := NewTracker(src)

	// Continuous user activity: the input timestamp advances with
	// every poll, so the run stays current. The stop boundary is
	// pinned with LITERAL durations (spec 7.3: 5-minute activity-run
	// grace): 299 s of continuous activity must NOT fire, 300 s must.
	// The run's first event is t0 itself.
	tr.Observe(t0)
	step := 10 * time.Second
	for p := t0.Add(step); !p.After(t0.Add(299 * time.Second)); p = p.Add(step) {
		src.at = p
		tr.Observe(p)
	}
	if tr.ShouldStop(t0.Add(299 * time.Second)) {
		t.Fatal("ShouldStop fired at 299 s of continuous activity, want no stop before 5 minutes")
	}
	end := t0.Add(300 * time.Second)
	src.at = end
	if !tr.ShouldStop(end) {
		t.Fatal("ShouldStop at 300 s (5 minutes) of continuous activity, want stop (killed_by=activity)")
	}

	// The constants must keep matching the literal boundary the spec
	// requires (drift alarm, not a restatement: the behavioural pins
	// above are the proof).
	if ActivityStopAfter != 5*time.Minute {
		t.Fatalf("ActivityStopAfter = %v, spec 7.3 says 5 minutes", ActivityStopAfter)
	}
}

func TestTrackerShouldStopRunExpired(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	src := &pollSource{at: t0}
	tr := NewTracker(src)
	tr.Observe(t0)

	// Events stop: after more than ActivityGap with no new input the
	// run is over and the stop gate must not fire, no matter how much
	// total time has passed since the run started.
	if tr.ShouldStop(t0.Add(ActivityGap + time.Minute)) {
		t.Fatal("stop fired for an expired run (events stopped > ActivityGap ago)")
	}
}

func TestTrackerNoInputNoStop(t *testing.T) {
	src := &pollSource{at: time.Time{}}
	tr := NewTracker(src)
	if got := tr.Observe(time.Now()); !got.IsZero() {
		t.Fatalf("no input: run start = %v, want zero", got)
	}
	if tr.ShouldStop(time.Now()) {
		t.Fatal("ShouldStop without any input ever")
	}
}
