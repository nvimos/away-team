package runner

import (
	"away/internal/job"
)

// JobRunner adapts Run to the frozen job.Runner seam (internal/job). The
// outcome mapping is lossy by design: job.RunOutcome carries the boolean
// StatusYes, so an "unknown" remaining-work result reports false and the
// caller degrades the stall guard (D1) — it cannot distinguish unknown from
// "no" through the frozen interface.
type JobRunner struct{}

// compile-time check that the frozen interface is satisfied.
var _ job.Runner = JobRunner{}

// Run implements job.Runner.
func (JobRunner) Run(ctx job.Ctx, j job.Job, probe bool) (job.RunOutcome, error) {
	out, err := Run(ctx, Options{
		Dir:    j.Dir,
		Target: j.Target,
		Vars:   SortedVars(j.Vars),
		Probe:  probe,
		Cap:    j.MaxRun.Std(),
	})
	if err != nil {
		return job.RunOutcome{}, err
	}
	return job.RunOutcome{
		ExitCode:  out.ExitCode,
		StatusYes: out.Remaining == "yes",
		Count:     out.Count,
		KilledBy:  out.KilledBy,
		Duration:  out.Duration,
	}, nil
}
