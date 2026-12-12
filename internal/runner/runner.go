// Package runner executes one run of a job (probe with DRY=1 or the real
// run) in the job directory (away-spec.md §5, §9; decision D1). The core is
// OS-agnostic (D30): the process-tree kill lives behind the treeKiller
// interface, implemented with taskkill /T /F on Windows and process-group
// kill elsewhere.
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
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// KilledBy values, matching the job record's killed_by vocabulary
// (away-spec.md §5). The runner only ever produces "cap" and "cancel";
// battery/activity kills are stop conditions owned by the supervisor.
const (
	KilledByCap    = "cap"
	KilledByCancel = "cancel"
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
	// Remaining is "yes" or "no" from the last status line, "unknown" when
	// no line matched.
	Remaining string
	// Count is the parsed count from the last status line, nil when absent.
	Count *int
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
// cap kill — returns a RunResult and a nil error.
var ErrIncomplete = errors.New("runner: run did not start")

// Run executes make in the job directory and returns the parsed outcome.
func Run(ctx context.Context, opts Options) (RunResult, error) {
	bin := opts.MakeBin
	if bin == "" {
		bin = "make"
	}
	args := []string{opts.Target}
	args = append(args, opts.Vars...)
	if opts.Probe {
		args = append(args, "DRY=1")
	}

	cmd := exec.Command(bin, args...)
	cmd.Dir = opts.Dir
	cmd.Env = scrubEnv(opts.Env)
	cmd.Stdin = nil // no real input injection: make reads nothing from away
	// Combined capture into a bounded sink: os/exec copies both streams
	// on its own goroutines, which WaitDelay bounds even when a hung
	// grandchild keeps the pipe open (D22); the sink retains only the
	// last maxCapturedBytes (F7).
	capture := newBoundedCapture()
	cmd.Stdout = capture
	cmd.Stderr = capture
	setSysProcAttr(cmd)
	cmd.WaitDelay = WaitDelay

	res := RunResult{ExitCode: -1, Remaining: "unknown"}
	start := time.Now()

	// The kill watcher is always armed: it fires on the per-run cap
	// deadline and on caller cancellation alike.
	runCtx := ctx
	var cancel context.CancelFunc
	capped := opts.Cap > 0
	if capped {
		runCtx, cancel = context.WithTimeout(ctx, opts.Cap)
		defer cancel()
	}

	if err := cmd.Start(); err != nil {
		// Keep the documented -1/unknown shape: a zero RunResult would
		// look like a completed exit-0 run to a caller that ignores err.
		return RunResult{ExitCode: -1, Remaining: "unknown"}, fmt.Errorf("%w: %v", ErrIncomplete, err)
	}

	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		<-runCtx.Done()
		if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			killTree(cmd, &res, KilledByCap)
		} else {
			killTree(cmd, &res, KilledByCancel)
		}
	}()

	waitErr := cmd.Wait()
	// Wait returns as soon as the process dies, possibly before the watcher
	// has finished recording the kill; when the context fired, give the
	// watcher a bounded window to record it.
	if runCtx.Err() != nil {
		select {
		case <-watchDone:
		case <-time.After(10 * time.Second):
		}
	}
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
	if waitErr != nil && !res.Killed && !errors.Is(waitErr, exec.ErrWaitDelay) &&
		ctx.Err() == nil && capped && runCtx.Err() != nil {
		// Deadline raced Wait: mark the kill the watcher may have missed.
		res.Killed = true
		res.KilledBy = KilledByCap
	}

	// Status and tail are always parsed, on every completed path
	// (including ErrWaitDelay), so a partial result is never discarded
	// by an early return. The capture tracked the status line as lines
	// completed; snapshot also considers an unterminated final line.
	output, rem, cnt, hasStatus := capture.snapshot()
	if hasStatus {
		res.Remaining = rem
		res.Count = cnt
	}
	res.Tail = tailLines(output, 10)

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

// killTree kills the whole process tree behind cmd and records the kill.
func killTree(cmd *exec.Cmd, res *RunResult, by string) {
	if cmd.Process == nil {
		return
	}
	if err := defaultKiller.Kill(cmd.Process.Pid); err == nil {
		res.Killed = true
		res.KilledBy = by
	}
}

// scrubEnv strips the make variables away must not leak into a run (D7) and
// appends extra entries last so they win.
func scrubEnv(env []string) []string {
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
