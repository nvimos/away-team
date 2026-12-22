// Package runner executes one run of a job (probe with DRY=1 or the real
// run) in the job directory (away-spec.md §5, §9; decision D1). The core is
// OS-agnostic (D30): the process-tree kill lives behind the treeKiller
// interface. On Windows the primary is a Job Object
// (KILL_ON_JOB_CLOSE, TerminateJobObject; TASK-317) with a
// creation-time-verified taskkill /T /F fallback; elsewhere a verified
// process-group kill (see killer_windows.go).
//
// Every run captures combined stdout+stderr into a bounded sink (the
// last 64 KiB are retained, §11; the status line is tracked as the stream
// arrives), applies the per-run cap (0 = no cap), and parses the status line
//
//	remaining work = yes|no [count=N]
//
// from the output. The last matching line wins. A killed run prints no
// status line of its own; whatever output existed before the kill is still
// parsed but the caller treats killed runs as stall-neutral (D1).
package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"away/internal/power"
	"away/internal/terminate"
	"away/internal/toolpaths"
	"away/internal/usage"
)

// awakener holds the stay-awake state for one run (away-spec.md section 7.4,
// D6). Production holds ES_CONTINUOUS|ES_SYSTEM_REQUIRED through
// internal/power on the run's locked OS thread; tests inject a recorder via
// Options.stayAwake so the default suite never makes a real power call.
type awakener interface {
	Hold() error
	Release() error
}

type powerAwakener struct{}

func (powerAwakener) Hold() error    { return power.HoldStayAwake() }
func (powerAwakener) Release() error { return power.ReleaseStayAwake() }

// defaultAwakener is the production stay-awake seam (TASK-377). The runner
// tests replace it in TestMain with a no-op so no default test touches the
// real power state.
var defaultAwakener awakener = powerAwakener{}

// KilledBy values, matching the job record's killed_by vocabulary
// (away-spec.md §5). The runner only ever produces "cap" and "cancel";
// battery/activity kills are stop conditions owned by the supervisor.
const (
	KilledByCap    = "cap"
	KilledByCancel = "cancel"
	// KilledByAbort is the supervisor's label for a deliberate stop
	// (terminate/stop/Ctrl-C); the runner itself only ever produces
	// cap/cancel, and the tick loop relabels an abort-cause cancel
	// to this value. An aborted run never fails its job.
	KilledByAbort = "abort"
)

// WaitDelay bounds how long exec.Cmd.Wait waits for output pipes to drain
// after the process exits, so a hung grandchild holding a pipe cannot block
// shutdown (D22). When it expires Wait returns exec.ErrWaitDelay; Run
// preserves the leader's true exit code from ProcessState in that case
// instead of losing it or reporting the run as a generic failure.
const WaitDelay = 2 * time.Second

// Options describe one run.
type Options struct {
	// Dir is the job directory; make runs with it as the working directory.
	Dir string
	// MakeBin is the make binary; empty means "make" resolved from PATH.
	MakeBin string
	// Target is the make target to run.
	Target string
	// Vars are normalized VAR=value arguments, appended after the target.
	Vars []string
	// Probe appends DRY=1 (away-spec.md §4.4); the real run omits it (§5).
	Probe bool
	// Cap is the per-run cap; zero means no cap (away-spec.md §5).
	Cap time.Duration
	// Env, when non-nil, replaces the environment; MAKEFLAGS, MFLAGS and
	// MAKELEVEL are stripped either way (D7). When nil, os.Environ() is used.
	Env []string
	// Sink, when non-nil, receives the combined output in addition to the
	// bounded capture: the run-log writer streams the raw bytes to disk
	// (run-logs proposal). A Sink write failure is the sink's business —
	// the runlog writer never returns one — and never fails the run.
	Sink io.Writer
	// ToolConfig is the tier-1 config search lists (TASK-333 file
	// contents, keyed by tool), consulted ahead of PATH when the
	// default make is resolved and when the config-resolved sh
	// directory is put first on the child's PATH. Nil = no tier 1.
	ToolConfig map[string][]string
	// PreKillFlush, when non-nil, is called by the kill watcher
	// before it kills the tree (TASK-317): on a stop signal it
	// flushes the run-log buffer (owned by the caller, passed in
	// through the sink) so output produced before the abort reaches
	// the log. It must be safe for concurrent use with Sink writes.
	PreKillFlush func()

	// stayAwake overrides the stay-awake seam for tests (TASK-377); nil
	// uses defaultAwakener.
	stayAwake awakener
}

// RunResult reports the outcome of one run.
type RunResult struct {
	// ExitCode is the make exit code (-1 when no wait status was produced
	// or the process died by signal, which is how a killed run reports on
	// unix; windows killed runs report taskkill's exit code 1).
	ExitCode int
	// Killed reports whether away killed the process tree.
	Killed bool
	// KilledBy is one of the KilledBy* values when Killed is true.
	KilledBy string
	// Aborted is the deliberate-stop cause ("terminate", "stop",
	// "ctrl-c", ...) when the caller's context carried an abort
	// cause at kill/return time; "" otherwise.
	Aborted string
	// FlushAbandoned reports that the pre-kill run-log flush exceeded the
	// 33 s graceful budget (TASK-317). The tick loop then finishes the
	// log through a fresh handle instead of taking the writer mutex.
	FlushAbandoned bool
	// Remaining is "yes" or "no" from the last status line, "unknown" when
	// no line matched.
	Remaining string
	// Count is the parsed count from the last status line, nil when absent.
	Count *int
	// Usage sums the "agent usage:" lines (TASK-386), nil when there are none.
	Usage *usage.Usage
	// Tail holds the last 10 output lines (combined stdout+stderr).
	Tail []string
	// Duration is the wall-clock time of the run.
	Duration time.Duration
}

// statusLineRe matches the D1 status line (away-spec.md §4.4): case-
// insensitive, whole line, optional count. Accepts the bare "count=N",
// ", count=N" and "[count=N]" suffixes (§5.1 canonical pattern), with
// optional spaces around "count =" and the brackets/comma. Group 1 is
// yes|no, group 2 is the count digits (empty when absent).
var statusLineRe = regexp.MustCompile(`(?i)^\s*remaining work\s*=\s*(yes|no)\s*(?:,?\s*\[?\s*count\s*=\s*(\d+)\s*\]?)?\s*$`)

// ErrIncomplete is returned when make could not be started (missing binary,
// unreadable directory). A completed run — including a nonzero exit or a
// confirmed cap/cancel kill — returns a RunResult and a nil error.
var ErrIncomplete = errors.New("runner: run did not start")

// ErrKillFailed is returned (with the parsed RunResult populated) when
// away attempted a cap/cancel kill but could not confirm it: the
// verified tree killer failed, and only a direct leader kill was
// attempted to unblock Wait. Killed and KilledBy stay false/empty — a
// kill is recorded only on confirmed killer success and is never
// inferred from deadlines, exit codes or wait errors (spec §9, F4).
var ErrKillFailed = errors.New("runner: kill attempted but not confirmed")

// Verified-kill failure classification from the platform killers.
var (
	// errProcessGone means the process exited on its own between the
	// kill decision and verification: a normal completion, not a kill.
	errProcessGone = errors.New("runner: process already gone")
	// errIdentityMismatch means the PID no longer resolves to the
	// captured process (D22 PID reuse): the kill was refused.
	errIdentityMismatch = errors.New("runner: process identity mismatch (refusing to kill)")
	// errAbortNoJob means an abort fired with no Job Object assigned:
	// the taskkill fallback was deliberately not waited out and only
	// the leader was direct-killed (TASK-317).
	errAbortNoJob = errors.New("runner: abort kill without a job object (taskkill fallback not waited out)")
)

// killOutcome is the one message the kill watcher sends back. It is the
// only channel by which a kill reaches the result: the watcher never
// writes the shared RunResult, so there is nothing to race with (F1).
type killOutcome struct {
	attempted bool
	killed    bool
	by        string
	err       error
}

// Run executes make in the job directory and returns the parsed outcome.
func Run(ctx context.Context, opts Options) (RunResult, error) {
	// Stay-awake (TASK-377, away-spec.md section 7.4, D6): hold
	// ES_CONTINUOUS|ES_SYSTEM_REQUIRED for the whole run. SetThreadExecutionState
	// is per-thread, so the goroutine is pinned to one OS thread and the
	// deferred release runs before UnlockOSThread. Deferred release covers
	// every exit path: normal completion, cap/cancel/abort kills, and a
	// failed start.
	aw := opts.stayAwake
	if aw == nil {
		aw = defaultAwakener
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if aw != nil {
		if err := aw.Hold(); err == nil {
			defer func() { _ = aw.Release() }()
		}
	}

	bin := opts.MakeBin
	if bin == "" {
		// Default make: resolved against the environment the child
		// runs with (config tier lands with TASK-333), so a make that
		// only lives in a known location is found too (TASK-332). No
		// hit anywhere keeps the bare name, and the start failure
		// reports as before.
		if p := toolpaths.Lookup("make", opts.ToolConfig, opts.Env); p != "" {
			bin = p
		} else {
			bin = "make"
		}
	}
	args := []string{opts.Target}
	args = append(args, opts.Vars...)
	if opts.Probe {
		args = append(args, "DRY=1")
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = opts.Dir
	cmd.Env = scrubEnv(opts.Env, opts.ToolConfig)
	cmd.Stdin = nil // no real input injection: make reads nothing from away
	// Combined capture into a bounded sink: os/exec copies both streams
	// on its own goroutines, which WaitDelay bounds even when a hung
	// grandchild keeps the pipe open (D22); the sink retains only the
	// last maxCapturedBytes (F7).
	capture := newBoundedCapture()
	// One writer value for both streams keeps the single combined pipe
	// (os/exec compares the two fields); io.MultiWriter returns a
	// pointer, so the fan-out to the sink preserves that.
	stream := io.Writer(capture)
	if opts.Sink != nil {
		stream = io.MultiWriter(capture, opts.Sink)
	}
	cmd.Stdout = stream
	cmd.Stderr = stream
	setSysProcAttr(cmd)
	// Job Object (Windows): created before Start so the child can be
	// started suspended, assigned, then resumed (see killer_windows.go).
	js := prepareJobObject(cmd)
	cmd.WaitDelay = WaitDelay

	res := RunResult{ExitCode: -1, Remaining: "unknown"}
	start := time.Now()

	// The kill watcher is always armed: it fires on the per-run cap
	// deadline and on caller cancellation alike. runCtx always carries
	// a cancel func, and the watcher is provably stopped before Run
	// returns, so it leaks neither goroutines per job in a long-lived
	// tick nor a kill after completion (F1).
	runCtx := ctx
	var cancel context.CancelFunc
	if opts.Cap > 0 {
		runCtx, cancel = context.WithTimeout(ctx, opts.Cap)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	if err := cmd.Start(); err != nil {
		closeJobObject(js)
		// Keep the documented -1/unknown shape: a zero RunResult would
		// look like a completed exit-0 run to a caller that ignores err.
		return RunResult{ExitCode: -1, Remaining: "unknown"}, fmt.Errorf("%w: %v", ErrIncomplete, err)
	}

	// Capture the child's identity (PID + creation time, D22) before
	// arming the watcher and share it read-only: the watcher must never
	// fire a bare-PID kill.
	identity, identityOK := captureIdentity(cmd.Process.Pid)
	// Assign the (possibly suspended) child to its Job Object and
	// resume it; on failure the child runs unassigned under the
	// taskkill fallback. The killer for this run is chosen here so
	// the watcher never re-reads shared state.
	_ = finishJobStart(&js, cmd.Process.Pid)
	killer := killerForRun(js)

	// Kill watcher lifecycle (F1): it exits without firing when the
	// process completes (processDone), and Run waits for it to exit on
	// every path, so no kill can fire after Run returns. A kill already
	// in flight when Wait returns is bounded by the killer's own
	// context (taskkill's 10s), which makes that wait finite. The
	// watcher reports through killCh only — it never writes res.
	processDone := make(chan struct{})
	killCh := make(chan killOutcome, 1)
	watchDone := make(chan struct{})
	var flushAbandoned bool // watcher writes, Run reads only after <-watchDone
	go func() {
		defer close(watchDone)
		select {
		case <-processDone:
			return // completed normally: never kill
		case <-runCtx.Done():
		}
		// Both may be ready when the deadline lands as the process
		// exits: re-check before firing.
		select {
		case <-processDone:
			return
		default:
		}
		// Classify cap vs cancel from one snapshot of the parent
		// context at fire time (F4). If the parent has not been
		// cancelled, this wake-up came from the per-run cap deadline.
		// The reason is captured once here and never re-read, so main
		// and watcher cannot disagree about it.
		by := KilledByCancel
		if ctx.Err() == nil {
			by = KilledByCap
		}
		// Deliberate-stop snapshot (one read, like `by`): on an abort
		// the pre-kill flush runs first, then the Job Object kill —
		// the slow taskkill fallback is not waited out (TASK-317).
		abort := terminate.IsAbortCause(context.Cause(ctx))
		if opts.PreKillFlush != nil {
			// Bounded by the one graceful deadline (OP D56, 33 s):
			// the flush is the graceful step before the tree kill,
			// and a flush wedged on a stuck disk must not delay the
			// kill past the budget.
			done := make(chan struct{})
			go func() {
				opts.PreKillFlush()
				close(done)
			}()
			timer := time.NewTimer(terminate.GracefulDeadline)
			select {
			case <-done:
				timer.Stop()
			case <-timer.C:
				// The flush goroutine may still hold the run-log
				// writer's mutex. Report it so the tick loop can
				// finish the log through a fresh handle and exit
				// within the budget instead of blocking on that
				// mutex (D56).
				flushAbandoned = true
			}
		}
		// directKill is the last-resort leader kill (the
		// exec.CommandContext pattern): it only unblocks Wait when the
		// verified tree kill could not run or failed. It re-checks
		// completion immediately before firing and reports false when
		// the process already finished on its own. Closing the Job
		// Object handle (when one is assigned) kills the whole tree via
		// KILL_ON_JOB_CLOSE, which is more reliable than a bare
		// TerminateProcess on the leader and prevents cmd.Wait from
		// hanging on a survivor that holds the output pipe.
		directKill := func() bool {
			select {
			case <-processDone:
				return false
			default:
			}
			// TerminateProcess first so the leader's exit code is the
			// conventional 1 (nonzero) rather than relying on the
			// job-close path's status; then close the job handle to
			// reap any survivors.
			_ = cmd.Process.Kill()
			closeJobOnDirectKill(&js)
			return true
		}
		if !identityOK {
			// No verified identity: never fire a tree kill at a bare
			// PID. The direct-child kill only unblocks Wait; the
			// outcome reports the kill as unconfirmed.
			if directKill() {
				killCh <- killOutcome{attempted: true, by: by, err: errIdentityMismatch}
			}
			return
		}
		if abort && !primaryKillerReady(js) {
			// Abort path without a Job Object: do not wait out the
			// 10 s taskkill fallback. The direct leader kill unblocks
			// Wait; the outcome is unconfirmed (the tick loop treats
			// ErrKillFailed on the abort path as non-fatal).
			if directKill() {
				killCh <- killOutcome{attempted: true, by: by, err: errAbortNoJob}
			}
			return
		}
		switch err := killer.Kill(identity); {
		case err == nil:
			// Ensure the leader actually exits: a killer that
			// reports success (including a fake in tests) may not
			// have terminated the process, and cmd.Wait would
			// otherwise block on a survivor. directKill is a no-op
			// once the process has already exited.
			directKill()
			killCh <- killOutcome{attempted: true, killed: true, by: by}
		case errors.Is(err, errProcessGone):
			// Exited on its own between wake-up and verification:
			// a normal completion, not a kill. Record nothing.
		default:
			// Killer failed (taskkill error/timeout, identity
			// mismatch, unsupported platform): unblock Wait with the
			// direct-child kill and report the failure. Never
			// fabricate a killed_by.
			if directKill() {
				killCh <- killOutcome{attempted: true, by: by, err: err}
			}
		}
	}()

	waitErr := cmd.Wait()
	close(processDone)
	// Provably stopped before return: no leaked watcher on normal
	// completion (capped or not), and no stale-PID kill can be fired
	// by a later cancel of a long-lived session context.
	<-watchDone
	// Closing the job handle kills any members still in it
	// (KILL_ON_JOB_CLOSE): on a normal finish that reaps a
	// grandchild the leader left behind; on a kill it is a no-op.
	closeJobObject(js)
	var ko killOutcome
	haveKO := false
	select {
	case ko = <-killCh:
		haveKO = true
	default:
	}
	if haveKO && ko.killed {
		res.Killed = true
		res.KilledBy = ko.by
	}
	res.Aborted = terminate.AbortCauseString(ctx)
	res.FlushAbandoned = flushAbandoned
	res.Duration = time.Since(start)

	// The true exit code comes from ProcessState whenever the leader was
	// reaped — including the ErrWaitDelay case (the leader exited but a
	// surviving grandchild held the output pipe past WaitDelay), where
	// Wait returns no *exec.ExitError and the old code lost the code
	// behind the initial -1 (F6).
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	} else if waitErr == nil {
		res.ExitCode = 0
	}
	// No fabricated kills (F4): if the watcher did not confirm a kill
	// above, Killed stays false even when the cap deadline expired and
	// Wait returned an error — a make that exits 2 on its own at the
	// deadline instant is a real failure, not a cap-kill.

	// Status and tail are always parsed, on every completed path
	// (including ErrWaitDelay), so a partial result is never discarded
	// by an early return. The capture tracked the status line as lines
	// completed; snapshot also considers an unterminated final line.
	output, rem, cnt, hasStatus := capture.snapshot()
	if hasStatus {
		res.Remaining = rem
		res.Count = cnt
	}
	res.Usage = capture.used()
	res.Tail = tailLines(output, 10)

	if haveKO && ko.attempted && !ko.killed && ko.err != nil {
		// Attempted but unconfirmed kill: a distinct infra error with
		// the parsed result attached, and KilledBy left empty (§9).
		return res, fmt.Errorf("%w: %v", ErrKillFailed, ko.err)
	}

	// Only a wait that produced no status at all (and is not the
	// ErrWaitDelay reap above) is an error; completed runs — nonzero
	// exit, kill, ErrWaitDelay — return the result with a nil error.
	if waitErr != nil && cmd.ProcessState == nil && !errors.Is(waitErr, exec.ErrWaitDelay) {
		return res, waitErr
	}
	return res, nil
}

// tailLines returns the last n non-ragged lines of s, with \r trimmed.
func tailLines(s string, n int) []string {
	s = strings.TrimRight(s, "\r\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, "\r")
	}
	return lines
}

// captureIdentity reads the new child's creation-time identity,
// retrying briefly: a just-started process can transiently refuse the
// platform query on some systems. Failure means the identity is
// unavailable and the watcher must refuse any tree kill (see Run).
func captureIdentity(pid int) (procIdentity, bool) {
	for range 5 {
		if id, err := captureProcIdentity(pid); err == nil {
			return id, true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return procIdentity{}, false
}

// scrubEnv strips the make variables away must not leak into a run (D7) and
// appends extra entries last so they win. toolConfig is the tier-1
// config lists (TASK-333), consulted by withPOSIXShell.
func scrubEnv(env []string, toolConfig map[string][]string) []string {
	if env == nil {
		env = os.Environ()
	}
	stripped := make([]string, 0, len(env))
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(name) {
		case "MAKEFLAGS", "MFLAGS", "MAKELEVEL":
			continue
		}
		stripped = append(stripped, e)
	}
	if runtime.GOOS == "windows" {
		// A Windows child without SystemRoot/SystemDrive hangs at startup.
		stripped = ensureEnv(stripped, "SystemRoot")
		stripped = ensureEnv(stripped, "SystemDrive")
		stripped = withPOSIXShell(stripped, toolConfig)
	}
	return stripped
}

// ensureEnv copies name from the current environment when env lacks it.
func ensureEnv(env []string, name string) []string {
	prefix := name + "="
	for _, e := range env {
		if strings.HasPrefix(strings.ToLower(e), strings.ToLower(prefix)) {
			return env
		}
	}
	if v := os.Getenv(name); v != "" {
		return append(env, prefix+v)
	}
	return env
}

// SortedVars renders a job's variables as normalized VAR=value arguments in
// sorted order (away-spec.md §4.1).
func SortedVars(vars map[string]string) []string {
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names))
	for _, k := range names {
		out = append(out, k+"="+vars[k])
	}
	return out
}
