// cancel (direct, by dir+target, and interactive -i), resume, prune and
// logs (away-spec.md sections 3 and 3.2).
package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"away/internal/args"
	"away/internal/dur"
	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/runlogs"
	"away/internal/store"
)

// interactiveDefaultTimeout is the default `cancel -i` prompt timeout
// (section 3.2).
const interactiveDefaultTimeout = 180 * time.Second

// cancellableStates are the jobs `cancel -i` lists (section 3.2).
var cancellableStates = map[job.State]bool{
	job.StateActive: true, job.StateStalled: true, job.StateFailed: true,
}

const cancelUsage = "away cancel <id> | away cancel <dir> <target> | away cancel -i [-t <duration>]"

func runCancel(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("cancel", withHelp(args.Spec{
		Shorts: map[byte]args.Arity{
			'i': args.NoArg,
			't': args.RequiredArg,
		},
	}), argv, cancelUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	interactive := res.Bool("i")
	var timeout time.Duration
	if v, ok := res.Value("t"); ok {
		d, err := dur.Parse(v)
		if err != nil || d.IsZero() {
			fmt.Fprintf(errw, "away cancel: invalid -t duration %q\n", v)
			return ExitUsage
		}
		timeout = d.Std()
	}
	rest := res.Args
	if interactive {
		if len(rest) != 0 {
			fmt.Fprintln(errw, "usage: away cancel -i [-t <duration>] (no id with -i)")
			return ExitUsage
		}
		return cancelInteractive(ctx, cfg, out, errw, timeout)
	}
	switch len(rest) {
	case 1:
		return cancelByID(cfg, out, errw, rest[0])
	case 2:
		return cancelByDirTarget(cfg, out, errw, rest[0], rest[1])
	default:
		fmt.Fprintln(errw, "usage: away cancel <id> | away cancel <dir> <target> | away cancel -i [-t <duration>]")
		return ExitUsage
	}
}

// cancelJob flips one stored job to cancelled under the jobs lock.
func cancelJob(st *store.Store, id string, by string) (job.Job, error) {
	var cancelled job.Job
	err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID != id {
				continue
			}
			switch cur[i].State {
			case job.StateDone, job.StateCancelled, job.StateRejected:
				// Genuinely finished; `failed` and `stalled` stay
				// cancellable (section 3.2 lists failed as cancellable).
				return nil, fmt.Errorf("job %s is already %s", id, cur[i].State)
			}
			cur[i].State = job.StateCancelled
			cur[i].KilledBy = by
			cur[i].RunningSince = nil
			cur[i].RunPID = 0
			store.ApplyState(&cur[i], time.Now().UTC())
			cancelled = cur[i]
			return cur, nil
		}
		return nil, fmt.Errorf("no job with id %s", id)
	})
	return cancelled, err
}

func cancelByID(cfg Config, out, errw io.Writer, id string) int {
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, id)
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	if _, err := cancelJob(st, j.ID, "cancel"); err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintf(out, "cancelled %s\n", j.ID)
	return ExitOK
}

func cancelByDirTarget(cfg Config, out, errw io.Writer, dir, target string) int {
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	jobs, err := st.Load()
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	fold, err := resolveFoldDir(dir)
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitUsage
	}
	for _, j := range jobs {
		if pathutil.Fold(j.Dir) == fold && j.Target == target {
			return cancelByID(cfg, out, errw, j.ID)
		}
	}
	fmt.Fprintf(errw, "away cancel: no job for dir %s target %s\n", pathutil.ToReport(dir), target)
	return ExitRejected
}

// resolveFoldDir normalizes a user-supplied dir (relative resolves against
// the working directory, like add) to its folded comparison form.
func resolveFoldDir(dir string) (string, error) {
	n, err := pathutil.Normalize(dir)
	if err == nil {
		return pathutil.Fold(n), nil
	}
	cwd, cerr := os.Getwd()
	if cerr != nil {
		return "", err
	}
	n, err = pathutil.Normalize(filepath.Join(cwd, dir))
	if err != nil {
		return "", err
	}
	return pathutil.Fold(n), nil
}

func cancelInteractive(ctx context.Context, cfg Config, out, errw io.Writer, timeout time.Duration) int {
	if interrupted(ctx) {
		fmt.Fprintln(errw, "away cancel -i: interrupted")
		return ExitSignal
	}
	if timeout == 0 {
		timeout = interactiveDefaultTimeout
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	jobs, err := st.Load()
	if err != nil {
		fmt.Fprintf(errw, "away cancel: %v\n", err)
		return ExitRejected
	}
	var list []job.Job
	for _, j := range jobs {
		if cancellableStates[j.State] {
			list = append(list, j)
		}
	}
	if len(list) == 0 {
		fmt.Fprintln(out, "no cancellable jobs")
		return ExitOK
	}
	for i, j := range list {
		fmt.Fprintf(out, "%2d) %-8s %-40s %s\n", i+1, j.State, pathutil.ToReport(j.Dir), j.Target)
	}
	fmt.Fprintf(out, "cancel which? (e.g. 1-4, 2,3 10-20; timeout %s) ", dur.Duration{Seconds: int64(timeout / time.Second)}.String())

	if !stdinIsTTY(cfg.Stdin) {
		// Section 3.2: non-TTY stdin exits immediately with an error.
		fmt.Fprintln(errw, "away cancel -i: stdin is not a terminal (interactive selection needs a TTY)")
		return ExitTimeout
	}

	line, err := readLineWithTimeout(ctx, cfg.Stdin, timeout)
	if err != nil {
		if interrupted(ctx) {
			fmt.Fprintln(errw, "away cancel -i: interrupted")
			return ExitSignal
		}
		fmt.Fprintf(errw, "away cancel -i: %v\n", err)
		return ExitTimeout
	}
	return applyParsedSelection(st, list, line, out, errw)
}

// applyParsedSelection cancels the listed jobs selected by the parsed
// selection line. The whole selection is validated before anything is
// cancelled: an out-of-range line cancels NOTHING. Once validated, a
// per-job failure (e.g. a concurrent state change) does not stop the
// others (exit 1 if any).
func applyParsedSelection(st *store.Store, list []job.Job, line string, out, errw io.Writer) int {
	nums, err := ParseSelection(line)
	if err != nil {
		fmt.Fprintf(errw, "away cancel -i: %v\n", err)
		return ExitUsage
	}
	for _, n := range nums {
		if n < 1 || n > len(list) {
			fmt.Fprintf(errw, "away cancel -i: no such line %d\n", n)
			return ExitRejected
		}
	}
	failed := 0
	for _, n := range nums {
		j := list[n-1]
		if _, err := cancelJob(st, j.ID, "cancel"); err != nil {
			fmt.Fprintf(errw, "away cancel -i: %v\n", err)
			failed++
			continue
		}
		fmt.Fprintf(out, "cancelled %s\n", j.ID)
	}
	if failed > 0 {
		return ExitRejected
	}
	return ExitOK
}

// stdinIsTTY is the TTY gate for `cancel -i`, as a var so tests can
// drive the interactive flow over a real pipe (CI hosts have no TTY).
// Production always uses isTTY.
var stdinIsTTY = isTTY

// isTTY reports whether r is an interactive terminal. A nil reader is
// treated as non-interactive.
func isTTY(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// readLineWithTimeout reads one line from r, giving up after timeout
// (section 3.2: the interactive prompt timeout).
func readLineWithTimeout(ctx context.Context, r io.Reader, timeout time.Duration) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(r).ReadString('\n')
		ch <- result{line, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.err != nil && res.line == "" {
			return "", fmt.Errorf("reading selection: %w", res.err)
		}
		return res.line, nil
	case <-timer.C:
		return "", errors.New("selection timed out")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func runResume(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("resume", withHelp(args.Spec{}), argv, "away resume <id>", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) != 1 || len(res.Opts) > 0 {
		fmt.Fprintln(errw, "usage: away resume <id>")
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away resume: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, res.Args[0])
	if err != nil {
		fmt.Fprintf(errw, "away resume: %v\n", err)
		return ExitRejected
	}
	if j.State == job.StateActive {
		fmt.Fprintf(out, "already active %s\n", j.ID)
		return ExitOK
	}
	err = st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				cur[i].State = job.StateActive
				cur[i].Reason = ""
				cur[i].KilledBy = ""
				cur[i].RunningSince = nil
				cur[i].RunPID = 0
				store.ApplyState(&cur[i], time.Now().UTC())
				return cur, nil
			}
		}
		return nil, fmt.Errorf("no job with id %s", j.ID)
	})
	if err != nil {
		fmt.Fprintf(errw, "away resume: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintf(out, "resumed %s\n", j.ID)
	return ExitOK
}

// pruneDefaultAge is the default --older-than (open question 7).
const pruneDefaultAge = 30 * 24 * time.Hour

func runPrune(cfg Config, out, errw io.Writer, argv []string) int {
	const usage = "away prune [--older-than <duration>] [--dry-run]"
	res := parseSub("prune", withHelp(args.Spec{
		Longs: map[string]args.Arity{
			"dry-run":    args.NoArg,
			"older-than": args.RequiredArg,
		},
	}), argv, usage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	age := dur.Duration{Seconds: int64(pruneDefaultAge / time.Second)}
	dryRun := res.Bool("dry-run")
	if v, ok := res.Value("older-than"); ok {
		d, err := dur.Parse(v)
		if err != nil || d.IsZero() {
			fmt.Fprintf(errw, "away prune: invalid --older-than %q (must be positive)\n", v)
			return ExitUsage
		}
		age = d
	}
	if len(res.Args) > 0 {
		fmt.Fprintln(errw, "usage: "+usage)
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away prune: %v\n", err)
		return ExitRejected
	}
	jobs, err := st.Load()
	if err != nil {
		fmt.Fprintf(errw, "away prune: %v\n", err)
		return ExitRejected
	}
	cutoff := time.Now().UTC().Add(-age.Std())
	var keep []job.Job
	var pruned []job.Job
	for _, j := range jobs {
		if !j.State.Terminal() {
			keep = append(keep, j)
			continue
		}
		anchor := j.Created
		if j.Finished != nil {
			anchor = *j.Finished
		}
		if anchor.Before(cutoff) {
			pruned = append(pruned, j)
			continue
		}
		keep = append(keep, j)
	}
	if len(pruned) == 0 {
		fmt.Fprintln(out, "nothing to prune")
		return ExitOK
	}
	for _, j := range pruned {
		fmt.Fprintf(out, "prune %s (%s, %s)\n", j.ID, j.State, pathutil.ToReport(j.Dir))
	}
	if dryRun {
		fmt.Fprintf(out, "dry run: %d job(s) would be pruned\n", len(pruned))
		return ExitOK
	}
	if err := st.Save(keep); err != nil {
		fmt.Fprintf(errw, "away prune: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintf(out, "pruned %d job(s)\n", len(pruned))
	return ExitOK
}

// keepRe is the only spelling of a --keep count: plain digits, no sign,
// no overflow (checked against int afterwards).
var keepRe = regexp.MustCompile(`^[0-9]+$`)

// footerLinePrefix starts the closing footer line of a complete run log
// (the format is frozen by internal/runlogs' golden test).
const footerLinePrefix = "# {"

func runLogs(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("logs", withHelp(args.Spec{
		Longs: map[string]args.Arity{"prune": args.NoArg, "keep": args.RequiredArg},
	}), argv, "away logs <id> | away logs --prune --keep N", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	prune := res.Bool("prune")
	keepStr, haveKeep := res.Value("keep")
	if prune != haveKeep {
		if prune {
			fmt.Fprintln(errw, "away logs: --prune requires --keep N")
		} else {
			fmt.Fprintln(errw, "away logs: --keep requires --prune")
		}
		return ExitUsage
	}
	keep := 0
	if haveKeep {
		if !keepRe.MatchString(keepStr) {
			fmt.Fprintf(errw, "away logs: --keep wants a plain non-negative number, got %q\n", keepStr)
			return ExitUsage
		}
		v, err := strconv.ParseInt(keepStr, 10, strconv.IntSize)
		if err != nil {
			fmt.Fprintf(errw, "away logs: --keep overflows: %q\n", keepStr)
			return ExitUsage
		}
		keep = int(v)
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	if prune {
		if len(res.Args) != 0 {
			fmt.Fprintln(errw, "away logs: an id cannot be combined with --prune")
			return ExitUsage
		}
		report, err := runlogs.Prune(dir, keep)
		for _, jp := range report {
			fmt.Fprintf(out, "pruned %d log(s) for %s\n", jp.Removed, jp.JobID)
			if jp.Skipped > 0 {
				fmt.Fprintf(errw, "away logs: skipped %d in-use log(s) for %s (a run may be active)\n", jp.Skipped, jp.JobID)
			}
		}
		if err != nil {
			fmt.Fprintf(errw, "away logs: %v\n", err)
			return ExitRejected
		}
		return ExitOK
	}
	if len(res.Args) != 1 {
		fmt.Fprintln(errw, "usage: away logs <id> | away logs --prune --keep N")
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, res.Args[0])
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	if j.LastRunLog == "" {
		printNoLog(cfg, out, j)
		return ExitOK
	}
	p, err := runlogs.Resolve(dir, j.LastRunLog)
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	f, err := os.Open(p)
	if os.IsNotExist(err) {
		fmt.Fprintf(out, "run log pruned or missing: %s\n", j.LastRunLog)
		return ExitOK
	}
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = f.Close() }()
	// Stream: the body is bounded only by the cap for legit files, and
	// the footer check must not be fooled by body text that contains
	// the footer marker — only the file's final line counts.
	last, cerr := streamLog(out, f)
	if cerr != nil {
		fmt.Fprintf(errw, "away logs: %v\n", cerr)
		return ExitRejected
	}
	if !hasFooterLine(last) {
		fmt.Fprintln(out, "\nno footer recorded: the run is still in progress, or its supervisor died")
	}
	return ExitOK
}

// printNoLog explains a job without a recorded log: it never ran, or it
// ran without one, and then what is known about that run. The scheduler is
// asked only here, so the normal path stays fast.
func printNoLog(cfg Config, out io.Writer, j job.Job) {
	if j.LastRun == nil {
		fmt.Fprintf(out, "no run log recorded for %s: it has not run yet\n", j.ID)
		return
	}
	outcome := string(j.State)
	if j.Reason != "" {
		outcome += ", " + j.Reason
	}
	fmt.Fprintf(out, "no run log recorded for %s: last run %s (%s) was by an away without run logs, or the log could not be written (see away.log)\n",
		j.ID, j.LastRun.Local().Format("2006-01-02 15:04:05"), outcome)
	s, err := scheduler(cfg)
	if err != nil {
		return
	}
	if _, err := s.Status(); err != nil {
		return
	}
	if line := otherExeLine(s); line != "" {
		fmt.Fprintln(out, line)
	}
}

// streamLog copies r to out and returns the file's final line (the
// footer line when the run completed).
func streamLog(out io.Writer, r io.Reader) (string, error) {
	buf := make([]byte, 32<<10)
	var last []byte // rolling tail of the file
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return "", werr
			}
			last = append(last, buf[:n]...)
			if len(last) > 8<<10 { // keep the tail; a footer is short
				last = append([]byte(nil), last[len(last)-(8<<10):]...)
			}
		}
		if rerr == io.EOF {
			s := strings.TrimRight(string(last), "\r\n")
			if i := strings.LastIndexByte(s, '\n'); i >= 0 {
				s = s[i+1:]
			}
			return s, nil
		}
		if rerr != nil {
			return "", rerr
		}
	}
}

// hasFooterLine reports whether last (the file's final line) is the
// closing footer record: "# " + a JSON object.
func hasFooterLine(last string) bool {
	line := strings.TrimRight(last, "\r\n \t")
	if !strings.HasPrefix(line, footerLinePrefix) {
		return false
	}
	return json.Valid([]byte(line[2:]))
}
