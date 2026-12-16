package tick

import (
	"context"
	"io"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// resTail is res() with a retained output tail.
func resTail(exit int, remaining string, count *int, killedBy string, tail ...string) runner.RunResult {
	r := res(exit, remaining, count, killedBy)
	r.Tail = tail
	return r
}

// dryRunOutcome is the problem shape: a target that exits 0 and prints
// "remaining work = yes [count=N]" forever.
func dryRunOutcome(count int) runner.RunResult {
	return res(0, "yes", &count, "")
}

// scriptRunner returns a RunFunc playing back outcomes in order; once
// the script is exhausted it replays an unknown-status run, which is
// stall-neutral and lets the supervisor exit (no-progress cycle).
func scriptRunner(t *testing.T, runs *int, script []runner.RunResult) RunFunc {
	t.Helper()
	return func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
		(*runs)++
		if *runs <= len(script) {
			return script[*runs-1], nil
		}
		return res(0, "unknown", nil, ""), nil
	}
}

// TestRunNoProgressStallsAfterThreeStallTicks is the D61 headline: a
// job with a constant "remaining work = yes [count=5]" stalls with
// reason no-progress on the third stall tick, is not picked again, and
// away resume (which resets stall ticks to 0) re-arms it.
func TestRunNoProgressStallsAfterThreeStallTicks(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d61a001")
	j.LastCount = intp(5)
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, &runs, []runner.RunResult{dryRunOutcome(5), dryRunOutcome(5), dryRunOutcome(5)}),
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 3 {
		t.Fatalf("runs = %d, want exactly 3 (stall on the third stall tick)", runs)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateStalled || got.Reason != "no-progress" {
		t.Fatalf("job = %s/%q, want stalled/no-progress", got.State, got.Reason)
	}
	if got.StallTicks != 3 {
		t.Fatalf("stall_ticks = %d, want 3", got.StallTicks)
	}

	// Stalled jobs are not picked again: a second Run with the same
	// options runs nothing (empty queue).
	runs2 := 0
	opts.Runner = scriptRunner(t, &runs2, nil)
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs2 != 0 {
		t.Fatalf("runs after stall = %d, want 0 (stalled job is not picked)", runs2)
	}

	// away resume resets stall ticks to 0: the job runs again and is
	// NOT instantly re-stalled.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				cur[i].State = job.StateActive
				cur[i].Reason = ""
				cur[i].StallTicks = 0
				return cur, nil
			}
		}
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	runs3 := 0
	opts.Runner = scriptRunner(t, &runs3, []runner.RunResult{dryRunOutcome(5)})
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs3 < 1 {
		t.Fatalf("runs after resume = %d, want >= 1 (resumed job is picked again)", runs3)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateActive || got.StallTicks != 1 {
		t.Fatalf("job after resumed run = %s stall=%d, want active stall=1", got.State, got.StallTicks)
	}
}

// TestRunCountDecreaseNeverFlags pins the count check: a job whose
// count decreases (5 -> 4 -> 3) is never flagged.
func TestRunCountDecreaseNeverFlags(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d61b001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, &runs, []runner.RunResult{
			dryRunOutcome(5), dryRunOutcome(4), dryRunOutcome(3),
		})}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 4 {
		// 3 scripted decreasing runs + 1 unknown fallback terminating
		// the loop (a stall-neutral outcome ends the D35a cycle).
		t.Fatalf("runs = %d, want 4", runs)
	}
	if got := findJob(t, st, j.ID); got.State == job.StateStalled || got.StallTicks != 0 {
		t.Fatalf("decreasing-count job stalled (state %s, stall %d)", got.State, got.StallTicks)
	}
}

// TestRunEventualNoNeverFlags pins the reset-on-done rule: two yes runs
// followed by "remaining work = no" end done, never stalled.
func TestRunEventualNoNeverFlags(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d61c001")
	j.LastCount = intp(5)
	st, stored := newTestStore(t, j)
	j = stored[0]
	count := 5
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, new(int), []runner.RunResult{
			dryRunOutcome(5), dryRunOutcome(5), res(0, "no", &count, ""),
		})}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateDone {
		t.Fatalf("state = %s, want done", got.State)
	}
}

// TestRunDifferingOutputConstantCountStalls pins TASK-376 AC4: with the
// output-hash detector removed (D61), differing run output and a
// constant count still stall the job after 3 stall ticks.
func TestRunDifferingOutputConstantCountStalls(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d61d001")
	j.LastCount = intp(5)
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, &runs, []runner.RunResult{
			resTail(0, "yes", intp(5), "", "run one: elapsed 1s", "remaining work = yes [count=5]"),
			resTail(0, "yes", intp(5), "", "run two: elapsed 7s", "still 5 left", "remaining work = yes [count=5]"),
			resTail(0, "yes", intp(5), "", "run three: elapsed 9s", "different again", "remaining work = yes [count=5]"),
		})}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 3 {
		t.Fatalf("runs = %d, want exactly 3 (differing output must still stall)", runs)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateStalled || got.Reason != "no-progress" || got.StallTicks != 3 {
		t.Fatalf("job = %s/%q stall=%d, want stalled/no-progress stall=3", got.State, got.Reason, got.StallTicks)
	}
}

// TestUnknownInTheMiddleKeepsStallTicks pins the conservative mixed-case
// semantics (D33 x D61): an unknown-status run neither adds a stall tick
// nor resets it, so 3 informative yes runs still trip.
func TestUnknownInTheMiddleKeepsStallTicks(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	j := activeJob(t, "d61e001")
	j.LastCount = intp(5)
	for i := 0; i < 2; i++ {
		j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end)
		if j.State == job.StateStalled {
			t.Fatalf("stalled at yes run %d, want trip only on the 3rd", i+1)
		}
		j2, _, _ := applyOutcome(j, res(0, "unknown", nil, ""), nil, end)
		if j2.State == job.StateStalled || j2.StallTicks != j.StallTicks {
			t.Fatalf("unknown run changed stall ticks: %d -> %d (state %s)", j.StallTicks, j2.StallTicks, j2.State)
		}
		j = j2
	}
	j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end)
	if j.State != job.StateStalled || j.Reason != "no-progress" {
		t.Fatalf("job = %s/%q, want stalled/no-progress (unknown must not reset stall ticks)", j.State, j.Reason)
	}
}

// TestStallReasonsAreIndependent pins reason independence: cap-loop
// leaves stall ticks alone, no-progress carries no cap timeout, and
// cap-kills leave stall ticks unchanged.
func TestStallReasonsAreIndependent(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	// cap-loop: 3 cap-kills, stall ticks untouched.
	j := activeJob(t, "d61f001")
	j.ConsecutiveTimeouts = 2
	j2, _, _ := applyOutcome(j, res(1, "unknown", nil, runner.KilledByCap), nil, end)
	if j2.State != job.StateStalled || j2.Reason != "cap-loop" {
		t.Fatalf("cap-kill trip = %s/%q, want stalled/cap-loop", j2.State, j2.Reason)
	}
	if j2.StallTicks != 0 {
		t.Fatalf("cap-loop polluted stall_ticks: %d", j2.StallTicks)
	}

	// A cap-kill leaves existing stall ticks unchanged.
	j = activeJob(t, "d61f002")
	j.StallTicks = 2
	j2, _, _ = applyOutcome(j, res(1, "unknown", nil, runner.KilledByCap), nil, end)
	if j2.State == job.StateStalled || j2.StallTicks != 2 {
		t.Fatalf("cap-kill changed stall ticks: state %s stall %d, want active 2", j2.State, j2.StallTicks)
	}

	// no-progress: 3 yes stall ticks, timeouts untouched.
	j = activeJob(t, "d61f003")
	j.LastCount = intp(5)
	for i := 0; i < 3; i++ {
		j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end)
	}
	if j.State != job.StateStalled || j.Reason != "no-progress" {
		t.Fatalf("no-progress trip = %s/%q, want stalled/no-progress", j.State, j.Reason)
	}
	if j.ConsecutiveTimeouts != 0 {
		t.Fatalf("no-progress polluted consecutive_timeouts: %d", j.ConsecutiveTimeouts)
	}
}
