package tick

import (
	"context"
	"io"

	"away/internal/job"
	"away/internal/runner"
)

// RunOne runs the job with this id once, now, with the same persistence and
// outcome rules as a supervisor cycle. The caller holds the tick lock and
// decides about the gates (nil Idle and Power mean none). ran is false when
// the job was not started: not runnable, unreachable, or gated.
//
// The stop watcher is the caller's context: the CLI passes the same
// abort-cause context it gives the supervisor (named event, Ctrl-C,
// SIGTERM via internal/terminate), so a --wait/background run aborts
// through the identical runOne path (TASK-317) — killed_by=abort,
// counters, footer — as a supervised run.
func RunOne(ctx context.Context, opts Options, id string) (ran bool, after job.Job, err error) {
	opts.HoldsFolderLock = true // the away-run caller holds the per-folder lock
	run := opts.Runner
	if run == nil {
		tc := opts.ToolConfig
		run = func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
			return realRun(ctx, j, sink, tc)
		}
	}
	reapCrashMarkers(opts)
	jobs, err := opts.Store.Load()
	if err != nil {
		return false, job.Job{}, err
	}
	for _, j := range pickable(jobs) {
		if j.ID != id {
			continue
		}
		counted := func(ctx context.Context, j job.Job, sink io.Writer) (res runner.RunResult, err error) {
			ran = true
			return run(ctx, j, sink)
		}
		if _, _, err := runOne(ctx, opts, counted, j, map[string]int{}, map[string]*progressStreak{}, nil); err != nil {
			return ran, job.Job{}, err
		}
		break
	}
	jobs, err = opts.Store.Load()
	if err != nil {
		return ran, job.Job{}, err
	}
	for _, j := range jobs {
		if j.ID == id {
			return ran, j, nil
		}
	}
	return ran, job.Job{}, nil
}
