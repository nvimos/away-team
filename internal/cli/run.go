// away run <id>: run one job now, without waiting for the idle and power
// gates, since the user asked for it.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"time"

	"away/internal/args"
	"away/internal/job"
	"away/internal/log"
	"away/internal/pathutil"
	"away/internal/runlock"
	"away/internal/store"
	"away/internal/tick"
)

func runRun(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("run", withHelp(args.Spec{
		Longs: map[string]args.Arity{"wait": args.NoArg},
	}), argv, "away run <id>", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	wait := res.Bool("wait")
	if len(res.Args) != 1 {
		fmt.Fprintln(errw, "usage: away run <id>|. [--wait]")
		return ExitUsage
	}
	if res.Args[0] == "." {
		return runRunDot(ctx, cfg, out, errw, wait)
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, res.Args[0])
	if err != nil {
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	// Background by default (owner, 2026-12-13): the shell comes back
	// immediately; a detached child does the waiting. --wait (or the
	// AWAY_RUN_CHILD marker set by the re-exec below) keeps the
	// foreground, blocking behaviour. The folder lock is probed first,
	// so a busy folder refuses synchronously instead of failing
	// invisibly in the detached child.
	if !wait && os.Getenv("AWAY_RUN_CHILD") == "" {
		// Parent-side pickability (review.d44d51.muse-ember-1.1-free.md
		// blocker 1): a done/rejected/cancelled job would otherwise be
		// reported as started while the detached child dies silently.
		// Same set as tick.pickable: active, plus blocked for the
		// reachability re-check.
		if j.State != job.StateActive && j.State != job.StateBlocked {
			fmt.Fprintf(errw, "away run: not started, %s is %s %s\n", j.ID, j.State, j.Reason)
			return ExitRejected
		}
		lockName := runlock.Name(j.Dir)
		probe := &store.Store{Dir: dir, LockTimeout: time.Millisecond}
		plk, perr := probe.AcquireLock(lockName)
		if perr != nil {
			if errors.Is(perr, store.ErrLockBusy) {
				fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %s)\n", pathutil.ToReport(j.Shown()), holderPID(dir, lockName))
				return ExitRejected
			}
			fmt.Fprintf(errw, "away run: %v\n", perr)
			return ExitRejected
		}
		// Single-flight claim (runlock.Claim): created exclusively
		// while the probe lock is held and kept until the child owns
		// the folder lock, closing the probe-then-release window in
		// which a second background run or a supervisor tick could
		// both pass and one run would then fail invisibly in its
		// detached child. The lock stays held across the spawn.
		token := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
		if cerr := runlock.Create(dir, lockName, runlock.NewClaim(token)); cerr != nil {
			if !errors.Is(cerr, runlock.ErrClaimed) {
				_ = plk.Release()
				fmt.Fprintf(errw, "away run: %v\n", cerr)
				return ExitRejected
			}
			existing, _ := runlock.Load(dir, lockName)
			if !existing.Stale(time.Now()) {
				busyPID := fmt.Sprint(existing.PID)
				_ = plk.Release()
				fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %s)\n", pathutil.ToReport(j.Shown()), busyPID)
				return ExitRejected
			}
			_ = runlock.Remove(dir, lockName)
			if cerr := runlock.Create(dir, lockName, runlock.NewClaim(token)); cerr != nil {
				_ = plk.Release()
				fmt.Fprintf(errw, "away run: %v\n", cerr)
				return ExitRejected
			}
		}
		exe, err := os.Executable()
		if err != nil {
			_ = runlock.Remove(dir, lockName)
			_ = plk.Release()
			fmt.Fprintf(errw, "away run: %v\n", err)
			return ExitRejected
		}
		var pid int
		if cfg.BackgroundRun != nil {
			pid, err = cfg.BackgroundRun(j.ID)
		} else {
			cmd := exec.Command(exe, "run", j.ID, "--wait")
			cmd.Env = append(os.Environ(), "AWAY_RUN_CHILD=1", "AWAY_RUN_CLAIM="+token)
			detach(cmd)
			err = cmd.Start()
			if err == nil {
				pid = cmd.Process.Pid
			}
		}
		_ = plk.Release()
		if err != nil {
			runlock.RemoveToken(dir, lockName, token)
			fmt.Fprintf(errw, "away run: cannot start background run: %v\n", err)
			return ExitRejected
		}
		fmt.Fprintf(out, "away run: %s started in background (pid %d); \"away list\" shows the outcome\n", j.ID, pid)
		return ExitOK
	}
	// Stop watcher (TASK-317): the foreground (--wait / background
	// child) run registers before the folder lock, with this job as
	// its current job, so `away terminate` and `away stop <id>` can
	// reach it. The short-lived background parent above never
	// registers.
	stopCtx, cleanupStop, reg := startStopWatcher(ctx, errw, dir, "run "+j.ID)
	defer cleanupStop()
	if reg != nil {
		_ = reg.SetJob(j.ID)
	}

	// Per-project lock (owner, 2026-12-13): one run at a time per job
	// folder; unrelated folders run concurrently. The tick supervisor
	// takes the same lock for its pick (tick.runOne), so a scheduled
	// run and a manual run in one folder never overlap.
	lockName := runlock.Name(j.Dir)
	// A background child carries its parent's claim token: it waits
	// out the parent's brief hold instead of the usual 100 ms, then
	// clears the claim under the lock it now owns. The token is
	// consumed here so recipes never inherit it.
	claimToken := os.Getenv("AWAY_RUN_CLAIM")
	os.Unsetenv("AWAY_RUN_CLAIM")
	lockTimeout := 100 * time.Millisecond
	if claimToken != "" {
		lockTimeout = 10 * time.Second
	}
	guard := &store.Store{Dir: dir, LockTimeout: lockTimeout}
	lk, err := guard.AcquireLock(lockName)
	if err != nil {
		if errors.Is(err, store.ErrLockBusy) {
			fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %s)\n", pathutil.ToReport(j.Shown()), holderPID(dir, lockName))
			return ExitRejected
		}
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	if cl, _ := runlock.Load(dir, lockName); cl != nil {
		switch {
		case claimToken != "" && cl.Token == claimToken:
			_ = runlock.Remove(dir, lockName)
		case cl.Stale(time.Now()):
			_ = runlock.Remove(dir, lockName)
		default: // a background run is starting in this folder
			_ = lk.Release()
			fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %d)\n", pathutil.ToReport(j.Shown()), cl.PID)
			return ExitRejected
		}
	}
	defer func() { _ = lk.Release() }()

	ver := cfg.Version
	if ver == "" {
		ver = VersionFallback
	}
	var onRunJob func(string)
	if reg != nil {
		onRunJob = func(id string) { _ = reg.SetJob(id) }
	}
	ran, after, err := tick.RunOne(stopCtx, tick.Options{
		Store: st,
		Log:   log.New(dir),
		Warn: func(msg string) {
			// One warning per run-log failure; the same note is in away.log.
			fmt.Fprintf(errw, "away run: warning: %s\n", msg)
		},
		Away:       ver,
		ToolConfig: cfg.toolConfig,
		OnRunJob:   onRunJob,
	}, j.ID)
	if code := abortExitCode(stopCtx); code != -1 {
		return code
	}
	if interrupted(ctx) {
		return ExitSignal
	}
	if err != nil {
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	if !ran {
		fmt.Fprintf(errw, "away run: not started, %s is %s %s (see: away resume)\n", j.ID, after.State, after.Reason)
		return ExitRejected
	}
	line := fmt.Sprintf("ran %s %s", j.ID, after.State)
	if after.LastCount != nil {
		line += fmt.Sprintf(" remaining=%d", *after.LastCount)
	}
	if after.KilledBy != "" {
		line += " killed-by=" + after.KilledBy
	}
	if after.Reason != "" {
		line += " (" + after.Reason + ")"
	}
	if after.LastError != "" {
		fmt.Fprintf(errw, "away run: %s\n", after.LastError)
		fmt.Fprintln(out, line)
		return ExitRejected
	}
	fmt.Fprintln(out, line)
	return ExitOK
}

// runRunDot implements `away run .`: every job registered for exactly the
// current folder (jobsInCurrentDir, the rule of `remove .`/`runs .`),
// oldest first by creation time. Without --wait one detached child runs
// `away run . --wait`, since the jobs share one folder lock and parallel
// background runs would refuse each other. With --wait each job goes
// through the single-id path (its own folder lock and live-run guard).
// A failing job does not stop the rest; the exit code is 1 if any job
// failed or was not started. A signal or abort stops the loop at once
// and returns its code.
func runRunDot(ctx context.Context, cfg Config, out, errw io.Writer, wait bool) int {
	here, err := jobsInCurrentDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	if len(here) == 0 {
		wd, _ := os.Getwd()
		fmt.Fprintf(errw, "away run: no job registered in %s\n", pathutil.ToReport(wd))
		return ExitRejected
	}
	sort.SliceStable(here, func(a, b int) bool { return here[a].Created.Before(here[b].Created) })
	if !wait && os.Getenv("AWAY_RUN_CHILD") == "" {
		var pid int
		if cfg.BackgroundRun != nil {
			pid, err = cfg.BackgroundRun(".")
		} else {
			exe, eerr := os.Executable()
			if eerr != nil {
				fmt.Fprintf(errw, "away run: %v\n", eerr)
				return ExitRejected
			}
			cmd := exec.Command(exe, "run", ".", "--wait")
			cmd.Env = append(os.Environ(), "AWAY_RUN_CHILD=1")
			detach(cmd)
			err = cmd.Start()
			if err == nil {
				pid = cmd.Process.Pid
			}
		}
		if err != nil {
			fmt.Fprintf(errw, "away run: cannot start background run: %v\n", err)
			return ExitRejected
		}
		fmt.Fprintf(out, "away run: %d job(s) of this folder started in background (pid %d); \"away list .\" shows the outcome\n", len(here), pid)
		return ExitOK
	}
	code := ExitOK
	for _, j := range here {
		c := runRun(ctx, cfg, out, errw, []string{j.ID, "--wait"})
		switch c {
		case ExitOK:
		case ExitRejected:
			code = ExitRejected
		default:
			return c
		}
	}
	return code
}
