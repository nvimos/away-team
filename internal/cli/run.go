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
		fmt.Fprintln(errw, "usage: away run <id> [--wait]")
		return ExitUsage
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
				fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %s)\n", pathutil.ToReport(j.Dir), holderPID(dir, lockName))
				return ExitRejected
			}
			fmt.Fprintf(errw, "away run: %v\n", perr)
			return ExitRejected
		}
		_ = plk.Release()
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(errw, "away run: %v\n", err)
			return ExitRejected
		}
		var pid int
		if cfg.BackgroundRun != nil {
			pid, err = cfg.BackgroundRun(j.ID)
		} else {
			cmd := exec.Command(exe, "run", j.ID, "--wait")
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
		fmt.Fprintf(out, "away run: %s started in background (pid %d); \"away list\" shows the outcome\n", j.ID, pid)
		return ExitOK
	}
	// Per-project lock (owner, 2026-12-13): one run at a time per job
	// folder; unrelated folders run concurrently. The tick supervisor
	// takes the same lock for its pick (tick.runOne), so a scheduled
	// run and a manual run in one folder never overlap.
	lockName := runlock.Name(j.Dir)
	guard := &store.Store{Dir: dir, LockTimeout: 100 * time.Millisecond}
	lk, err := guard.AcquireLock(lockName)
	if err != nil {
		if errors.Is(err, store.ErrLockBusy) {
			fmt.Fprintf(errw, "away run: %s is busy, another run in this folder is active (pid %s)\n", pathutil.ToReport(j.Dir), holderPID(dir, lockName))
			return ExitRejected
		}
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = lk.Release() }()

	ver := cfg.Version
	if ver == "" {
		ver = VersionFallback
	}
	ran, after, err := tick.RunOne(ctx, tick.Options{
		Store: st,
		Log:   log.New(dir),
		Warn: func(msg string) {
			// One warning per run-log failure; the same note is in away.log.
			fmt.Fprintf(errw, "away run: warning: %s\n", msg)
		},
		Away: ver,
	}, j.ID)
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
