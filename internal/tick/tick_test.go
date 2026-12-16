package tick

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runlock"
	"away/internal/runner"
	"away/internal/store"
)

// newTestStore returns a store over a temp dir holding jobs. The stored
// records carry the store-computed ids (hash over dir/target/vars), so the
// returned slice must be used instead of the inputs.
func newTestStore(t *testing.T, jobs ...job.Job) (*store.Store, []job.Job) {
	t.Helper()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	var stored []job.Job
	for _, j := range jobs {
		got, _, err := st.Add(j)
		if err != nil {
			t.Fatalf("seed job: %v", err)
		}
		stored = append(stored, got)
	}
	return st, stored
}

// activeJob returns an active job whose folder exists and holds a Makefile,
// so the reachability check passes.
func activeJob(t *testing.T, id string) job.Job {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return job.Job{
		ID:      id,
		Dir:     dir,
		Target:  "all",
		State:   job.StateActive,
		Created: time.Now().UTC(),
	}
}

// res builds a runner.RunResult.
func res(exit int, remaining string, count *int, killedBy string) runner.RunResult {
	return runner.RunResult{ExitCode: exit, Remaining: remaining, Count: count, KilledBy: killedBy}
}

func intp(n int) *int { return &n }

func findJob(t *testing.T, st *store.Store, id string) job.Job {
	t.Helper()
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("job %s not found", id)
	return job.Job{}
}

func TestApplyOutcomeTable(t *testing.T) {
	t.Parallel()
	base := func() job.Job {
		j := activeJob(t, "abc123")
		return j
	}
	cases := []struct {
		name         string
		job          func() job.Job
		out          runner.RunResult
		rerr         error
		wantState    job.State
		wantStall    int
		wantTimeouts int
		wantCount    *int
		wantReason   string
	}{
		{
			name: "yes with decreased count resets stall ticks",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(10)
				j.StallTicks = 2
				return j
			},
			out:       res(0, "yes", intp(7), ""),
			wantState: job.StateActive, wantStall: 0, wantCount: intp(7),
		},
		{
			name: "yes with equal count increments stall ticks",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(5)
				j.StallTicks = 1
				return j
			},
			out: res(0, "yes", intp(5), ""), wantState: job.StateActive, wantStall: 2, wantCount: intp(5),
		},
		{
			name: "yes with increased count rebaselines without a stall tick",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(4)
				j.StallTicks = 2
				return j
			},
			out: res(0, "yes", intp(9), ""), wantState: job.StateActive, wantStall: 2, wantCount: intp(9),
		},
		{
			name:      "yes with no prior count sets the baseline without a stall tick",
			job:       base,
			out:       res(0, "yes", intp(4), ""),
			wantState: job.StateActive, wantStall: 0, wantCount: intp(4),
		},
		{
			name:      "yes count-less line degrades the guard (D1)",
			job:       base,
			out:       res(0, "yes", nil, ""),
			wantState: job.StateActive, wantStall: 1, wantCount: nil,
		},
		{
			name: "third stall tick stalls (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 2
				return j
			},
			out:       res(0, "yes", intp(3), ""),
			wantState: job.StateStalled, wantStall: 3, wantCount: intp(3), wantReason: "no-progress",
		},
		{
			name: "third count-less stall tick stalls (D61)",
			job: func() job.Job {
				j := base()
				j.StallTicks = 2
				return j
			},
			out:       res(0, "yes", nil, ""),
			wantState: job.StateStalled, wantStall: 3, wantReason: "no-progress",
		},
		{
			name: "stored job at 3 stalls stalls on next tick added (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 3
				return j
			},
			out:       res(0, "yes", intp(3), ""),
			wantState: job.StateStalled, wantStall: 4, wantCount: intp(3), wantReason: "no-progress",
		},
		{
			name: "stored job at 3 stalls stays active when count rises (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 3
				return j
			},
			out:       res(0, "yes", intp(9), ""),
			wantState: job.StateActive, wantStall: 3, wantCount: intp(9),
		},
		{
			name: "stored job at 3 stalls resets when count falls (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 3
				return j
			},
			out:       res(0, "yes", intp(2), ""),
			wantState: job.StateActive, wantStall: 0, wantCount: intp(2),
		},
		{
			name: "killed run leaves stall ticks unchanged (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 2
				return j
			},
			out:       res(1, "unknown", nil, runner.KilledByCap),
			wantState: job.StateActive, wantTimeouts: 1, wantStall: 2, wantCount: intp(3),
		},
		{
			name: "unknown status leaves stall ticks unchanged (D61)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(3)
				j.StallTicks = 2
				return j
			},
			out:       res(0, "unknown", nil, ""),
			wantState: job.StateActive, wantStall: 2, wantCount: intp(3),
		},
		{
			name:      "no -> done",
			job:       base,
			out:       res(0, "no", intp(0), ""),
			wantState: job.StateDone, wantCount: intp(0),
		},
		{
			name:      "nonzero exit -> failed",
			job:       base,
			out:       res(2, "yes", intp(1), ""),
			wantState: job.StateFailed, wantReason: "exit code 2",
		},
		{
			name:      "killed run is stall-neutral (D1)",
			job:       base,
			out:       res(1, "unknown", nil, runner.KilledByCap),
			wantState: job.StateActive, wantTimeouts: 1, wantStall: 0,
		},
		{
			name: "third consecutive cap-kill stalls with cap-loop",
			job: func() job.Job {
				j := base()
				j.ConsecutiveTimeouts = 2
				return j
			},
			out:       res(1, "unknown", nil, runner.KilledByCap),
			wantState: job.StateStalled, wantTimeouts: 3, wantReason: "cap-loop",
		},
		{
			name: "cap-kill streak resets after a completed run",
			job: func() job.Job {
				j := base()
				j.ConsecutiveTimeouts = 2
				return j
			},
			out:       res(0, "yes", intp(2), ""),
			wantState: job.StateActive, wantTimeouts: 0, wantStall: 0, wantCount: intp(2),
		},
		{
			name: "unknown status is uninformative: last_count untouched (D33)",
			job: func() job.Job {
				j := base()
				j.LastCount = intp(9)
				return j
			},
			out:       res(0, "unknown", nil, ""),
			wantState: job.StateActive, wantStall: 0, wantCount: intp(9),
		},
		{
			name:      "run-start error alone leaves the job active (infra counter owns failure)",
			job:       base,
			rerr:      runner.ErrIncomplete,
			wantState: job.StateActive,
		},
		{
			name:      "generic run error is infra too (no first-sight failure, F8)",
			job:       base,
			rerr:      errors.New("wait: no process state"),
			wantState: job.StateActive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := tc.job()
			end := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
			j2, _, reason := applyOutcome(j, tc.out, tc.rerr, end)
			if j2.State != tc.wantState {
				t.Fatalf("state = %s, want %s (reason %q)", j2.State, tc.wantState, reason)
			}
			if j2.StallTicks != tc.wantStall {
				t.Fatalf("stall_ticks = %d, want %d", j2.StallTicks, tc.wantStall)
			}
			if j2.ConsecutiveTimeouts != tc.wantTimeouts {
				t.Fatalf("consecutive_timeouts = %d, want %d", j2.ConsecutiveTimeouts, tc.wantTimeouts)
			}
			if tc.wantCount == nil && j2.LastCount != nil {
				t.Fatalf("last_count = %d, want nil", *j2.LastCount)
			}
			if tc.wantCount != nil && (j2.LastCount == nil || *j2.LastCount != *tc.wantCount) {
				t.Fatalf("last_count = %v, want %d", j2.LastCount, *tc.wantCount)
			}
			if j2.Reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", j2.Reason, tc.wantReason)
			}
			if j2.LastRun == nil || !j2.LastRun.Equal(end) {
				t.Fatalf("last_run = %v, want %v (UTC)", j2.LastRun, end)
			}
			switch tc.wantState {
			case job.StateDone, job.StateFailed:
				// Terminal states anchor Finished (prune age).
				if j2.Finished == nil {
					t.Fatalf("%s: Finished not set", tc.wantState)
				}
			default:
				// stalled is NOT terminal (frozen job.State.Terminal): the
				// record stays resumable, so Finished stays nil.
				if j2.Finished != nil {
					t.Fatalf("%s: Finished should be cleared", tc.wantState)
				}
			}
		})
	}
}

// fakeIdle always idle; fakePower always allows.
type fakeIdle struct{ idle bool }

func (f fakeIdle) LastRealInput() time.Time {
	if f.idle {
		return time.Unix(0, 0).UTC()
	}
	return time.Now().UTC()
}

type fakePower struct{ allow bool }

func (f fakePower) Status() (job.PowerStatus, error) {
	if f.allow {
		return job.PowerStatus{OnAC: true}, nil
	}
	return job.PowerStatus{OnAC: false, Percent: 10}, nil
}

func TestRunBlockedWhenFolderUnreachable(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "blk001")
	j.Dir = filepath.Join(t.TempDir(), "gone") // never created
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{SettleDelay: time.Millisecond, Store: st, Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
		t.Fatal("runner must not be called for an unreachable job")
		return runner.RunResult{}, nil
	}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateBlocked {
		t.Fatalf("state = %s, want blocked", got.State)
	}
	if got.Reason == "" {
		t.Fatal("blocked job must carry a reason")
	}
	if got.StallTicks != 0 {
		t.Fatalf("blocked consumed a stall tick: %d", got.StallTicks)
	}
}

// TestRunSkipsFolderWithFreshClaim: a background `away run` parent's
// single-flight claim (runlock.Claim) makes the supervisor skip the
// folder for this cycle instead of taking the lock in the window
// before the detached child acquires it; a stale claim is reaped and
// the pick proceeds.
func TestRunSkipsFolderWithFreshClaim(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "clm0001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	lockName := runlock.Name(j.Dir)
	if err := runlock.Create(st.Dir, lockName, runlock.NewClaim("starting-child")); err != nil {
		t.Fatal(err)
	}
	runs := 0
	opts := Options{SettleDelay: time.Millisecond, Store: st, Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
		runs++
		return res(0, "no", intp(0), ""), nil
	}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 0 {
		t.Fatalf("runner called %d times under a fresh claim, want 0", runs)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateActive {
		t.Fatalf("state = %s, want still active", got.State)
	}
	// Stale claim: reaped, and the same pick runs.
	stale := runlock.Claim{PID: 1, Token: "dead", Started: time.Now().Add(-time.Hour)}
	if err := os.Remove(runlock.Path(st.Dir, lockName)); err != nil {
		t.Fatal(err)
	}
	if err := runlock.Create(st.Dir, lockName, stale); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("runner called %d times after stale claim, want 1", runs)
	}
	if _, err := os.Stat(runlock.Path(st.Dir, lockName)); !os.IsNotExist(err) {
		t.Fatalf("stale claim not reaped (stat err %v)", err)
	}
}

func TestRunYesToDoneEndToEnd(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "e2e0001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true}, Power: fakePower{allow: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs++
			if runs == 1 {
				return res(0, "yes", intp(1), ""), nil
			}
			return res(0, "no", intp(0), ""), nil
		}}
	// D35a: ONE Run call is the long-lived supervisor — it loops,
	// re-loads, and consumes both runs itself (no manual re-invoke).
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateDone {
		t.Fatalf("state = %s, want done after one Run", got.State)
	}
	if runs != 2 {
		t.Fatalf("runs = %d, want 2", runs)
	}
}

// TestRunSeededCountStallsOnThirdRun pins D35c from tick's seat: a
// job seeded with last_count at add time (probe count) and a
// count-less job both stall after exactly 3 completed runs — the
// seed removed the free baseline run counted jobs used to get.
func TestRunSeededCountStallsOnThirdRun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		seed  *int
		count *int
	}{
		{"seeded counted job", intp(2), intp(2)},
		{"count-less job", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := activeJob(t, "seed0001")
			j.LastCount = tc.seed
			st, stored := newTestStore(t, j)
			j = stored[0]
			runs := 0
			opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
				Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
					runs++
					return res(0, "yes", tc.count, ""), nil
				}}
			if err := Run(context.Background(), opts); err != nil {
				t.Fatal(err)
			}
			if runs != 3 {
				t.Fatalf("runs = %d, want 3 (stall on the 3rd completed run)", runs)
			}
			got := findJob(t, st, j.ID)
			if got.State != job.StateStalled || got.Reason != "no-progress" {
				t.Fatalf("job = %+v, want stalled/no-progress", got)
			}
		})
	}
}

// TestRunSettlesAndSeesJobAddedDuringWindow pins D35a settle: with an
// initially empty queue the supervisor waits briefly and re-loads
// before exiting, so a job added during the window still runs.
func TestRunSettlesAndSeesJobAddedDuringWindow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	j := activeJob(t, "settle1")
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: 1200 * time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs++
			return res(0, "no", nil, ""), nil
		}}
	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _, _ = st.Add(j)
	}()
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1 (job added during settle window was seen)", runs)
	}
}

// TestRunUnknownStatusDoesNotHangLoop moved to hang_slow_test.go (slow tag).

func TestRunGatesStopThePass(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "gate001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	called := false
	opts := Options{SettleDelay: time.Millisecond, Store: st,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", nil, ""), nil
		}}
	// Not idle: no run, job untouched.
	opts.Idle = fakeIdle{idle: false}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("runner ran while the user was active")
	}
	if got := findJob(t, st, j.ID); got.LastRun != nil {
		t.Fatal("job was modified while gated")
	}
	// Idle but battery floor: still no run.
	opts.Idle = fakeIdle{idle: true}
	opts.Power = fakePower{allow: false}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("runner ran under the battery floor")
	}
	// Both gates pass: the run happens.
	opts.Power = fakePower{allow: true}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("runner never ran with gates open")
	}
	if got := findJob(t, st, j.ID); got.State != job.StateDone {
		t.Fatalf("state = %s, want done", got.State)
	}
}

type errPower struct{}

func (errPower) Status() (job.PowerStatus, error) {
	return job.PowerStatus{}, errors.New("checker offline")
}

// TestRunPowerErrorFailsClosed pins D35b: a power-checker error (as
// opposed to a successful Unknown/255 reading) blocks the run instead
// of falling through open.
func TestRunPowerErrorFailsClosed(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "pwerr001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	called := false
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, Power: errPower{}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("runner ran despite a power-checker error (must fail closed)")
	}
	if got := findJob(t, st, j.ID); got.LastRun != nil || got.State != job.StateActive {
		t.Fatalf("job = %+v, want untouched active", got)
	}
}

func TestRunContextCancellationHonoured(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "ctx00001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := findJob(t, st, j.ID); got.LastRun != nil {
		t.Fatal("job ran despite cancellation")
	}
}

func TestRunUIAndNonUIDoNotMix(t *testing.T) {
	t.Parallel()
	ui := activeJob(t, "ui00001")
	ui.UI = true
	cpu := activeJob(t, "cpu0001")
	st, stored := newTestStore(t, ui, cpu)
	ui, cpu = stored[0], stored[1]
	var ran []string
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true},
		Runner: func(_ context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			ran = append(ran, j.ID)
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	// UI and CPU jobs never mix within one cycle; the D35a loop
	// still drains both, UI cycle first.
	if len(ran) != 2 || ran[0] != ui.ID || ran[1] != cpu.ID {
		t.Fatalf("ran = %v, want [%s %s] (UI cycle, then CPU cycle)", ran, ui.ID, cpu.ID)
	}
}

// TASK-354: a UI job whose runs change nothing ("unknown": no status
// line) used to end the Run before the plain job ever got a cycle.
func TestRunPlainJobNotStarvedByStallNeutralUIJob(t *testing.T) {
	t.Parallel()
	ui := activeJob(t, "ui00001")
	ui.UI = true
	cpu := activeJob(t, "cpu0001")
	st, stored := newTestStore(t, ui, cpu)
	ui, cpu = stored[0], stored[1]
	ran := map[string]int{}
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true},
		Runner: func(_ context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			ran[j.ID]++
			return res(0, "unknown", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if ran[ui.ID] != 1 || ran[cpu.ID] != 1 {
		t.Fatalf("runs = %v, want exactly one run each of %s (UI) and %s (plain)", ran, ui.ID, cpu.ID)
	}
}

// TASK-354: a status-line-less job must run once per Run even while
// another job keeps the loop going with real progress.
func TestRunStallNeutralJobRunsOncePerRun(t *testing.T) {
	t.Parallel()
	quiet := activeJob(t, "quiet01")
	busy := activeJob(t, "busy001")
	st, stored := newTestStore(t, quiet, busy)
	quiet, busy = stored[0], stored[1]
	ran := map[string]int{}
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true},
		Runner: func(_ context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			ran[j.ID]++
			if j.ID == quiet.ID {
				return res(0, "unknown", nil, ""), nil
			}
			if ran[j.ID] < 3 {
				return res(0, "yes", intp(10-ran[j.ID]), ""), nil // count falls: progress
			}
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if ran[quiet.ID] != 1 {
		t.Fatalf("quiet job ran %d times, want 1 (runs = %v)", ran[quiet.ID], ran)
	}
	if ran[busy.ID] != 3 {
		t.Fatalf("busy job ran %d times, want 3 (runs = %v)", ran[busy.ID], ran)
	}
}

func TestReapCrashMarker(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "crash001")
	old := time.Now().UTC().Add(-time.Hour)
	j.RunningSince = &old
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateDone {
		t.Fatalf("reaped job did not run: state %s", got.State)
	}
	if got.RunningSince != nil {
		t.Fatal("running_since not cleared after the run")
	}
}

func TestFakeIdleSourceAlwaysIdle(t *testing.T) {
	t.Parallel()
	var fake FakeIdleSource
	if fake.LastRealInput().IsZero() {
		t.Fatal("FakeIdleSource must report a non-zero past timestamp (D32)")
	}
	if d := time.Since(fake.LastRealInput()); d < IdleAfter {
		t.Fatalf("fake idle only %s in the past", d)
	}
}

func TestPickableOrderAndFiltering(t *testing.T) {
	t.Parallel()
	jobs := []job.Job{
		func() job.Job { j := activeJob(t, "b"); j.State = job.StateDone; return j }(),
		activeJob(t, "c"),
		activeJob(t, "a"),
		func() job.Job { j := activeJob(t, "d"); j.State = job.StateBlocked; return j }(),
	}
	// F4: blocked jobs are pickable (reachability re-check each cycle);
	// terminal jobs never are.
	got := pickable(jobs)
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "c" || got[2].ID != "d" {
		t.Fatalf("pickable = %v", got)
	}
}

// recLogger records log events for assertions.
type recLogger struct{ events []recEvent }

type recEvent struct {
	event, id string
	kv        map[string]string
}

func (r *recLogger) Log(event, id string, kv ...job.KV) {
	m := map[string]string{}
	for _, p := range kv {
		m[p.Key] = p.Value
	}
	r.events = append(r.events, recEvent{event, id, m})
}

func (r *recLogger) countStateChanged(id, to string) int {
	n := 0
	for _, e := range r.events {
		if e.event == "state_changed" && e.id == id && e.kv["to"] == to {
			n++
		}
	}
	return n
}

// cancelInStore simulates a concurrent `away cancel` landing while
// the tick supervisor works (F7): it transitions the stored record
// to cancelled under jobs.lock, exactly like the CLI does.
func cancelInStore(t *testing.T, st *store.Store, id string) {
	t.Helper()
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == id {
				cur[i].State = job.StateCancelled
				cur[i].Reason = "user cancelled"
				store.ApplyState(&cur[i], time.Now().UTC())
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatalf("concurrent cancel: %v", err)
	}
}

// hookIdle runs a side effect when the idle gate consults it (used to
// land a concurrent cancel between cycle load and the crash-marker
// persist, deterministically).
type hookIdle struct{ onInput func() }

func (h hookIdle) LastRealInput() time.Time {
	if h.onInput != nil {
		h.onInput()
	}
	return time.Unix(0, 0).UTC()
}

// TestRunCancelledBeforeStartSkipsRunner pins F7's re-check: a job
// cancelled between pick and run start is not run from its stale
// snapshot.
func TestRunCancelledBeforeStartSkipsRunner(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "f7000001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	called := false
	opts := Options{Store: st, SettleDelay: time.Millisecond,
		Idle: hookIdle{onInput: func() { cancelInStore(t, st, j.ID) }},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("runner ran a job cancelled before start (stale snapshot)")
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateCancelled || got.Reason != "user cancelled" {
		t.Fatalf("record = %+v, want concurrent cancel preserved", got)
	}
}

// TestRunCancelledDuringRunIsNotClobbered pins F7's merge: the
// outcome persist merges tick-owned fields into the current record
// instead of resurrecting the job to the outcome's state.
func TestRunCancelledDuringRunIsNotClobbered(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "f7000002")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			cancelInStore(t, st, j.ID) // user cancels mid-run
			return res(0, "no", intp(0), ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateCancelled {
		t.Fatalf("state = %s, want cancelled preserved (not done)", got.State)
	}
	if got.Reason != "user cancelled" {
		t.Fatalf("reason = %q, want the concurrent cancel's reason", got.Reason)
	}
	if got.Finished == nil {
		t.Fatal("Finished lost: concurrent cancel's terminal stamp must survive")
	}
	// Tick-owned progress fields still merge onto the cancelled record.
	if got.LastCount == nil || *got.LastCount != 0 {
		t.Fatalf("last_count = %v, want merged outcome count 0", got.LastCount)
	}
	if got.RunningSince != nil {
		t.Fatalf("running_since = %v, want cleared", got.RunningSince)
	}
}

// TestRunBlockedRetriedWhenReachableAgain pins F4 both ways: a job
// parked blocked by a transient outage runs on a later cycle once
// the folder is back (no manual resume needed).
func TestRunBlockedRetriedWhenReachableAgain(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "blk002")
	j.Dir = filepath.Join(t.TempDir(), "gone")
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs++
			return res(0, "no", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateBlocked {
		t.Fatalf("state = %s, want blocked while folder missing", got.State)
	}
	// Folder comes back (drive mounted): the next supervisor cycle
	// must re-check, clear the block, and run the job.
	if err := os.MkdirAll(j.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j.Dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1 after recovery", runs)
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateDone {
		t.Fatalf("state = %s, want done after blocked retry", got.State)
	}
	if got.Reason != "" {
		t.Fatalf("reason = %q, want cleared block reason", got.Reason)
	}
}

// TestRunBlockedStillUnreachableDoesNotRelog: a job that stays
// blocked across cycles logs state_changed exactly once.
func TestRunBlockedStillUnreachableDoesNotRelog(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "blk003")
	j.Dir = filepath.Join(t.TempDir(), "gone")
	st, stored := newTestStore(t, j)
	j = stored[0]
	lg := &recLogger{}
	opts := Options{Store: st, Log: lg, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			t.Fatal("runner must not be called for an unreachable job")
			return runner.RunResult{}, nil
		}}
	for i := 0; i < 2; i++ {
		if err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
	}
	if n := lg.countStateChanged(j.ID, string(job.StateBlocked)); n != 1 {
		t.Fatalf("state_changed->blocked logged %d times, want exactly 1 (%v)", n, lg.events)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateBlocked || got.StallTicks != 0 {
		t.Fatalf("job = %+v, want blocked with no stall ticks", got)
	}
}

func TestInfraErrorsFailAfterThree(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "infra01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	// D35a production reachability (F8): no shared map, ONE Run call —
	// the supervisor loop itself must advance the counter to 3.
	calls := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			calls++
			return runner.RunResult{}, fmt.Errorf("%w: make missing", runner.ErrIncomplete)
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("runner calls = %d, want 3 (loop retries infra failures)", calls)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateFailed {
		t.Fatalf("state = %s, want failed after 3 infra errors", got.State)
	}
	if got := findJob(t, st, j.ID); got.Reason != "repeated infra errors" {
		t.Fatalf("reason = %q, want repeated infra errors", got.Reason)
	}
}

// gatedLogger hooks the run_start event — the point between the start
// gate (persistStartMarker) and the run-log record — to synchronize a
// concurrent store writer with the run-log window.
type gatedLogger struct {
	onRunStart func()
}

func (g gatedLogger) Log(event, id string, kv ...job.KV) {
	if event == "run_start" && g.onRunStart != nil {
		g.onRunStart()
	}
}

// footerOf reads the job's newest run log and returns its footer line.
func footerOf(t *testing.T, dir, id string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "logs", id, "*.log"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("run log files: %v %v", matches, err)
	}
	sort.Strings(matches) // fixed-width stamps: the last name is the newest run
	data, err := os.ReadFile(matches[len(matches)-1])
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimRight(string(data), "\r\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if !strings.HasPrefix(s, "# {") {
		t.Fatalf("no footer line:\n%s", data)
	}
	return s
}

// TestFooterCleanRunNoPhantomError: the footer error comes from this run
// only — never from the job's historic LastError, and never from the
// clean-run stall-neutral reason.
func TestFooterCleanRunNoPhantomError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		lastError string
	}{
		{"historic last error", "make exited 2"},
		{"fresh job", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := activeJob(t, "rlfoot1")
			j.LastError = tc.lastError
			st, stored := newTestStore(t, j)
			j = stored[0] // store-computed id; the literal above is replaced by Add
			opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true}, Power: fakePower{allow: true},
				Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
					return res(0, "no", intp(0), ""), nil
				}}
			ran, _, err := RunOne(context.Background(), opts, j.ID)
			if err != nil || !ran {
				t.Fatalf("ran=%v err=%v", ran, err)
			}
			footer := footerOf(t, st.Dir, j.ID)
			if strings.Contains(footer, `"error":`) {
				t.Fatalf("clean run must have no footer error:\n%s", footer)
			}
		})
	}
}

// TestFooterStallRecordsReason: a stalled run keeps its specific reason in
// the footer (the stall decisions are legitimate this-run errors).
func TestFooterStallRecordsReason(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "rlfoot2")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{SettleDelay: time.Millisecond, Store: st, Idle: fakeIdle{idle: true}, Power: fakePower{allow: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return res(0, "yes", intp(5), runner.KilledByCap), nil
		}}
	// Three cap-kills in a row: the third trips "3 consecutive cap-kills".
	for i := 0; i < 3; i++ {
		if _, _, err := RunOne(context.Background(), opts, j.ID); err != nil {
			t.Fatal(err)
		}
	}
	footer := footerOf(t, st.Dir, j.ID)
	if !strings.Contains(footer, `"error":"3 consecutive cap-kills"`) {
		t.Fatalf("stall reason missing from footer:\n%s", footer)
	}
}

// TestRunLogRecordErrorSurfaces: a store failure while persisting
// last_run_log must stop the cycle WITH an error (and close the orphan
// log with the real cause, not a success footer).
func TestRunLogRecordErrorSurfaces(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "rlerr01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	held := make(chan struct{})
	release := make(chan struct{})
	opts := Options{SettleDelay: time.Millisecond,
		Store: &store.Store{Dir: st.Dir, LockTimeout: 300 * time.Millisecond, RetryDelay: time.Millisecond},
		Log: gatedLogger{onRunStart: func() {
			// A concurrent holder grabs jobs.lock for the whole
			// record window: the last_run_log mutate must fail.
			go func() {
				lk := &store.Store{Dir: st.Dir}
				_ = lk.WithLock(func(tx *store.Tx) error {
					close(held)
					<-release
					return nil
				})
			}()
			<-held
		}},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			t.Error("runner must not run when the record fails")
			return runner.RunResult{}, nil
		},
	}
	ran, _, err := RunOne(context.Background(), opts, j.ID)
	close(release)
	if err == nil {
		t.Fatal("store failure at last_run_log must surface, got nil")
	}
	if ran {
		t.Fatal("run must not be reported as started")
	}
	footer := footerOf(t, st.Dir, j.ID)
	if !strings.Contains(footer, `"error":`) {
		t.Fatalf("orphan log must carry the real cause:\n%s", footer)
	}
}

// TestRunLogRecordRechecksRunnability: a concurrent cancel that lands in
// the window between the start gate and the last_run_log mutate must skip
// the run and clear the crash marker.
func TestRunLogRecordRechecksRunnability(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "rlchk01")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{SettleDelay: time.Millisecond,
		Store: st,
		Log: gatedLogger{onRunStart: func() {
			// Concurrent cancel: the job goes terminal while the
			// run-log window is open.
			_ = st.Update(func(cur []job.Job) ([]job.Job, error) {
				for i := range cur {
					if cur[i].ID == j.ID {
						cur[i].State = job.StateCancelled
					}
				}
				return cur, nil
			})
		}},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			t.Error("stale snapshot must not run")
			return runner.RunResult{}, nil
		},
	}
	ran, _, err := RunOne(context.Background(), opts, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Fatal("run must be skipped for a concurrently cancelled job")
	}
	got := findJob(t, st, j.ID)
	if got.RunningSince != nil {
		t.Fatal("crash marker must be cleared when the run is skipped")
	}
	if got.LastRunLog != "" {
		t.Fatalf("last_run_log must not be set for a skipped run: %q", got.LastRunLog)
	}
}
