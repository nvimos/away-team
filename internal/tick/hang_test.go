package tick

import (
	"context"
	"io"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// Without HangAround an empty queue still exits nil (spec 6.2).
func TestRunExitsOnEmptyWithoutHangAround(t *testing.T) {
	t.Parallel()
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
