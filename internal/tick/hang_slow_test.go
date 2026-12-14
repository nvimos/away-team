//go:build slow

package tick

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// HangAround keeps the supervisor alive after an empty queue and picks up
// a job added while it waits instead of exiting.
func TestRunHangAroundPicksUpLateJob(t *testing.T) {
	t.Parallel()
	st := &store.Store{Dir: t.TempDir()}
	j := activeJob(t, "hang0001")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := 0
	opts := Options{
		Store:        st,
		Idle:         fakeIdle{idle: true},
		SettleDelay:  time.Millisecond,
		HangAround:   true,
		RestartEvery: 20 * time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs++
			return res(0, "no", nil, ""), nil
		},
	}
	go func() {
		time.Sleep(40 * time.Millisecond)
		_, _, _ = st.Add(j)
	}()
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for runs == 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	err := Run(ctx, opts)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled (hang-around should not exit on empty)", err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
} // TestRunUnknownStatusDoesNotHangLoop pins the no-progress exit: an
// always-unknown job is run once per Run and the supervisor exits
// instead of spinning on it indefinitely.
func TestRunUnknownStatusDoesNotHangLoop(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "unk00001")
	st, stored := newTestStore(t, j)
	j = stored[0]
	runs := 0
	opts := Options{Store: st, Idle: fakeIdle{idle: true}, SettleDelay: time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			runs++
			return res(0, "unknown", nil, ""), nil
		}}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("runs = %d, want exactly 1 (no-progress cycle exits)", runs)
	}
	if got := findJob(t, st, j.ID); got.State != job.StateActive {
		t.Fatalf("state = %s, want active (unknown is stall-neutral)", got.State)
	}
}
