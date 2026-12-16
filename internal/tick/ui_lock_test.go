package tick

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// TestUIJobHoldsUILockDuringRun pins TASK-379 AC #1: a UI tick run holds
// the global ui lock for the whole run and releases it afterwards.
func TestUIJobHoldsUILockDuringRun(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "uilock01")
	j.UI = true
	st, stored := newTestStore(t, j)
	j = stored[0]
	uiFreeDuring := true
	opts := Options{
		Store: st, SettleDelay: time.Millisecond,
		Idle: fakeIdle{idle: true}, Power: fakePower{allow: true},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			probe := &store.Store{Dir: st.Dir, LockTimeout: time.Millisecond}
			lk, err := probe.AcquireLock("ui")
			if err == nil {
				_ = lk.Release()
			} else if !errors.Is(err, store.ErrLockBusy) {
				t.Errorf("probe ui lock: %v", err)
			} else {
				uiFreeDuring = false
			}
			return res(0, "no", intp(0), ""), nil
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if uiFreeDuring {
		t.Fatal("ui lock was free while the UI job ran")
	}
	probe := &store.Store{Dir: st.Dir, LockTimeout: time.Second}
	lk, err := probe.AcquireLock("ui")
	if err != nil {
		t.Fatalf("ui lock not released after run: %v", err)
	}
	_ = lk.Release()
}

// TestTickSkipsUIJobWhenUILockHeld pins TASK-379 AC #2: a UI job in
// another process holding ui.lock makes the supervisor skip the job with
// a run_busy log line instead of starting an overlapping run.
func TestTickSkipsUIJobWhenUILockHeld(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "uilock02")
	j.UI = true
	st, stored := newTestStore(t, j)
	j = stored[0]
	held := &store.Store{Dir: st.Dir}
	lk, err := held.AcquireLock("ui")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()

	logger := &recLogger{}
	called := false
	opts := Options{
		Store: st, SettleDelay: time.Millisecond,
		Idle: fakeIdle{idle: true}, Power: fakePower{allow: true},
		Log: logger,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", intp(0), ""), nil
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if called {
		t.Fatal("UI job ran while another process held ui.lock")
	}
	found := false
	for _, e := range logger.events {
		if e.event == "run_busy" && e.id == j.ID && strings.Contains(e.kv["reason"], "UI job") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no run_busy UI log line: %+v", logger.events)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateActive {
		t.Fatalf("state = %s, want active (skipped, not changed)", got.State)
	}
}

// TestManualRunUIReportsUIBusy pins the manual path: `away run` refuses a
// UI job while another UI job holds ui.lock, logs run_busy, and starts
// nothing.
func TestManualRunUIReportsUIBusy(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "uilock03")
	j.UI = true
	st, stored := newTestStore(t, j)
	j = stored[0]
	held := &store.Store{Dir: st.Dir}
	lk, err := held.AcquireLock("ui")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()

	logger := &recLogger{}
	called := false
	opts := Options{
		Store: st, Log: logger,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			called = true
			return res(0, "no", intp(0), ""), nil
		},
	}
	ran, _, err := RunOne(context.Background(), opts, j.ID)
	if err == nil || ran || called {
		t.Fatalf("ran=%v err=%v called=%v, want busy refusal", ran, err, called)
	}
	if !strings.Contains(err.Error(), "UI job") {
		t.Fatalf("error = %q, want UI job busy reason", err)
	}
	found := false
	for _, e := range logger.events {
		if e.event == "run_busy" && e.id == j.ID && strings.Contains(e.kv["reason"], "UI job") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no run_busy UI log line: %+v", logger.events)
	}
}
