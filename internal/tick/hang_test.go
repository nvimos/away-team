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
}

// Without HangAround an empty queue still exits nil (spec 6.2).
func TestRunExitsOnEmptyWithoutHangAround(t *testing.T) {
	st := &store.Store{Dir: t.TempDir()}
	opts := Options{
		Store:        st,
		Idle:         fakeIdle{idle: true},
		SettleDelay:  time.Millisecond,
		RestartEvery: 20 * time.Millisecond,
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return res(0, "no", nil, ""), nil
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}
