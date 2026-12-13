// away run <id>: run one job now, without waiting for the idle and power
// gates, since the user asked for it.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"away/internal/args"
	"away/internal/log"
	"away/internal/store"
	"away/internal/tick"
)

func runRun(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("run", withHelp(args.Spec{}), argv, "away run <id>", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) != 1 || len(res.Opts) > 0 {
		fmt.Fprintln(errw, "usage: away run <id>")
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
	// Same lock as tick-all: one run at a time.
	guard := &store.Store{Dir: dir, LockTimeout: 100 * time.Millisecond}
	lk, err := guard.AcquireLock("tick")
	if err != nil {
		if errors.Is(err, store.ErrLockBusy) {
			fmt.Fprintf(errw, "away run: busy, tick-all or another run is active (pid %s)\n", holderPID(dir))
			return ExitRejected
		}
		fmt.Fprintf(errw, "away run: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = lk.Release() }()

	ran, after, err := tick.RunOne(ctx, tick.Options{Store: st, Log: log.New(dir)}, j.ID)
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
