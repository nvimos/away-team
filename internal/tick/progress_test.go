package tick

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// resTail is res() with a retained output tail (what the D38 hash sees).
// The status line sits inside the tail, as the real runner captures it.
func resTail(exit int, remaining string, count *int, killedBy string, tail ...string) runner.RunResult {
	r := res(exit, remaining, count, killedBy)
	r.Tail = tail
	return r
}

// dryRunOutcome is the D38 problem shape: a dry-run target that exits 0
// and prints the identical status line (inside otherwise identical
// output) forever.
func dryRunOutcome(count int) runner.RunResult {
	line := "remaining work = yes [count=" + itoa(count) + "]"
	return resTail(0, "yes", &count, "", "heading", line, "tail line")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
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

// TestRunNoProgressStallsAfterThreeIdenticalRuns is the D38 headline:
// a dry-run job printing the identical "remaining work = yes [count=5]"
// output is stalled with reason no-progress after exactly 3 identical
// runs, is not picked again, and an owner resume (away resume) re-arms
// it: the stale streak is discarded and detection restarts from zero.
func TestRunNoProgressStallsAfterThreeIdenticalRuns(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d38a001")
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
		t.Fatalf("runs = %d, want exactly 3 (stall on the third identical run)", runs)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateStalled || got.Reason != "no-progress" {
		t.Fatalf("job = %s/%q, want stalled/no-progress", got.State, got.Reason)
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

	// Owner resume: state back to active. The same supervisor state
	// (shared Progress map) must discard the stale streak: the job
	// runs again and is NOT instantly re-stalled.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				cur[i].State = job.StateActive
				cur[i].Reason = ""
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
	if got := findJob(t, st, j.ID); got.State != job.StateActive {
		t.Fatalf("state after resumed run = %s, want active (streak restarted, not inherited)", got.State)
	}
}

// TestRunCountDecreaseNeverFlags pins the count check: a job whose
// count decreases (5 -> 4 -> 3) is never flagged, even though the
// status lines repeat within each value.
func TestRunCountDecreaseNeverFlags(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d38b001")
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
	if got := findJob(t, st, j.ID); got.State == job.StateStalled {
		t.Fatalf("decreasing-count job stalled with reason %q", got.Reason)
	}
}

// TestRunEventualNoNeverFlags pins the reset-on-done rule: two identical
// runs followed by "remaining work = no" end done, never stalled.
func TestRunEventualNoNeverFlags(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d38c001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	count := 5
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, new(int), []runner.RunResult{
			dryRunOutcome(5), dryRunOutcome(5), resTail(0, "no", &count, "", "remaining work = no [count=5]"),
		})}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateDone {
		t.Fatalf("state = %s, want done", got.State)
	}
}

// TestRunNoisyOutputDoesNotFlag pins the D38 trip condition: constant
// count with output that differs between runs is never flagged (count-
// only regression is not detection; noisy output defeats the hash, the
// count check is the primary signal for counted jobs).
func TestRunNoisyOutputDoesNotFlag(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "d38d001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: scriptRunner(t, &runs, []runner.RunResult{
			dryRunOutcome(5),
			resTail(0, "yes", intp(5), "", "heading CHANGED", "remaining work = yes [count=5]", "tail line"),
			dryRunOutcome(5),
			resTail(0, "yes", intp(5), "", "heading CHANGED AGAIN", "remaining work = yes [count=5]", "tail line"),
		})}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 5 {
		// 4 scripted noisy runs + 1 unknown fallback terminating the loop.
		t.Fatalf("runs = %d, want 5", runs)
	}
	if got := findJob(t, st, j.ID); got.State == job.StateStalled {
		t.Fatalf("noisy-output job stalled with reason %q", got.Reason)
	}
}

// TestUnknownInTheMiddleSkipsStreak pins the conservative mixed-case
// semantics (D33 x D38): an unknown-status run neither extends nor
// resets the identical-output streak — it is skipped, so the streak
// spans it and 3 informative runs still trip (here on the 3rd yes,
// with one unknown in between). An unknown run is uninformative: it
// neither proves nor disproves progress. Driven at the applyOutcome
// level with one shared streak because a stall-neutral run ends a
// supervisor cycle (D35a), so a single Run cannot interleave it.
func TestUnknownInTheMiddleSkipsStreak(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	j := activeJob(t, "d38e001")
	streak := &progressStreak{}
	// yes, unknown, yes, unknown, yes: the trip still lands on the 3rd
	// informative run; each unknown is skipped by the streak.
	for i := 0; i < 2; i++ {
		j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end, streak)
		if j.State == job.StateStalled {
			t.Fatalf("stalled at informative run %d, want trip only on the 3rd", i+1)
		}
		j2, _, _ := applyOutcome(j, res(0, "unknown", nil, ""), nil, end, streak)
		if j2.State == job.StateStalled {
			t.Fatal("unknown run extended the streak into a trip")
		}
		j = j2
	}
	j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end, streak)
	if j.State != job.StateStalled || j.Reason != "no-progress" {
		t.Fatalf("job = %s/%q, want stalled/no-progress (unknown must not reset the streak)", j.State, j.Reason)
	}
}

// TestStallReasonsAreIndependent pins reason independence: the same
// outcome stream cannot produce one reason while the other machinery is
// armed — a cap-loop trip carries reason cap-loop (no hash claimed), a
// no-progress trip carries no-progress, and neither bleeds into the
// other's counter.
func TestStallReasonsAreIndependent(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	// cap-loop: 3 cap-kills, streak untouched.
	streak := &progressStreak{}
	j := activeJob(t, "d38f001")
	j.ConsecutiveTimeouts = 2
	j2, _, _ := applyOutcome(j, res(1, "unknown", nil, runner.KilledByCap), nil, end, streak)
	if j2.State != job.StateStalled || j2.Reason != "cap-loop" {
		t.Fatalf("cap-kill trip = %s/%q, want stalled/cap-loop", j2.State, j2.Reason)
	}
	if streak.count != 0 || j2.StallTicks != 0 {
		t.Fatalf("cap-loop polluted the no-progress counters: streak=%d stall_ticks=%d", streak.count, j2.StallTicks)
	}

	// no-progress: 3 identical yes runs, timeouts untouched.
	streak = &progressStreak{}
	j = activeJob(t, "d38f002")
	for i := 0; i < 3; i++ {
		j, _, _ = applyOutcome(j, dryRunOutcome(5), nil, end, streak)
	}
	if j.State != job.StateStalled || j.Reason != "no-progress" {
		t.Fatalf("identical-output trip = %s/%q, want stalled/no-progress", j.State, j.Reason)
	}
	if j.ConsecutiveTimeouts != 0 {
		t.Fatalf("no-progress polluted consecutive_timeouts: %d", j.ConsecutiveTimeouts)
	}
}

// TestUpdateProgressStreakCountDecreaseResetsEvenWhenHashMatches pins
// the explicit D38 reset rule: a count decrease resets the streak even
// if the hash is identical (a count-bearing line scrolled out of the
// retained tail can make two different states hash equal).
func TestUpdateProgressStreakCountDecreaseResetsEvenWhenHashMatches(t *testing.T) {
	t.Parallel()
	s := &progressStreak{}
	out := dryRunOutcome(5)
	updateProgressStreak(s, out)
	updateProgressStreak(s, out) // streak = 2
	if s.count != 2 {
		t.Fatalf("streak = %d, want 2", s.count)
	}
	if updateProgressStreak(s, dryRunOutcome(4)) {
		t.Fatal("count decrease tripped the detector")
	}
	if s.count != 1 {
		t.Fatalf("streak after decrease = %d, want 1 (reset)", s.count)
	}
	// Rebuild to 2 and confirm the decrease cannot complete a trip.
	updateProgressStreak(s, dryRunOutcome(4))
	if updateProgressStreak(s, dryRunOutcome(3)) {
		t.Fatal("streak completed across a count decrease")
	}
}

// TestHashTailWhitespaceSensitivity documents the v1 limit: output that
// differs at all (even whitespace) hashes differently, resetting the
// hash streak.
func TestHashTailWhitespaceSensitivity(t *testing.T) {
	t.Parallel()
	a := hashTail([]string{"remaining work = yes [count=5]"})
	b := hashTail([]string{"remaining work = yes [count=5] "})
	if a == b {
		t.Fatal("whitespace-only difference hashed equal; the hash must be exact")
	}
	if hashTail([]string{"x"}) != hashTail([]string{"x"}) {
		t.Fatal("identical tails hashed differently")
	}
	if !strings.HasPrefix(a, "unrelated") && len(a) != 64 {
		t.Fatalf("hash = %q, want 64 hex chars", a)
	}
}
