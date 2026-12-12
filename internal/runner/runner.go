// Package runner executes one run of a job (probe with DRY=1 or the real
// run) in the job directory (away-spec.md §5, §9; decision D1). The core is
// OS-agnostic (D30): the process-tree kill lives behind the treeKiller
// interface, implemented with taskkill /T /F on Windows and process-group
// kill elsewhere.
//
// Every run captures combined stdout+stderr, applies the per-run cap
// (0 = no cap), and parses the status line
//
//	remaining work = yes|no [count=N]
//
// from the output. The last matching line wins. A killed run prints no
// status line of its own; whatever output existed before the kill is still
// parsed but the caller treats killed runs as stall-neutral (D1).
package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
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
// shutdown (D22: ignore ErrWaitDelay when we killed it).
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
	// ExitCode is the make exit code (-1 if the process was killed or never
	// produced a wait status).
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
	// Combined capture: os/exec copies both streams into one buffer on its
	// own goroutines, which WaitDelay bounds even when a hung grandchild
	// keeps the pipe open (D22).
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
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
		return RunResult{}, fmt.Errorf("%w: %v", ErrIncomplete, err)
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

	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			res.ExitCode = ee.ExitCode()
		}
		// A killed run surfaces as "signal: killed"/taskkill's exit code or
		// ErrWaitDelay; neither is an error when away did the killing (D22).
		if !res.Killed && !errors.Is(waitErr, exec.ErrWaitDelay) &&
			ctx.Err() == nil && capped && runCtx.Err() != nil {
			// Deadline raced Wait: mark the kill the watcher may have missed.
			res.Killed = true
			res.KilledBy = KilledByCap
		}
		if !res.Killed && res.ExitCode < 0 && !errors.Is(waitErr, exec.ErrWaitDelay) {
			return res, waitErr
		}
	} else {
		res.ExitCode = 0
	}

	// Parse and tail from the captured output after Wait: with Stdout/Stderr
	// writers, Wait guarantees the copy is complete.
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\r\n"), "\n") {
		noteLine(&res, strings.TrimRight(line, "\r"))
	}
	res.Tail = tailLines(buf.String(), 10)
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

// noteLine applies the D1 status-line rule: every matching line is a
// candidate, the last one wins.
func noteLine(res *RunResult, line string) {
	m := statusLineRe.FindStringSubmatch(line)
	if m == nil {
		return
	}
	res.Remaining = strings.ToLower(m[1])
	res.Count = nil
	if m[2] != "" {
		if n, err := strconv.Atoi(m[2]); err == nil {
			res.Count = &n
		}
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
