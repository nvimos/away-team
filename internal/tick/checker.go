package tick

import (
	"context"
	"io"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// CheckerCap bounds one checker run (TASK-355).
const CheckerCap = 2 * time.Minute

// checkerMarker separates the checker output from the main target's
// output in the run log.
const checkerMarker = "\n--- checker ---\n"

// withChecker applies the status-line fallback (TASK-355). When a clean
// run of the main target printed no status line and the job names a
// checker target, it runs `make <checker> <same vars>` through the same
// RunFunc and adopts that run's status line, count and tail. When neither
// target printed a valid line the result stays "unknown" (the job stays
// scheduled) and a no-status-line event names the targets tried.
func withChecker(ctx context.Context, run RunFunc, j job.Job, sink io.Writer, res runner.RunResult,
	logf func(event, id string, kv ...job.KV)) runner.RunResult {
	if res.Remaining != "unknown" || res.ExitCode != 0 || res.Killed || res.KilledBy != "" {
		return res
	}
	tried := j.Target
	if j.Checker != "" && j.Checker != j.Target {
		if sink != nil {
			_, _ = io.WriteString(sink, checkerMarker)
		}
		cj := j
		cj.Target = j.Checker
		cj.Checker = ""
		cj.MaxRun.Seconds = int64(CheckerCap / time.Second)
		cres, cerr := run(ctx, cj, sink)
		tried += "," + j.Checker
		if cerr == nil {
			if cres.Killed || cres.KilledBy != "" {
				res.Killed, res.KilledBy, res.Aborted = cres.Killed, cres.KilledBy, cres.Aborted
				res.FlushAbandoned = cres.FlushAbandoned
			}
			if cres.Remaining != "unknown" && cres.ExitCode == 0 {
				res.Remaining, res.Count, res.Tail = cres.Remaining, cres.Count, cres.Tail
				res.Duration += cres.Duration
				return res
			}
			res.Duration += cres.Duration
		}
	}
	if res.KilledBy == "" && logf != nil {
		logf("no-status-line", j.ID, job.KV{Key: "targets", Value: tried})
	}
	return res
}
