package tick

import (
	"context"
	"io"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// D60: the disable stop request persists in the state dir and a
// supervisor checks it before starting any run.
func TestDisableRequestLifecycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if DisableRequested(dir) {
		t.Fatal("fresh state dir must not report a disable request")
	}
	if err := RequestDisable(dir); err != nil {
		t.Fatal(err)
	}
	if !DisableRequested(dir) {
		t.Fatal("request written but DisableRequested is false")
	}
	if err := ClearDisable(dir); err != nil {
		t.Fatal(err)
	}
	if DisableRequested(dir) {
		t.Fatal("request cleared but DisableRequested is true")
	}
	if err := ClearDisable(dir); err != nil {
		t.Fatalf("clearing absent request: %v", err)
	}
}

func TestRunExitsBeforeRunWhenDisabledRequested(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "dis0001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	if err := RequestDisable(st.Dir); err != nil {
		t.Fatal(err)
	}
	called := false
	opts := Options{
		Store:       st,
		Idle:        fakeIdle{idle: true},
		SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", intp(0), ""), nil
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if called {
		t.Fatal("runner ran while the disable request was present")
	}
	got := findJob(t, st, j.ID)
	if got.State != job.StateActive || got.LastRun != nil {
		t.Fatalf("job = %+v, want untouched active", got)
	}
}

// A running target is not interrupted: the supervisor records its
// result, starts no further run and exits (D60).
func TestRunFinishesCurrentRunThenExitsOnDisable(t *testing.T) {
	t.Parallel()
	j1 := activeJob(t, "dis1001")
	j2 := activeJob(t, "dis1002")
	st, _ := newTestStore(t, j1, j2)
	runs := 0
	var ctxErr error
	opts := Options{
		Store:       st,
		Idle:        fakeIdle{idle: true},
		SettleDelay: time.Millisecond,
		Runner: func(ctx context.Context, j job.Job, _ io.Writer) (runner.RunResult, error) {
			runs++
			if err := RequestDisable(st.Dir); err != nil {
				t.Errorf("RequestDisable: %v", err)
			}
			ctxErr = ctx.Err()
			return res(0, "yes", intp(2), ""), nil
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1 (current run only)", runs)
	}
	if ctxErr != nil {
		t.Fatalf("in-flight run context cancelled: %v", ctxErr)
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	withOutcome, untouched := 0, 0
	for _, j := range jobs {
		if j.LastRun != nil {
			withOutcome++
			if j.LastCount == nil || *j.LastCount != 2 {
				t.Fatalf("first job outcome not recorded: %+v", j)
			}
		} else {
			untouched++
		}
		if j.State != job.StateActive {
			t.Fatalf("job %s state = %s, want active", j.ID, j.State)
		}
	}
	if withOutcome != 1 || untouched != 1 {
		t.Fatalf("outcomes recorded %d, untouched %d; want 1 and 1", withOutcome, untouched)
	}
}

// An idle/hang-around supervisor exits at once when the request appears,
// without waiting for its restart interval (D60).
func TestRunHangAroundExitsWhenDisabled(t *testing.T) {
	t.Parallel()
	st := &store.Store{Dir: t.TempDir()}
	var runs atomic.Int32
	opts := Options{
		Store:        st,
		SettleDelay:  time.Millisecond,
		HangAround:   true,
		RestartEvery: time.Hour,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs.Add(1)
			return res(0, "no", intp(0), ""), nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- Run(context.Background(), opts) }()
	time.Sleep(20 * time.Millisecond)
	if err := RequestDisable(st.Dir); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hang-around supervisor did not exit after the disable request")
	}
	if n := runs.Load(); n != 0 {
		t.Fatalf("runner calls = %d, want 0 on an empty queue", n)
	}
}

// Manual away run uses RunOne and is deliberately unaffected (D60).
func TestRunOneIgnoresDisableRequest(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "dis2001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	if err := RequestDisable(st.Dir); err != nil {
		t.Fatal(err)
	}
	ran, after, err := RunOne(context.Background(), Options{
		Store: st,
		Idle:  fakeIdle{idle: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return res(0, "no", intp(0), ""), nil
		},
	}, j.ID)
	if err != nil {
		t.Fatalf("RunOne = %v", err)
	}
	if !ran || after.State != job.StateDone {
		t.Fatalf("RunOne ran=%v state=%s, want true done (manual run unaffected)", ran, after.State)
	}
	if _, err := os.Stat(DisableRequestPath(st.Dir)); err != nil {
		t.Fatalf("disable request must persist until enable: %v", err)
	}
}
