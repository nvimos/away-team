// Package tick implements the away tick loop (away-spec.md §6.2, build
// order item 6, D11/D35a): a long-lived supervisor that repeatedly
// re-loads the store, picks runnable jobs, gates each on idle and
// power, runs it via the runner, classifies the outcome (D1/D33), and
// persists the transition — until the queue is empty (after a short
// settle re-check) or a full cycle makes no progress (gates closed /
// nothing left that changed), so Run never hangs indefinitely and
// always honours ctx cancellation.
//
// Outcome classification (D1, D33, spec §6.1):
//   - "remaining work = no"  -> done
//   - nonzero exit (not killed) -> failed
//   - "yes" with a count lower than last_count -> stall_ticks reset
//   - "yes" with a higher count -> new baseline, stall-neutral (tasks added)
//   - "yes" with the same count (or without a count) -> stall_ticks++;
//     3 consecutive -> stalled
//   - killed runs are stall-neutral; a cap kill increments
//     consecutive_timeouts, and 3 consecutive cap-kills with no completed
//     run in between mark the job stalled with reason "cap-loop"
//   - a missing/unparseable status line (Remaining == "unknown") is
//     uninformative: last_count untouched, stall-neutral (D33)
//
// No-progress detector (D38): a dry-run target can exit 0, print
// "remaining work = yes [count=N]" and change nothing forever. After
// each completed "yes" run the supervisor hashes the run's captured
// output (RunResult.Tail — see the limit note on progressStreak) and
// tracks the consecutive identical-hash streak per job, in memory.
// The job is stalled with reason "no-progress" when the streak reaches
// NoProgressStreakLimit AND the job never reported "no" in those runs
// AND the count never decreased across them. A count decrease resets
// the streak even when the hash matches; a "no" run (or a nonzero
// exit) resets it; a killed or unknown-status run is stall-neutral and
// neither extends nor resets the streak (it neither proves nor
// disproves progress). Count-only regression is not detection: a
// legitimately blocked job can hold a count, so identical output is
// required to trip. Noisy output defeats the hash (any difference
// resets it) — acceptable for v1; the count check is the primary
// signal for counted jobs, and the in-memory streak means a supervisor
// crash only delays detection (it restarts from zero).
//   - an unreachable folder or make binary -> blocked (D12): recoverable,
//     consumes no stall ticks, not failed, and re-checked every cycle
//     (F4: blocked jobs are re-picked and run once reachable again)
//
// IdleSource and PowerChecker are the frozen job seams (implemented by
// internal/idle and internal/power); they are injected via Options and
// consulted before each job. The
// caller's context is honoured between jobs and before each start.
//
// Test-only seam (D32): when the environment variable AWAY_FAKE_IDLE=1 is
// set, the CLI (internal/cli) wires a FakeIdleSource that always reports
// idle, so the tick start gate passes without real input. The variable
// is honoured only at that CLI seam; the seam exists for tests and the
// e2e harness. Without it the CLI wires the real sources (wave E), and
// their fail-closed runtime states stay loud per job (gate_idle /
// gate_power_error / gate_power_unknown) plus a per-start gate_mode
// line naming the wired implementations.
//
// All persisted timestamps are UTC (D14).
package tick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"away/internal/deadrun"
	"away/internal/idle"
	"away/internal/job"
	"away/internal/power"
	"away/internal/runlock"
	"away/internal/runlogs"
	"away/internal/runner"
	"away/internal/store"
	"away/internal/terminate"
	"away/internal/toolpaths"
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
	// NoProgressStreakLimit is the number of consecutive identical-output
	// completed "yes" runs after which a job is stalled with reason
	// "no-progress" (D38; same family as the D26 cap-loop constant).
	NoProgressStreakLimit = 3
	// CrashMargin is added to max_run when reaping crash markers.
	CrashMargin = 5 * time.Minute
	// DefaultSettleDelay is how long an empty queue is re-checked
	// before the supervisor exits, so a job added during the settle
	// window is still seen in this session (D35a).
	DefaultSettleDelay = 200 * time.Millisecond
	// ShutdownDeadline is the one graceful-stop budget (OP ruling
	// D56, TASK-317): on an abort signal the graceful steps — the
	// runner's pre-kill run-log flush, the Job Object tree kill, the
	// footer write and the outcome persist in runOne — complete
	// inside it. The runner bounds its pre-kill flush by the same
	// value (terminate.GracefulDeadline).
	ShutdownDeadline = terminate.GracefulDeadline
)

// RunFunc executes one real run of j (without DRY) and reports the raw
// runner result. sink, when non-nil, is the run-log writer receiving the
// combined output (run-logs proposal; nil = no log). The real
// implementation calls runner.Run directly (D33: the tick loop needs the
// tri-state Remaining, which the lossy job.Runner adapter cannot express);
// tests inject fakes.
type RunFunc func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error)

// progressStreak is the D38 no-progress detector state for one job: the
// hash of the last completed "yes" run's output and the streak length.
//
// The hash covers runner.RunResult.Tail only — the last 10 output lines.
// The runner retains the last 64 KiB of combined output internally
// (runner/capture.go) but the frozen RunResult exposes only the tail, so
// identical earlier output is invisible here. Consequence: output that
// differs anywhere in the retained tail resets the streak (noisy output
// defeats the detector; acceptable for v1 — the count check is the
// primary signal for counted jobs), and two runs differing only beyond
// the tail hash equal. The state is in-memory per supervisor (like the
// infra counter): a crash or restart resets every streak, which only
// delays detection.
type progressStreak struct {
	count     int    // consecutive identical-hash "yes" runs
	lastHash  string // sha256 over the Tail of the last "yes" run
	lastCount *int   // parsed count of the last "yes" run (nil = none)
	stalled   bool   // this supervisor stalled the job; cleared on resume
}

// hashTail hashes the run's retained output tail (D38). Tail carries the
// status line, so an identical hash implies an identical printed count.
func hashTail(tail []string) string {
	h := sha256.New()
	for _, l := range tail {
		h.Write([]byte(l))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// updateProgressStreak feeds one completed "yes" run into the streak and
// reports whether the D38 trip condition now holds (streak reached the
// limit, no "no" in the streak — a "no" resets, so the streak cannot
// contain one — and no count decrease across the runs, which the
// decrease reset below also guarantees). A count decrease resets the
// streak even when the hash matches (the count is printed inside the
// hashed output, so this guards count-bearing lines the tail dropped).
func updateProgressStreak(s *progressStreak, res runner.RunResult) bool {
	if s == nil {
		return false
	}
	hash := hashTail(res.Tail)
	decreased := res.Count != nil && s.lastCount != nil && *res.Count < *s.lastCount
	if decreased || hash != s.lastHash {
		s.count = 1
	} else {
		s.count++
	}
	s.lastHash = hash
	if res.Count != nil {
		c := *res.Count
		s.lastCount = &c
	} else {
		s.lastCount = nil
	}
	return s.count >= NoProgressStreakLimit && !decreased
}

// RealRun is the production RunFunc: runner.Run in the job folder with the
// job's normalized vars, its MaxRun cap and, when the caller opened one,
// the run-log sink.
func RealRun(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
	return realRun(ctx, j, sink, nil)
}

// realRun is RealRun with the tier-1 tool lists threaded through to the
// runner (TASK-333).
func realRun(ctx context.Context, j job.Job, sink io.Writer, toolConfig map[string][]string) (runner.RunResult, error) {
	ro := runner.Options{
		Dir:        j.Dir,
		Target:     j.Target,
		Vars:       runner.SortedVars(j.Vars),
		Cap:        j.MaxRun.Std(),
		Sink:       sink,
		ToolConfig: toolConfig,
	}
	// Pre-kill flush hook (TASK-317): the run-log writer owned by
	// runOne flushes its 4 KiB buffer before the tree kill on a stop
	// signal, so output produced before the abort reaches the log.
	if f, ok := sink.(interface{ Flush() }); ok && f != nil {
		ro.PreKillFlush = f.Flush
	}
	return runner.Run(ctx, ro)
}

// Options carries the injected seams for one tick session. Store is
// required; Runner defaults to RealRun; Idle and Power default to nil,
// which means "no restriction" (library/test use; the production CLI
// wires the real sources — idle.Source()/power.Checker() — and their
// per-job fail-closed states are logged as gate_idle /
// gate_power_error / gate_power_unknown, with a gate_mode line naming
// the wired implementations at every tick-all start).
type Options struct {
	Store  *store.Store
	Runner RunFunc
	Idle   job.IdleSource
	// StartHook, when set, installs the input hook for one UI job run
	// and returns the hook-backed idle source for that run's activity
	// stop plus a stop func (idempotent). Nil: UI runs use Idle. It is
	// never called for non-UI runs (TASK-353).
	StartHook func() (job.IdleSource, func())
	Power     job.PowerChecker
	Log       job.Logger
	// Now overrides the clock (tests). Nil means time.Now, stored UTC.
	Now func() time.Time
	// Infra tracks consecutive infra errors per job across cycles of
	// this Run (3 -> failed, spec §6.1; D35a makes the counter
	// production-reachable by keeping one Run looping). Run allocates
	// it when nil; a shared map may be passed to carry counts across
	// Run calls (tests).
	Infra map[string]int
	// Progress tracks the D38 no-progress detector streak per job
	// across cycles of this Run, in memory (see progressStreak). Run
	// allocates it when nil; a shared map may be passed to carry
	// streaks across Run calls (tests). A fresh supervisor restarts
	// every streak from zero — detection is delayed, not lost.
	Progress map[string]*progressStreak
	// IdleAfter overrides the idle threshold; <= 0 means IdleAfter.
	IdleAfter time.Duration
	// SettleDelay overrides the empty-queue settle re-check;
	// <= 0 means DefaultSettleDelay.
	SettleDelay time.Duration
	// StopPoll overrides the stop-side polling cadence during a run
	// (battery + activity monitors, stop.go); <= 0 means StopPoll.
	StopPoll time.Duration
	// HoldsFolderLock marks the RunOne path: its caller (away run)
	// already holds the per-project run lock for the job folder, so
	// runOne must not acquire it again. The supervisor loop leaves it
	// false and takes the lock per run.
	HoldsFolderLock bool
	// HangAround, when true, keeps the supervisor alive when the queue
	// drains: instead of exiting it waits RestartEvery and re-checks.
	// False (or RestartEvery <= 0) exits on an empty queue as before.
	HangAround bool
	// RestartEvery is the wait between re-checks while hanging around.
	RestartEvery time.Duration
	// Warn prints one user-facing warning (the --wait path of `away
	// run`); nil = away.log only. Used for run-log failures, which
	// never fail the run.
	Warn func(msg string)
	// Away is the version string recorded in every run log header.
	Away string
	// ToolConfig is the tier-1 config search lists (TASK-333;
	// internal/config contents, loaded by the CLI). It feeds the
	// reachability make check and the production runner's tool
	// resolution. Nil = no config tier.
	ToolConfig map[string][]string
	// ToolLookup resolves a tool ("make", "sh") to an executable path
	// for run-log header provenance only (TASK-331); nil means
	// toolpaths.Lookup against ToolConfig and the process
	// environment — the same resolution the runner uses for make.
	// Tests inject a fake so header assertions need no real tools.
	// A miss ("") records an omitted field, never a failed run.
	ToolLookup func(tool string) string
	// OnRunJob, when non-nil, is called with the job id just before
	// its run starts and with "" when the run's outcome is persisted
	// (TASK-317): the CLI wires it to the process registry entry so
	// `away stop <id>` can find the process running that job (the
	// supervisor while it runs the job, or a run/--wait process).
	OnRunJob func(jobID string)
}

func (o *Options) settleDelay() time.Duration {
	if o.SettleDelay > 0 {
		return o.SettleDelay
	}
	return DefaultSettleDelay
}

// waitCtx sleeps d or until ctx is cancelled.
func waitCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (o *Options) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

// disablePoll is how often a hang-around supervisor checks the disable
// stop request while waiting for its next re-check.
const disablePoll = 100 * time.Millisecond

// waitRestart waits d (the hang-around interval) while polling the
// disable stop request. stopped is true when the request appeared.
func (o *Options) waitRestart(ctx context.Context, d time.Duration) (stopped bool, err error) {
	deadline := time.Now().Add(d)
	for {
		if o.disabled() {
			return true, nil
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return false, nil
		}
		wait := disablePoll
		if rem < wait {
			wait = rem
		}
		if err := waitCtx(ctx, wait); err != nil {
			return false, err
		}
	}
}

func (o *Options) idleAfter() time.Duration {
	if o.IdleAfter > 0 {
		return o.IdleAfter
	}
	return IdleAfter
}

// disabled reports the persistent disable stop request in the store
// directory (spec sections 6.2 and 8, D60).
func (o *Options) disabled() bool {
	return o.Store != nil && DisableRequested(o.Store.Dir)
}

func (o *Options) logf(event, id string, kv ...job.KV) {
	if o.Log != nil {
		o.Log.Log(event, id, kv...)
	}
}

// warnf notes a run-log failure in away.log and, when a Warn sink is
// wired (--wait), prints one warning. Never fails the run.
func (o *Options) warnf(msg string) {
	o.logf("runlog_error", "", job.KV{Key: "note", Value: msg})
	if o.Warn != nil {
		o.Warn(msg)
	}
}

// FakeIdleSource always reports idle (last real input far in the past).
// Wired by the CLI only when AWAY_FAKE_IDLE=1 (D32, test-only seam).
type FakeIdleSource struct{}

// LastRealInput implements job.IdleSource with a sentinel long past.
func (FakeIdleSource) LastRealInput() time.Time { return time.Unix(0, 0).UTC() }

// Run is the D11/D35a long-lived supervisor: reap crash markers once,
// then loop — re-load the store every cycle (jobs added mid-session
// are seen), pick runnable jobs (UI-aware), run each one, persist
// each transition — until the queue is empty (after a settle re-check
// window) or a full cycle makes no progress (every remaining job is
// gated or changed nothing; the next scheduled trigger retries it).
// ctx cancellation is honoured between jobs and while settling, so
// Run cannot hang indefinitely: every non-terminating outcome is
// bounded (stall ticks, cap-kills and infra errors all cap at 3).
func Run(ctx context.Context, opts Options) error {
	if opts.Store == nil {
		return errors.New("tick: nil store")
	}
	run := opts.Runner
	if run == nil {
		tc := opts.ToolConfig
		run = func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
			return realRun(ctx, j, sink, tc)
		}
	}
	// The build that ticks is the scheduled task's installed binary,
	// not necessarily the one the owner just built (a stale install
	// writes no run logs at all), so every tick names its version.
	startKV := []job.KV{{Key: "pid", Value: fmt.Sprint(os.Getpid())}}
	if opts.Away != "" {
		startKV = append(startKV, job.KV{Key: "away", Value: opts.Away})
	}
	opts.logf("tick_start", "", startKV...)
	defer opts.logf("tick_end", "")

	// Disable stop request (D60): a supervisor starting while disabled
	// exits at once, and every later check prevents new runs.
	if opts.disabled() {
		return nil
	}

	if _, derr := deadrun.Detect(opts.Store, opts.now(), opts.logf); derr != nil {
		return fmt.Errorf("tick: dead-run detection: %w", derr)
	}
	reapCrashMarkers(opts)

	if opts.Infra == nil {
		opts.Infra = map[string]int{}
	}
	infra := opts.Infra
	if opts.Progress == nil {
		opts.Progress = map[string]*progressStreak{}
	}
	streaks := opts.Progress
	// tried holds jobs that already got a turn in this Run without a
	// material change (stall-neutral run, busy folder): they are not
	// picked again, so one tick-all runs such a job once (TASK-354).
	tried := map[string]bool{}
	lastUI := false // kind served by the previous cycle (UI lock fairness)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if opts.disabled() {
			return nil
		}
		jobs, err := opts.Store.Load()
		if err != nil {
			return fmt.Errorf("tick: load store: %w", err)
		}
		pick := without(pickable(jobs), tried)
		if len(pick) == 0 {
			// Queue empty: settle briefly and re-check so a job added
			// during the window is seen before exiting (§6.2). Poll
			// within the settle window instead of one fixed wait so an
			// add that lands mid-window is noticed promptly (and the
			// supervisor stays responsive under scheduling delays).
			delay := opts.settleDelay()
			if delay <= 0 {
				jobs, err = opts.Store.Load()
				if err != nil {
					return fmt.Errorf("tick: load store: %w", err)
				}
				pick = without(pickable(jobs), tried)
			} else {
				poll := 10 * time.Millisecond
				if poll > delay {
					poll = delay
				}
				deadline := time.Now().Add(delay)
				for len(pick) == 0 && time.Until(deadline) > 0 {
					if opts.disabled() {
						return nil
					}
					wait := poll
					if rem := time.Until(deadline); wait > rem {
						wait = rem
					}
					if err := waitCtx(ctx, wait); err != nil {
						return err
					}
					jobs, err = opts.Store.Load()
					if err != nil {
						return fmt.Errorf("tick: load store: %w", err)
					}
					pick = without(pickable(jobs), tried)
				}
			}
			if len(pick) == 0 {
				if opts.HangAround && opts.RestartEvery > 0 {
					// Hang around: stay alive and re-check after the
					// configured interval instead of exiting. Poll the
					// disable request so an idle supervisor exits at once.
					stopped, err := opts.waitRestart(ctx, opts.RestartEvery)
					if err != nil {
						return err
					}
					if stopped {
						return nil
					}
					continue
				}
				return nil // queue empty: the supervisor exits (spec §6.2)
			}
		}
		if opts.disabled() {
			return nil
		}
		// UI lock (OPEN-9): one UI job at a time, and UI and non-UI
		// jobs do not mix within one cycle.
		// The kind served alternates between cycles and starts with the
		// lowest id, so a UI job never starves a plain job (TASK-354);
		// every job left out is logged with its reason.
		if hasUI(pick) && len(uiOnly(pick)) < len(pick) {
			wantUI := pick[0].UI
			if lastUI == wantUI {
				wantUI = !wantUI
			}
			var keep []job.Job
			for _, j := range pick {
				if j.UI == wantUI {
					keep = append(keep, j)
				} else {
					opts.logf("job_skipped", j.ID, job.KV{Key: "reason", Value: "ui-lock: other kind runs this cycle"})
				}
			}
			pick = keep
		}
		lastUI = pick[0].UI
		cycleProgress := false
		stopped := false
		tracker := newActivityTracker(opts)
		for _, j := range pick {
			if err := ctx.Err(); err != nil {
				return err
			}
			if opts.disabled() {
				return nil
			}
			stop, progress, rerr := runOne(ctx, opts, run, j, infra, streaks, tracker)
			if rerr != nil {
				opts.logf("tick_error", j.ID, job.KV{Key: "error", Value: rerr.Error()})
				return rerr // fatal store-level error: stop condition (§6.2)
			}
			cycleProgress = cycleProgress || progress
			if !progress {
				tried[j.ID] = true
			}
			if stop {
				stopped = true
				break // gate closed for every remaining job this cycle
			}
		}
		if stopped && !cycleProgress {
			return nil // gate closed: the next trigger retries
		}
		if !cycleProgress {
			// Nothing changed this cycle (every outcome was stall-neutral
			// with no state change): run any job not yet tried (the other
			// UI kind), else exit rather than spin; the next trigger retries.
			left, lerr := opts.Store.Load()
			if lerr != nil {
				return fmt.Errorf("tick: load store: %w", lerr)
			}
			if len(without(pickable(left), tried)) == 0 {
				return nil
			}
		}
	}
}

// runOne gates, runs and persists one job. infra counts consecutive
// infra errors per job (3 -> failed, spec §6.1). stop reports that a
// gate closed for every remaining job this cycle; progress reports
// that the job's record materially changed (or an infra error was
// counted) so the supervisor should run another cycle. err is a
// fatal store-level failure. tracker, when non-nil, feeds the
// stop-side activity monitor (stop.go). streaks is the shared D38
// no-progress detector state (per supervisor, in memory).
func runOne(ctx context.Context, opts Options, run RunFunc, j job.Job, infra map[string]int, streaks map[string]*progressStreak, tracker *idle.Tracker) (stop bool, progress bool, err error) {
	now := opts.now()

	// D38 resume reset: an owner resume (away resume) reactivates a
	// job this supervisor stalled; its stale streak must not make the
	// next trip cheaper than NoProgressStreakLimit fresh runs.
	if s, ok := streaks[j.ID]; ok && s.stalled && j.State == job.StateActive {
		delete(streaks, j.ID)
	}

	// Reachability (D12, F4): unreachable folder or make -> blocked,
	// no stall tick. Blocked is NOT sticky: pickable includes blocked
	// jobs and reachability is re-checked every cycle, so a transient
	// outage (drive not yet mounted at logon) recovers on a later
	// cycle. Still unreachable with the same reason: no persist, no
	// repeated state_changed log, no progress.
	if reason := unreachable(j, opts.ToolConfig); reason != "" {
		// Merge into the CURRENT record inside jobs.lock (F7): a
		// concurrent cancel is never clobbered by this snapshot.
		cur, changed, err := persistBlockedTransition(opts, j.ID, reason, now)
		if err != nil {
			return true, false, err
		}
		if cur.State != job.StateBlocked {
			return false, false, nil // concurrently terminal/other: skip
		}
		if changed {
			opts.logf("state_changed", j.ID, job.KV{Key: "from", Value: string(j.State)},
				job.KV{Key: "to", Value: string(job.StateBlocked)}, job.KV{Key: "reason", Value: reason})
		}
		return false, changed, nil
	}
	if j.State == job.StateBlocked {
		// Reachable again: clear the block and run this cycle. The
		// cleared state reaches the store with the crash-marker
		// persist below (a gate stop leaves the stored record
		// blocked for the next cycle/trigger to re-check).
		opts.logf("state_changed", j.ID, job.KV{Key: "from", Value: string(job.StateBlocked)},
			job.KV{Key: "to", Value: string(job.StateActive)}, job.KV{Key: "reason", Value: "folder/make reachable again"})
		j.State = job.StateActive
		j.Reason = ""
	}

	// Idle start gate (§7.3): unknown input -> fail closed to "not idle".
	if opts.Idle != nil {
		last := opts.Idle.LastRealInput()
		idle := !last.IsZero() && now.Sub(last) >= opts.idleAfter()
		opts.logf("gate_idle", j.ID, job.KV{Key: "idle", Value: fmt.Sprint(idle)})
		if !idle {
			return true, false, nil // user active: the whole cycle stops
		}
	}

	// Power start gate (section 7.1): one policy, the power package's
	// own StartAllowed (on battery below 35% and not charging and
	// percent known, no run starts; unknown percent is no restriction).
	// A checker ERROR is different from an unknown reading: fail
	// closed and stop the cycle (D35b) rather than falling through to
	// an ungated run.
	if opts.Power != nil {
		ps, err := opts.Power.Status()
		if err != nil {
			opts.logf("gate_power_error", j.ID, job.KV{Key: "error", Value: err.Error()})
			return true, false, nil
		}
		allowed := power.StartAllowed(ps)
		if ps.Unknown {
			// Unknown battery percent (255): exempt from the percent
			// rules, but warned once per session (spec section 7.1).
			power.WarnUnknownOnce(func(msg string) {
				opts.logf("gate_power_unknown", j.ID, job.KV{Key: "note", Value: msg})
			})
		}
		opts.logf("gate_power", j.ID, job.KV{Key: "allowed", Value: fmt.Sprint(allowed)},
			job.KV{Key: "percent", Value: fmt.Sprint(ps.Percent)})
		if !allowed {
			return true, false, nil // battery floor: stop the cycle
		}
	}

	// Per-project run lock (owner, 2026-12-13): one make run at a time
	// per job folder. A manual `away run` in this folder holds the
	// lock, so the supervisor skips the job this cycle instead of
	// double-running make in one directory. RunOne's caller already
	// holds the lock (HoldsFolderLock), so the manual path never
	// re-acquires against itself.
	if !opts.HoldsFolderLock {
		lockName := runlock.Name(j.Dir)
		guard := &store.Store{Dir: opts.Store.Dir, LockTimeout: time.Millisecond}
		flk, ferr := guard.AcquireLock(lockName)
		if ferr != nil {
			opts.logf("run_busy", j.ID, job.KV{Key: "reason", Value: "another run in this folder is active"})
			return false, false, nil
		}
		// A background `away run` parent claims the folder before
		// spawning, and its child clears the claim only once it
		// holds this lock; a fresh claim seen under the lock means
		// that child is starting, so skip this cycle. A stale claim
		// (dead parent or child) is reaped and the pick proceeds.
		if cl, _ := runlock.Load(opts.Store.Dir, lockName); cl != nil {
			if cl.Stale(opts.now()) {
				_ = runlock.Remove(opts.Store.Dir, lockName)
			} else {
				opts.logf("run_busy", j.ID, job.KV{Key: "reason", Value: "another run in this folder is active"})
				_ = flk.Release()
				return false, false, nil
			}
		}
		defer func() { _ = flk.Release() }()
	}

	// Disable stop request (D60): a supervised run checks once more just
	// before the start marker. Manual `away run` (HoldsFolderLock) is
	// deliberately unaffected by the disable request.
	if !opts.HoldsFolderLock && opts.disabled() {
		return false, false, nil
	}

	// Crash marker before the run (§6.2); cleared after. The marker
	// write re-reads the current record inside jobs.lock (F7) and is
	// the last gate before invoking the runner: if the job was
	// concurrently cancelled/resumed to a non-runnable state, the
	// stale snapshot must not run. On proceed, j becomes the fresh
	// current record (block cleared, marker set) for outcome math.
	cur, proceed, err := persistStartMarker(opts, j.ID, now)
	if err != nil {
		return true, false, err
	}
	if !proceed {
		return false, false, nil
	}
	j = cur
	opts.logf("run_start", j.ID, job.KV{Key: "target", Value: j.Target})
	if opts.OnRunJob != nil {
		opts.OnRunJob(j.ID)
		defer opts.OnRunJob("")
	}

	// Run log (run-logs proposal): the header is written and on disk
	// before make starts; only then is last_run_log set. A logging
	// error never fails or stops the run and never touches last_error.
	rl, rlErr := startRunLog(opts, j, now)
	if rlErr != nil {
		opts.warnf(fmt.Sprintf("run log for %s could not be started: %v", j.ID, rlErr))
	} else {
		// The log path must be recorded (and runnability re-checked —
		// log creation widened the window after the start gate) before
		// make starts.
		runnable, merr := recordRunLog(opts, j.ID, rl.Rel())
		if merr != nil {
			// A store failure here must surface (it stops the
			// supervisor with a logged error); close the orphan log
			// with the real cause, never a success footer.
			_ = rl.Finish(runlogs.Outcome{
				End:       opts.now().Format("20060102T150405.000Z"),
				Remaining: "unknown",
				Error:     merr.Error(),
			})
			return true, false, merr
		}
		if !runnable {
			_ = rl.Finish(runlogs.Outcome{
				End:       opts.now().Format("20060102T150405.000Z"),
				Remaining: "unknown",
				Error:     "job no longer runnable before the run started",
			})
			return false, false, nil
		}
	}

	// Stop monitors (stop.go): the run gets its own context so a
	// battery or activity stop condition can kill the tree without
	// taking down the supervisor. The confirmed monitor cause
	// relabels the runner's "cancel" to killed_by=battery|activity —
	// supervisor-owned (spec section 9), and only when the PARENT
	// context is still alive (a real shutdown stays "cancel").
	// UI job (TASK-353): hooks exist only while this run lives; they
	// are removed on every exit path (normal, kill, cancel, timeout).
	stopHook := func() {}
	defer func() { stopHook() }()
	if j.UI && opts.StartHook != nil && opts.Idle != nil {
		var hookSrc job.IdleSource
		var rawStop func()
		hookSrc, rawStop = opts.StartHook()
		var once sync.Once
		stopHook = func() { once.Do(rawStop) }
		// Keep the loop tracker's activity-run grace state for this run.
		if tracker != nil {
			tracker = tracker.WithSource(hookSrc)
		} else {
			tracker = idle.NewTracker(hookSrc)
		}
	}
	runCtx, cancelRun, causeCh, monDone := opts.startStopMonitor(ctx, tracker)

	var sink io.Writer
	if rl != nil {
		sink = rl
	}
	res, rerr := run(runCtx, j, sink)
	stopHook() // hooks end with the run, kill paths included
	if rerr == nil {
		res = withChecker(runCtx, run, j, sink, res, opts.logf)
	}
	if cancelRun != nil {
		cancelRun()
	}
	if monDone != nil {
		<-monDone
	}
	// Abort precedence (TASK-317): a deliberate-stop cause on the
	// parent context (or reported by the runner) wins over every
	// other label — killed_by=abort, never battery/activity/cap, and
	// the run can never fail the job (below). A generic parent
	// cancel suppresses the monitor relabel instead (relabelKilledBy).
	abortCause := terminate.AbortCauseString(ctx)
	if abortCause == "" {
		abortCause = res.Aborted
	}
	if abortCause != "" {
		res.Aborted = abortCause
		res.KilledBy = runner.KilledByAbort
		res.Killed = true
	} else {
		res.KilledBy = relabelKilledBy(res.KilledBy, stopCause(causeCh), ctx)
	}
	end := opts.now()
	if abortCause != "" {
		// Safe k=v only (id is the log id): no free command text.
		opts.logf("run_aborted", j.ID,
			job.KV{Key: "cause", Value: abortCause},
			job.KV{Key: "pid", Value: fmt.Sprint(os.Getpid())})
	}
	opts.logf("run_end", j.ID,
		job.KV{Key: "exit", Value: fmt.Sprint(res.ExitCode)},
		job.KV{Key: "killed_by", Value: res.KilledBy},
		job.KV{Key: "remaining", Value: res.Remaining})

	streak := streaks[j.ID]
	if streak == nil {
		streak = &progressStreak{}
		streaks[j.ID] = streak
	}
	// "Aborted never fails" (TASK-317): with an abort cause the
	// outcome is classified as the killed run it is, whatever the
	// runner returned — ErrKillFailed on the abort path is not an
	// infra error and cannot stall/fail the job, and a nonzero exit
	// (make died first) does not fail it either. Only clearing
	// running_since is real work (run_pid is always written 0).
	outcomeErr := rerr
	if abortCause != "" {
		outcomeErr = nil
	}
	j2, _, ferr := applyOutcome(j, res, outcomeErr, end, streak)
	if abortCause != "" {
		delete(infra, j.ID)
	} else if rerr == nil {
		delete(infra, j.ID)
	} else {
		// Every runner error (start failure, unconfirmed kill, wait
		// failure) is an infra error counted toward the spec §6.1
		// rule; the D35a loop keeps this counter advancing within
		// one Run until the job fails at 3 (F8).
		infra[j.ID]++
		if infra[j.ID] >= InfraErrorsToFailed {
			j2.State = job.StateFailed
			j2.Reason = "repeated infra errors"
			store.ApplyState(&j2, end)
			ferr = j2.Reason
		}
	}
	// Footer after the outcome is decided, so battery and idle stops
	// show their real cause and a failed run records its error.
	if rl != nil {
		// The footer error comes from THIS run only: the runner error,
		// else a nonzero exit, else a stall decision. LastError is
		// never read — it is history from earlier runs — and a clean
		// finished run ("remaining work = no") carries no error.
		errMsg := ""
		switch {
		case abortCause != "":
			errMsg = "" // the abort is the recorded cause, not an error
		case rerr != nil:
			errMsg = rerr.Error()
		case res.ExitCode != 0, j2.State == job.StateStalled || j2.State == job.StateFailed:
			errMsg = ferr
		}
		finish := rl.Finish
		if res.FlushAbandoned {
			// The pre-kill flush exceeded the 33 s budget and may
			// still hold the writer mutex: a fresh-handle footer is
			// the only path that keeps shutdown bounded (D56).
			finish = rl.FinishAbandoned
		}
		if err := finish(runlogs.Outcome{
			End:        end.Format("20060102T150405.000Z"),
			DurationMs: res.Duration.Milliseconds(),
			Exit:       res.ExitCode,
			KilledBy:   res.KilledBy,
			Remaining:  res.Remaining,
			Error:      errMsg,
			Aborted:    abortCause,
		}); err != nil {
			opts.warnf(fmt.Sprintf("run log for %s could not be finished: %v", j.ID, err))
		}
	}
	progress = outcomeChanged(j, j2) || rerr != nil
	j2.RunningSince = nil
	j2.RunPID = 0
	// Merge tick-owned outcome fields into the CURRENT record inside
	// jobs.lock (F7): a concurrent cancel (terminal state/reason/
	// finished) survives; only progress fields are merged onto it.
	merged, err := persistOutcome(opts, j2, end)
	if err != nil {
		return true, false, err
	}
	if ferr != "" && merged.State == j2.State {
		opts.logf("state_changed", j.ID, job.KV{Key: "from", Value: string(j.State)},
			job.KV{Key: "to", Value: string(merged.State)}, job.KV{Key: "reason", Value: ferr})
	}
	// D38 loud stall record: hash prefix and count of the repeated
	// output, so the owner can see what never changed. Covers both
	// stall reasons; only no-progress carries a meaningful hash.
	if merged.State == job.StateStalled && j.State != job.StateStalled {
		kv := []job.KV{{Key: "reason", Value: merged.Reason}}
		if merged.Reason == "no-progress" {
			kv = append(kv,
				job.KV{Key: "hash", Value: shortHash(streak.lastHash)},
				job.KV{Key: "streak", Value: fmt.Sprint(streak.count)})
			if streak.lastCount != nil {
				kv = append(kv, job.KV{Key: "count", Value: fmt.Sprint(*streak.lastCount)})
			}
		}
		opts.logf("job_stalled", j.ID, kv...)
		streak.stalled = true
	}
	return false, progress, nil
}

// shortHash truncates a hex hash for logs.
func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// lookupTool resolves tool for run-log header provenance: the
// injected ToolLookup seam when given, else the shared toolpaths
// resolution (ToolConfig tier 1, then PATH, then built-ins) against
// the process environment the run itself uses. Best-effort: a miss
// returns "" and the header simply omits the field.
func (o Options) lookupTool(tool string) string {
	if o.ToolLookup != nil {
		return o.ToolLookup(tool)
	}
	return toolpaths.Lookup(tool, o.ToolConfig, nil)
}

// startRunLog opens the run's log file (header on disk before make
// starts) under the store's state dir. The writer receives the combined
// output through the runner's sink; the log path stored in last_run_log
// is relative to the state dir.
func startRunLog(opts Options, j job.Job, start time.Time) (*runlogs.Writer, error) {
	argv := []string{"make", j.Target}
	argv = append(argv, runner.SortedVars(j.Vars)...)
	// Resolved tool provenance actually used for this run (TASK-331),
	// slash-separated like the other rendered paths. The job record
	// carries no make path (EnvRef is an unpopulated sidecar
	// reference, not a path), so both tools come from the same
	// resolution the runner applies; a miss omits the field.
	h := runlogs.Header{
		Job:    j.ID,
		Target: j.Target,
		Vars:   j.Vars,
		Dir:    j.Dir,
		Argv:   argv,
		PID:    os.Getpid(),
		Away:   opts.Away,
		Make:   filepath.ToSlash(opts.lookupTool("make")),
		Sh:     filepath.ToSlash(opts.lookupTool("sh")),
	}
	w, _, err := runlogs.Start(opts.Store.Dir, h, runlogs.StartOpts{Now: func() time.Time { return start }})
	return w, err
}

// recordRunLog stores rel in last_run_log, re-checking runnability
// inside jobs.lock: creating the log (mkdir + retention scan) widens
// the window after the persistStartMarker gate, so a concurrent
// cancel/re-add overrun must not let the stale snapshot run. When the
// job is no longer active/blocked the crash marker is cleared on the
// current record and proceed is false — the run is skipped.
func recordRunLog(opts Options, id, rel string) (proceed bool, err error) {
	runnable := false
	_, _, err = mutateJob(opts, id, func(cur *job.Job) bool {
		if cur.State != job.StateActive && cur.State != job.StateBlocked {
			cur.RunningSince = nil
			cur.RunPID = 0
			return true
		}
		runnable = true
		cur.LastRunLog = rel
		return true
	})
	return runnable, err
}

// outcomeChanged reports whether b materially differs from a for
// supervisor progress purposes (timestamps/markers excluded — an
// "unknown" run only stamps LastRun and must not keep the loop alive).
func outcomeChanged(a, b job.Job) bool {
	if a.State != b.State || a.Reason != b.Reason || a.StallTicks != b.StallTicks ||
		a.ConsecutiveTimeouts != b.ConsecutiveTimeouts || a.LastError != b.LastError ||
		a.KilledBy != b.KilledBy || a.Aborts != b.Aborts ||
		a.BatteryStops != b.BatteryStops || a.ActivityStops != b.ActivityStops ||
		a.CapKills != b.CapKills || a.LastAbortCause != b.LastAbortCause {
		return true
	}
	if (a.LastCount == nil) != (b.LastCount == nil) {
		return true
	}
	return a.LastCount != nil && b.LastCount != nil && *a.LastCount != *b.LastCount
}

// applyOutcome classifies one run per D1/D33 and returns the updated job.
// fatal marks a store-level refusal (the caller aborts the pass).
// streak is the job's D38 no-progress detector state, updated here for
// completed runs; nil disables the detector (never in production).
func applyOutcome(j job.Job, res runner.RunResult, rerr error, end time.Time, streak *progressStreak) (job.Job, bool, string) {
	j2 := j
	j2.LastRun = &end
	j2.KilledBy = res.KilledBy

	// The run could not start or did not complete cleanly (missing
	// make, spawn failure, unconfirmed kill, wait failure): an infra
	// error, not a stall and not an immediate failure. The caller
	// counts consecutive infra errors across cycles (3 -> failed,
	// spec §6.1) — including generic wait errors, which previously
	// bypassed the counter and failed the job on first sight (F8).
	if rerr != nil {
		j2.LastError = rerr.Error()
		return j2, false, ""
	}

	// Per-cause stop counters (TASK-317, OP D56 definitions): a
	// deliberate abort counts on Aborts (with last-abort stamp/cause);
	// battery/activity stops and cap kills are routine suspensions
	// counted per-cause, never as aborts. The snapshot j already
	// carries the prior counters; revive/cancel reset them (add.go /
	// cancel.go), and persistOutcome keeps a terminal record's
	// counters untouched (a cancelled state wins and does not count).
	switch res.KilledBy {
	case runner.KilledByAbort:
		j2.Aborts++
		t := end
		j2.LastAbort = &t
		j2.LastAbortCause = res.Aborted
		if j2.LastAbortCause == "" {
			j2.LastAbortCause = "terminate"
		}
	case KilledByBattery:
		j2.BatteryStops++
	case KilledByActivity:
		j2.ActivityStops++
	case runner.KilledByCap:
		j2.CapKills++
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

	// Nonzero exit without a kill -> failed (spec §6.1). The run was
	// not a clean "yes": the D38 streak resets (a resumed failed job
	// starts detection from zero).
	if res.ExitCode != 0 {
		if streak != nil {
			*streak = progressStreak{}
		}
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
		// Work finished: the D38 streak resets (moot once done, but
		// keeps the state honest for a resumed job).
		if streak != nil {
			*streak = progressStreak{}
		}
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
			} else if c > *j2.LastCount {
				// Tasks were added (away-sync, a new blocker): new
				// baseline, stall-neutral. Only a run that leaves the
				// count unchanged moves toward stalled.
				j2.LastCount = &c
			} else {
				j2.LastCount = &c
				j2.StallTicks++
			}
		} else {
			// Count-less line: the guard degrades (D1), it does not fail.
			j2.StallTicks++
		}
		// D38 trip: the identical-output streak reached the limit and
		// (by construction of the resets above) no run in the streak
		// reported "no" and the count never decreased across it.
		// Count-only regression is not detection: without identical
		// output the job is never flagged here (§6.1 stall_ticks is
		// bookkeeping only; the D38 streak owns the stall).
		if updateProgressStreak(streak, res) {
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
// toolConfig is the tier-1 config list (TASK-333): a make found there
// counts as reachable exactly like one on PATH.
func unreachable(j job.Job, toolConfig map[string][]string) string {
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
	if toolpaths.Lookup("make", toolConfig, nil) == "" {
		return "make not on PATH or in a known location"
	}
	return ""
}

// pickable returns the runnable jobs (active, plus blocked for the
// F4 reachability re-check) in stable id order.
func pickable(jobs []job.Job) []job.Job {
	var out []job.Job
	for _, j := range jobs {
		if j.State == job.StateActive || j.State == job.StateBlocked {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

// without drops the jobs whose id is in skip.
func without(js []job.Job, skip map[string]bool) []job.Job {
	var out []job.Job
	for _, j := range js {
		if !skip[j.ID] {
			out = append(out, j)
		}
	}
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

// mutateJob re-reads the store inside jobs.lock, applies fn to the
// CURRENT record for id, and saves only when fn changed it. Every
// tick transition goes through here (F7): snapshot fields loaded at
// cycle start never blindly replace a record a concurrent actor
// (cancel/resume/re-add) changed underneath the run. fn returns
// whether the record changed; the post-mutation record is returned.
func mutateJob(opts Options, id string, fn func(cur *job.Job) bool) (job.Job, bool, error) {
	var out job.Job
	changed := false
	err := opts.Store.WithLock(func(tx *store.Tx) error {
		cur, err := tx.Load()
		if err != nil {
			return err
		}
		for i := range cur {
			if cur[i].ID != id {
				continue
			}
			changed = fn(&cur[i])
			out = cur[i]
			if !changed {
				return nil
			}
			return tx.Save(cur)
		}
		return fmt.Errorf("tick: job %s vanished from the store", id)
	})
	return out, changed, err
}

// persistBlockedTransition merges a blocked transition (or no-op when
// already blocked with this reason) into the current record. Records
// in a non-active/non-blocked state (concurrent cancel/resume) are
// left untouched; changed reports whether anything was written.
func persistBlockedTransition(opts Options, id, reason string, now time.Time) (job.Job, bool, error) {
	return mutateJob(opts, id, func(cur *job.Job) bool {
		if cur.State != job.StateActive && cur.State != job.StateBlocked {
			return false
		}
		if cur.State == job.StateBlocked && cur.Reason == reason {
			return false
		}
		cur.State = job.StateBlocked
		cur.Reason = reason
		store.ApplyState(cur, now)
		return true
	})
}

// persistStartMarker sets the crash marker on the current record
// (clearing a block that reachability just proved stale). proceed is
// false when the job is no longer active/blocked — the runner must
// not be invoked on the stale cycle snapshot.
func persistStartMarker(opts Options, id string, now time.Time) (job.Job, bool, error) {
	proceed := false
	rec, _, err := mutateJob(opts, id, func(cur *job.Job) bool {
		if cur.State != job.StateActive && cur.State != job.StateBlocked {
			return false
		}
		if cur.State == job.StateBlocked {
			cur.State = job.StateActive
			cur.Reason = ""
		}
		t := now
		cur.RunningSince = &t
		cur.RunPID = os.Getpid()
		store.ApplyState(cur, now)
		proceed = true
		return true
	})
	return rec, proceed, err
}

// persistOutcome merges tick-owned outcome fields (counts, stall
// counters, last run/error, kill record, marker cleared) into the
// current record. State/Reason/Finished are taken from the outcome
// only when the current record is still non-terminal; a concurrent
// terminal transition (e.g. user cancel mid-run) keeps its state,
// reason and Finished and gains only the merged progress fields.
func persistOutcome(opts Options, o job.Job, end time.Time) (job.Job, error) {
	rec, _, err := mutateJob(opts, o.ID, func(cur *job.Job) bool {
		cur.LastCount = o.LastCount
		cur.StallTicks = o.StallTicks
		cur.ConsecutiveTimeouts = o.ConsecutiveTimeouts
		cur.LastRun = o.LastRun
		cur.LastError = o.LastError
		cur.KilledBy = o.KilledBy
		cur.RunningSince = nil
		cur.RunPID = 0
		if cur.State.Terminal() {
			// A terminal (cancelled) record wins: the run's stop
			// counters do not count onto it (TASK-317 precedence).
			return true
		}
		// Merge all six deliberate/routine stop counters (D59).
		cur.Aborts = o.Aborts
		cur.LastAbort = o.LastAbort
		cur.LastAbortCause = o.LastAbortCause
		cur.BatteryStops = o.BatteryStops
		cur.ActivityStops = o.ActivityStops
		cur.CapKills = o.CapKills
		cur.State = o.State
		cur.Reason = o.Reason
		store.ApplyState(cur, end)
		return true
	})
	return rec, err
}
