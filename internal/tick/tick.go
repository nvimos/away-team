// Package tick implements the away tick loop (away-spec.md §6.2, build
// order item 6): pick active jobs, gate each on idle and power, run it via
// the runner, classify the outcome (D1/D33), and persist the transition.
//
// Outcome classification (D1, D33, spec §6.1):
//   - "remaining work = no"  -> done
//   - nonzero exit (not killed) -> failed
//   - "yes" with a count lower than last_count -> stall_ticks reset
//   - "yes" without a decrease (or without a count) -> stall_ticks++;
//     3 consecutive -> stalled
//   - killed runs are stall-neutral; a cap kill increments
//     consecutive_timeouts, and 3 consecutive cap-kills with no completed
//     run in between mark the job stalled with reason "cap-loop"
//   - a missing/unparseable status line (Remaining == "unknown") is
//     uninformative: last_count untouched, stall-neutral (D33)
//   - an unreachable folder or make binary -> blocked (D12): recoverable,
//     consumes no stall ticks, not failed
//
// IdleSource and PowerChecker are the frozen job seams (implementations are
// wave E); they are injected via Options and consulted before each job. The
// caller's context is honoured between jobs and before each start.
//
// Test-only seam (D32): when the environment variable AWAY_FAKE_IDLE=1 is
// set, the CLI wires a FakeIdleSource that always reports idle, so the tick
// start gate passes without real input. Production code ignores the
// variable; the seam exists only for tests and the e2e harness.
//
// All persisted timestamps are UTC (D14).
package tick

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// Tunables (spec §6.2, §7.3).
const (
	// IdleAfter is the input-idle threshold for the start gate (v1: 10m).
	IdleAfter = 10 * time.Minute
	// StallTicksToStalled is the number of consecutive no-progress runs
	// (or cap-kills) after which a job is stalled.
	StallTicksToStalled = 3
	// InfraErrorsToFailed is the number of consecutive run-start
	// failures after which a job is failed (spec §6.1).
	InfraErrorsToFailed = 3
	// CrashMargin is added to max_run when reaping crash markers.
	CrashMargin = 5 * time.Minute
)

// RunFunc executes one real run of j (without DRY) and reports the raw
// runner result. The real implementation calls runner.Run directly (D33:
// the tick loop needs the tri-state Remaining, which the lossy job.Runner
// adapter cannot express); tests inject fakes.
type RunFunc func(ctx context.Context, j job.Job) (runner.RunResult, error)

// RealRun is the production RunFunc: runner.Run in the job folder with the
// job's normalized vars and its MaxRun cap.
func RealRun(ctx context.Context, j job.Job) (runner.RunResult, error) {
	return runner.Run(ctx, runner.Options{
		Dir:    j.Dir,
		Target: j.Target,
		Vars:   runner.SortedVars(j.Vars),
		Cap:    j.MaxRun.Std(),
	})
}

// Options carries the injected seams for one tick session. Store is
// required; Runner defaults to RealRun; Idle and Power default to nil,
// which means "no restriction" (the wave-E implementations plug in here;
// a nil Idle deliberately fails OPEN rather than blocking tests).
type Options struct {
	Store  *store.Store
	Runner RunFunc
	Idle   job.IdleSource
	Power  job.PowerChecker
	Log    job.Logger
	// Now overrides the clock (tests). Nil means time.Now, stored UTC.
	Now func() time.Time
	// Infra tracks consecutive run-start failures per job across passes
	// (3 -> failed, spec §6.1). Run allocates it when nil; tests and
	// long-lived supervisors pass a shared map.
	Infra map[string]int
	// IdleAfter overrides the idle threshold; <= 0 means IdleAfter.
	IdleAfter time.Duration
}

func (o *Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

func (o *Options) idleAfter() time.Duration {
	if o.IdleAfter > 0 {
		return o.IdleAfter
	}
	return IdleAfter
}

func (o *Options) logf(event, id string, kv ...job.KV) {
	if o.Log != nil {
		o.Log.Log(event, id, kv...)
	}
}

// FakeIdleSource always reports idle (last real input far in the past).
// Wired by the CLI only when AWAY_FAKE_IDLE=1 (D32, test-only seam).
type FakeIdleSource struct{}

// LastRealInput implements job.IdleSource with a sentinel long past.
func (FakeIdleSource) LastRealInput() time.Time { return time.Unix(0, 0).UTC() }

// Run is the tick loop: reap crash markers, pick runnable jobs (UI lock
// aware), run each one, persist each transition, and return when the queue
// is empty, the user is active, a gate fails, or ctx is cancelled.
func Run(ctx context.Context, opts Options) error {
	if opts.Store == nil {
		return errors.New("tick: nil store")
	}
	run := opts.Runner
	if run == nil {
		run = RealRun
	}
	opts.logf("tick_start", "", job.KV{Key: "pid", Value: fmt.Sprint(os.Getpid())})
	defer opts.logf("tick_end", "")

	reapCrashMarkers(opts)

	if err := ctx.Err(); err != nil {
		return err
	}
	jobs, err := opts.Store.Load()
	if err != nil {
		return fmt.Errorf("tick: load store: %w", err)
	}
	pick := pickable(jobs)
	if len(pick) == 0 {
		return nil // queue empty: the supervisor exits (spec §6.2)
	}
	// UI lock (OPEN-9): one UI job at a time, and UI and non-UI jobs do
	// not mix in one pass.
	if hasUI(pick) {
		pick = uiOnly(pick)
	}
	if opts.Infra == nil {
		opts.Infra = map[string]int{}
	}
	infra := opts.Infra
	for _, j := range pick {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		stop, err := runOne(ctx, opts, run, j, infra)
		if err != nil {
			opts.logf("tick_error", j.ID, job.KV{Key: "error", Value: err.Error()})
		}
		if stop {
			return err
		}
	}
	return nil
}

// runOne gates, runs and persists one job. infra counts consecutive
// run-start failures per job (3 -> failed, spec §6.1). stop reports whether
// the loop must end (gate failed for every remaining job, or a fatal store
// error).
func runOne(ctx context.Context, opts Options, run RunFunc, j job.Job, infra map[string]int) (stop bool, err error) {
	now := opts.now()

	// Reachability (D12): unreachable folder or make -> blocked, no
	// stall tick, recoverable.
	if reason := unreachable(j); reason != "" {
		j2 := j
		j2.State = job.StateBlocked
		j2.Reason = reason
		store.ApplyState(&j2, now)
		if err := persist(opts, j2); err != nil {
			return true, err
		}
		opts.logf("state_changed", j.ID, job.KV{Key: "from", Value: string(j.State)},
			job.KV{Key: "to", Value: string(job.StateBlocked)}, job.KV{Key: "reason", Value: reason})
		return false, nil
	}

	// Idle start gate (§7.3): unknown input -> fail closed to "not idle".
	if opts.Idle != nil {
		last := opts.Idle.LastRealInput()
		idle := !last.IsZero() && now.Sub(last) >= opts.idleAfter()
		opts.logf("gate_idle", j.ID, job.KV{Key: "idle", Value: fmt.Sprint(idle)})
		if !idle {
			return true, nil // user active: the whole pass stops
		}
	}

	// Power start gate (§7.1): on battery below 35% (and not charging,
	// and percent known) no run starts. Unknown power is no restriction.
	if opts.Power != nil {
		ps, err := opts.Power.Status()
		if err != nil {
			opts.logf("gate_power_error", j.ID, job.KV{Key: "error", Value: err.Error()})
		} else {
			allowed := ps.OnAC || ps.Charging || ps.Unknown || ps.Percent >= 35
			opts.logf("gate_power", j.ID, job.KV{Key: "allowed", Value: fmt.Sprint(allowed)},
				job.KV{Key: "percent", Value: fmt.Sprint(ps.Percent)})
			if !allowed {
				return true, nil // battery floor: stop the pass
			}
		}
	}

	// Crash marker before the run (§6.2); cleared after.
	j.RunningSince = &now
	j.RunPID = 0
	if err := persist(opts, j); err != nil {
		return true, err
	}
	opts.logf("run_start", j.ID, job.KV{Key: "target", Value: j.Target})

	res, rerr := run(ctx, j)
	end := opts.now()
	opts.logf("run_end", j.ID,
		job.KV{Key: "exit", Value: fmt.Sprint(res.ExitCode)},
		job.KV{Key: "killed_by", Value: res.KilledBy},
		job.KV{Key: "remaining", Value: res.Remaining})

	j2, fatal, ferr := applyOutcome(j, res, rerr, end)
	if rerr == nil {
		delete(infra, j.ID)
	} else if errors.Is(rerr, runner.ErrIncomplete) || errors.Is(rerr, runner.ErrKillFailed) {
		infra[j.ID]++
		if infra[j.ID] >= InfraErrorsToFailed {
			j2.State = job.StateFailed
			j2.Reason = "repeated infra errors"
			store.ApplyState(&j2, end)
			ferr = j2.Reason
		}
	}
	if ferr != "" {
		opts.logf("state_changed", j.ID, job.KV{Key: "from", Value: string(j.State)},
			job.KV{Key: "to", Value: string(j2.State)}, job.KV{Key: "reason", Value: ferr})
	}
	j2.RunningSince = nil
	j2.RunPID = 0
	if err := persist(opts, j2); err != nil {
		return true, err
	}
	return fatal, nil
}

// applyOutcome classifies one run per D1/D33 and returns the updated job.
// fatal marks a store-level refusal (the caller aborts the pass).
func applyOutcome(j job.Job, res runner.RunResult, rerr error, end time.Time) (job.Job, bool, string) {
	j2 := j
	j2.LastRun = &end
	j2.KilledBy = res.KilledBy

	// The run could not start (missing make, unreadable dir despite the
	// reachability check, spawn failure): an infra error, not a stall.
	if rerr != nil {
		if errors.Is(rerr, runner.ErrIncomplete) || errors.Is(rerr, runner.ErrKillFailed) {
			j2.LastError = rerr.Error()
			// counted by the caller across runs; here stay active
			return j2, false, ""
		}
		j2.LastError = rerr.Error()
		j2.State = job.StateFailed
		j2.Reason = rerr.Error()
		store.ApplyState(&j2, end)
		return j2, false, "run error: " + rerr.Error()
	}

	// Killed runs print no status line and are stall-neutral (D1).
	if res.KilledBy != "" {
		if res.KilledBy == runner.KilledByCap {
			j2.ConsecutiveTimeouts++
			if j2.ConsecutiveTimeouts >= StallTicksToStalled {
				j2.State = job.StateStalled
				j2.Reason = "cap-loop"
				store.ApplyState(&j2, end)
				return j2, false, "3 consecutive cap-kills"
			}
		}
		return j2, false, ""
	}

	// Nonzero exit without a kill -> failed (spec §6.1).
	if res.ExitCode != 0 {
		j2.State = job.StateFailed
		j2.Reason = fmt.Sprintf("exit code %d", res.ExitCode)
		j2.LastError = fmt.Sprintf("make exited %d", res.ExitCode)
		store.ApplyState(&j2, end)
		return j2, false, j2.Reason
	}

	switch res.Remaining {
	case "no":
		j2.State = job.StateDone
		if res.Count != nil {
			c := *res.Count
			j2.LastCount = &c
		}
		j2.ConsecutiveTimeouts = 0
		store.ApplyState(&j2, end)
		return j2, false, "remaining work = no"
	case "yes":
		j2.ConsecutiveTimeouts = 0
		if res.Count != nil {
			c := *res.Count
			if j2.LastCount == nil {
				// First informative run: baseline, not a stall.
				j2.LastCount = &c
			} else if c < *j2.LastCount {
				j2.LastCount = &c
				j2.StallTicks = 0
			} else {
				j2.LastCount = &c
				j2.StallTicks++
			}
		} else {
			// Count-less line: the guard degrades (D1), it does not fail.
			j2.StallTicks++
		}
		if j2.StallTicks >= StallTicksToStalled {
			j2.State = job.StateStalled
			j2.Reason = "no-progress"
			store.ApplyState(&j2, end)
			return j2, false, "no progress for 3 runs"
		}
		return j2, false, ""
	default:
		// "unknown": uninformative run (D33) — last_count untouched,
		// stall-neutral, same as a killed run.
		return j2, false, ""
	}
}

// unreachable reports why j cannot run right now, or "" when it can (D12).
func unreachable(j job.Job) string {
	if _, err := os.Stat(j.Dir); err != nil {
		return "folder unreachable: " + err.Error()
	}
	if _, err := os.Stat(filepath.Join(j.Dir, "Makefile")); err != nil {
		// The makefile may use one of the alternate spellings.
		found := false
		for _, name := range []string{"makefile", "GNUmakefile"} {
			if _, err := os.Stat(filepath.Join(j.Dir, name)); err == nil {
				found = true
				break
			}
		}
		if !found {
			return "no Makefile in folder"
		}
	}
	if _, err := exec.LookPath("make"); err != nil {
		return "make not on PATH: " + err.Error()
	}
	return ""
}

// pickable returns the active jobs in stable id order.
func pickable(jobs []job.Job) []job.Job {
	var out []job.Job
	for _, j := range jobs {
		if j.State == job.StateActive {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func hasUI(js []job.Job) bool {
	for _, j := range js {
		if j.UI {
			return true
		}
	}
	return false
}

func uiOnly(js []job.Job) []job.Job {
	var out []job.Job
	for _, j := range js {
		if j.UI {
			out = append(out, j)
		}
	}
	return out
}

// reapCrashMarkers clears running_since/run_pid left by a crashed previous
// tick (spec §6.2): a marker older than max_run + margin is stale; the job
// stays active for the stall guard to judge from completed runs.
func reapCrashMarkers(opts Options) {
	_ = opts.Store.WithLock(func(tx *store.Tx) error {
		cur, err := tx.Load()
		if err != nil {
			return err
		}
		now := opts.now()
		changed := false
		for i := range cur {
			j := &cur[i]
			if j.RunningSince == nil {
				continue
			}
			limit := j.MaxRun.Std() + CrashMargin
			if j.MaxRun.Std() == 0 {
				limit = 24*time.Hour + CrashMargin // no cap: generous bound
			}
			if now.Sub(*j.RunningSince) > limit {
				opts.logf("reaped", j.ID, job.KV{Key: "since", Value: j.RunningSince.Format(time.RFC3339)})
				j.RunningSince = nil
				j.RunPID = 0
				changed = true
			}
		}
		if !changed {
			return nil
		}
		return tx.Save(cur)
	})
}

// persist writes one job's record back to the store (short jobs.lock
// critical section only).
func persist(opts Options, j job.Job) error {
	return opts.Store.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				cur[i] = j
				return cur, nil
			}
		}
		return cur, fmt.Errorf("tick: job %s vanished from the store", j.ID)
	})
}
