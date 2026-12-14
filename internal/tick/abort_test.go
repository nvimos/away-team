// TASK-317 abort-path tests at the tick seam: a deliberate stop
// (terminate/stop/Ctrl-C cause on the context) aborted run stays
// active with killed_by=abort, counts only as an abort, and never
// fails the job — even when make died first or the kill is
// unconfirmed. Routine suspensions count per-cause, never as aborts,
// and a terminal cancelled record wins without counting.
package tick

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/terminate"
)

// abortedJobRun drives one run under an abort-cause context: the
// runnerFn decides the raw outcome; abort is fired after the runner
// reports it is in flight.
func abortedJobRun(t *testing.T, name string, runnerFn func(started chan<- struct{}) RunFunc) (job.Job, string, error) {
	t.Helper()
	j := activeJob(t, name)
	st, stored := newTestStore(t, j)
	j = stored[0]
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	started := make(chan struct{}, 1)
	opts := Options{
		Store:       st,
		Idle:        FakeIdleSource{},
		Runner:      runnerFn(started),
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, opts) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("runner never started")
	}
	cancel(terminate.ErrTerminate)
	err := <-runErr
	got := findJob(t, st, j.ID)
	log := readLog(t, st.Dir, j.ID)
	return got, log, err
}

func TestAbortedRunStaysActiveAndCountsAbort(t *testing.T) {
	t.Parallel()
	got, log, _ := abortedJobRun(t, "abort001", func(started chan<- struct{}) RunFunc {
		return func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
			if sink != nil {
				_, _ = sink.Write([]byte("output before the abort\n"))
			}
			started <- struct{}{}
			<-ctx.Done()
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		}
	})
	if got.State != job.StateActive {
		t.Fatalf("state = %s, want active (aborted never fails)", got.State)
	}
	if got.KilledBy != runner.KilledByAbort {
		t.Fatalf("killed_by = %q, want abort", got.KilledBy)
	}
	if got.Aborts != 1 || got.LastAbortCause != "terminate" || got.LastAbort == nil {
		t.Fatalf("abort counters = %+v, want Aborts=1 cause=terminate stamp set", got)
	}
	if got.BatteryStops != 0 || got.ActivityStops != 0 || got.CapKills != 0 {
		t.Fatalf("routine counters moved on an abort: %+v", got)
	}
	if got.RunningSince != nil || got.RunPID != 0 {
		t.Fatalf("crash marker not cleared: since=%v pid=%d", got.RunningSince, got.RunPID)
	}
	if !strings.Contains(log, "output before the abort\n") {
		t.Fatalf("pre-abort output missing from run log:\n%s", log)
	}
	if !strings.Contains(log, "aborted: terminate\n--- end ---\n") {
		t.Fatalf("aborted body line missing:\n%s", log)
	}
	if !strings.Contains(log, `"aborted":"terminate"`) || !strings.Contains(log, `"killed_by":"abort"`) {
		t.Fatalf("footer aborted fields missing:\n%s", log)
	}
}

func TestAbortedKillFailedCannotFailJob(t *testing.T) {
	t.Parallel()
	got, log, _ := abortedJobRun(t, "abort002", func(started chan<- struct{}) RunFunc {
		return func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
			started <- struct{}{}
			<-ctx.Done()
			// Unconfirmed tree kill on the abort path.
			return res(-1, "unknown", nil, ""), runner.ErrKillFailed
		}
	})
	if got.State != job.StateActive {
		t.Fatalf("state = %s, want active (ErrKillFailed on abort is not infra)", got.State)
	}
	if got.KilledBy != runner.KilledByAbort || got.Aborts != 1 {
		t.Fatalf("killed_by/aborts = %q/%d, want abort/1", got.KilledBy, got.Aborts)
	}
	if strings.Contains(log, `"error":`) {
		t.Fatalf("aborted footer carries an error:\n%s", log)
	}
}

func TestAbortedMakeDiedFirstNeverFails(t *testing.T) {
	t.Parallel()
	got, _, _ := abortedJobRun(t, "abort003", func(started chan<- struct{}) RunFunc {
		return func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			started <- struct{}{}
			<-ctx.Done()
			// Make exited 2 on its own as the abort landed: a
			// nonzero exit would normally fail the job.
			return res(2, "yes", intp(1), ""), nil
		}
	})
	if got.State != job.StateActive {
		t.Fatalf("state = %s, want active (aborted never fails, even if make died first)", got.State)
	}
	if got.KilledBy != runner.KilledByAbort {
		t.Fatalf("killed_by = %q, want abort", got.KilledBy)
	}
}

// TestCancelledThenAbortedDoesNotCount pins precedence: a job
// cancelled (terminal) while its run is in flight keeps the
// cancelled state, and the abort that lands on it does not count.
func TestCancelledThenAbortedDoesNotCount(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "abort004")
	st, stored := newTestStore(t, j)
	j = stored[0]
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	started := make(chan struct{}, 1)
	opts := Options{
		Store: st,
		Idle:  FakeIdleSource{},
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			started <- struct{}{}
			<-ctx.Done()
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		},
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	runErr := make(chan error, 1)
	go func() { runErr <- Run(ctx, opts) }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("runner never started")
	}
	// Concurrent cancel lands first (terminal), then the abort.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				cur[i].State = job.StateCancelled
				cur[i].Reason = ""
				cur[i].Aborts, cur[i].BatteryStops, cur[i].ActivityStops, cur[i].CapKills = 0, 0, 0, 0
				cur[i].LastAbort, cur[i].LastAbortCause = nil, ""
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	cancel(terminate.ErrTerminate)
	<-runErr
	got := findJob(t, st, j.ID)
	if got.State != job.StateCancelled {
		t.Fatalf("state = %s, want cancelled (terminal wins)", got.State)
	}
	if got.Aborts != 0 || got.LastAbortCause != "" {
		t.Fatalf("abort counted onto a cancelled job: aborts=%d cause=%q", got.Aborts, got.LastAbortCause)
	}
}

func TestBatteryStopCountsPerCauseNotAbort(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "abort005")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{
		Store:       st,
		Idle:        FakeIdleSource{},
		Power:       &lowAfterStart{},
		StopPoll:    10 * time.Millisecond,
		Runner:      blockRunner(nil),
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := findJob(t, st, j.ID)
	if got.KilledBy != KilledByBattery {
		t.Fatalf("killed_by = %q, want battery", got.KilledBy)
	}
	if got.BatteryStops != 1 || got.Aborts != 0 {
		t.Fatalf("counters battery=%d aborts=%d, want 1/0 (routine suspension, never an abort)",
			got.BatteryStops, got.Aborts)
	}
}

// TestRunAbortedLogEvent pins the away.log record: one run_aborted
// event with safe k=v only (cause, pid; the job id is the log id).
func TestRunAbortedLogEvent(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "abort007")
	st, stored := newTestStore(t, j)
	j = stored[0]
	logger := &recLogger{}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	opts := Options{SettleDelay: time.Millisecond,
		Store: st,
		Log:   logger,
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			cancel(terminate.ErrTerminate)
			<-ctx.Done()
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		},
	}
	if _, _, err := RunOne(ctx, opts, j.ID); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, e := range logger.events {
		if e.event != "run_aborted" {
			continue
		}
		found++
		if e.id != j.ID || e.kv["cause"] != "terminate" || e.kv["pid"] == "" {
			t.Fatalf("run_aborted event = %+v, want id=%s cause=terminate pid set", e, j.ID)
		}
		if len(e.kv) != 2 {
			t.Fatalf("run_aborted carries extra fields (must be safe k=v only): %+v", e.kv)
		}
	}
	if found != 1 {
		t.Fatalf("run_aborted events = %d, want 1", found)
	}
}

func TestRunOneAbortCause(t *testing.T) {
	t.Parallel()
	// The --wait/background path (RunOne) gets the same abort
	// handling as the supervisor through its context.
	j := activeJob(t, "abort006")
	st, stored := newTestStore(t, j)
	j = stored[0]
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	opts := Options{SettleDelay: time.Millisecond,
		Store: st,
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			cancel(terminate.ErrCtrlC)
			<-ctx.Done()
			return res(1, "unknown", nil, runner.KilledByCancel), nil
		},
		Now: func() time.Time { return time.Now().UTC() },
	}
	ran, after, err := RunOne(ctx, opts, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("RunOne did not run the job")
	}
	if after.KilledBy != runner.KilledByAbort || after.Aborts != 1 || after.LastAbortCause != "ctrl-c" {
		t.Fatalf("after = killed_by=%q aborts=%d cause=%q, want abort/1/ctrl-c",
			after.KilledBy, after.Aborts, after.LastAbortCause)
	}
	if after.State != job.StateActive {
		t.Fatalf("state = %s, want active", after.State)
	}
}
