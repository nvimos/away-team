// terminate / stop (TASK-317, OP rulings D56): graceful cross-process
// stop over the internal/terminate registry.
//
//   - `away terminate` (never an id): signals every other live away
//     process for this state directory, prints `signaled: <n>` on
//     stderr (plus one `still running: <pid>` line per process still
//     alive after the bounded wait), and exits 0 even for n=0. It
//     force-kills nothing, changes no job, and never disables the
//     scheduled task (make install does that itself, briefly).
//   - `away stop <id>`: the per-job counterpart — requires a job id
//     and signals only the away process running that job (a
//     supervisor while it runs the job, or that job's background /
//     --wait run).
//
// Long-running commands (tick-all, run --wait / background child)
// register with the stop watcher before their tick/folder lock via
// startStopWatcher; the named event (or SIGTERM on Unix) plus console
// Ctrl-C/Ctrl-Break then cancel one cause-carrying context, and the
// exit code splits 130 (console Ctrl-C) / 143 (named-event abort).
package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"away/internal/args"
	"away/internal/terminate"
)

// signalWaitTimeout bounds the terminate/stop exit wait (30 s, review
// reconciliation). A var so tests can shrink it; production uses the
// terminate package default.
var signalWaitTimeout = terminate.DefaultWaitTimeout

// signalPollInterval is the exit-wait poll cadence seam for tests.
var signalPollInterval = 100 * time.Millisecond

func runTerminate(cfg Config, out, errw io.Writer, argv []string) int {
	if code := noArgsCmd("terminate", argv, "away terminate", out, errw); code != -1 {
		return code
	}
	return signalProcesses(cfg, errw, "", "terminate")
}

func runStop(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("stop", withHelp(args.Spec{}), argv, "away stop <id>|.", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) != 1 || len(res.Opts) > 0 {
		fmt.Fprintln(errw, "usage: away stop <id>|.")
		return ExitUsage
	}
	if res.Args[0] == "." {
		// Every job of the current folder; exit 1 if any signal fails.
		ids, code := dotJobIDs(cfg, "stop", errw)
		if code != -1 {
			return code
		}
		code = ExitOK
		for _, id := range ids {
			if c := signalProcesses(cfg, errw, id, "stop"); c != ExitOK {
				code = c
			}
		}
		return code
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away stop: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, res.Args[0])
	if err != nil {
		fmt.Fprintf(errw, "away stop: %v\n", err)
		return ExitRejected
	}
	return signalProcesses(cfg, errw, j.ID, "stop")
}

func signalProcesses(cfg Config, errw io.Writer, jobID, cause string) int {
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	res, err := terminate.Signal(dir, terminate.SignalOptions{
		JobID:        jobID,
		Cause:        cause,
		WaitTimeout:  signalWaitTimeout,
		PollInterval: signalPollInterval,
	})
	if err != nil {
		fmt.Fprintf(errw, "away %s: %v\n", causeCmdName(cause), err)
		return ExitRejected
	}
	fmt.Fprintf(errw, "signaled: %d\n", res.Signaled)
	for _, pid := range res.StillRunning {
		fmt.Fprintf(errw, "still running: %d\n", pid)
	}
	return ExitOK
}

func causeCmdName(cause string) string {
	if cause == "stop" {
		return "stop"
	}
	return "terminate"
}

// startStopWatcher registers this process in <dir>/procs (event
// first, then the registry file) and returns a context cancelled with
// a cause by the named event, a console signal, or the parent. The
// caller must run the returned cleanup on exit (it stops the watcher
// goroutines before the registration is closed by the deferred
// order in the caller: cleanup first via defer stacking — callers
// defer cleanupStop() right after this call and pass reg to
// OnRunJob; reg.Close happens inside cleanup).
func startStopWatcher(ctx context.Context, errw io.Writer, dir, command string) (context.Context, func(), *terminate.Registration) {
	reg, rerr := terminate.Register(dir, command)
	if rerr != nil {
		fmt.Fprintf(errw, "away: warning: cannot register stop watcher: %v\n", rerr)
		wctx, cleanup := terminate.Watch(ctx, nil)
		return wctx, cleanup, nil
	}
	wctx, cleanupWatch := terminate.Watch(ctx, reg)
	cleanup := func() {
		cleanupWatch()
		reg.Close()
	}
	return wctx, cleanup, reg
}

// abortExitCode maps a stop-watcher context to its exit code:
// 143 for the terminate/stop named-event abort path (including an
// idle supervisor signaled with no job running), 130 for console
// Ctrl-C, -1 when the context was not aborted.
func abortExitCode(ctx context.Context) int {
	switch terminate.AbortCauseString(ctx) {
	case "terminate", "stop", "sigterm":
		return ExitAborted
	case "ctrl-c":
		return ExitSignal
	}
	return -1
}
