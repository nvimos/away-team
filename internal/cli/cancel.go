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
	"sort"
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

var cancelUsage = stackUsage(
	usageForm{head: "away cancel <id>"},
	usageForm{head: "away cancel <dir> <target>"},
	usageForm{head: "away cancel -i [-t <duration>]"},
)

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
		printUsage(errw, cancelUsage)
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
			// Cancel resets all six stop counters (TASK-317, D59):
			// a terminal cancelled record carries no abort history,
			// and a late abort persist must not re-add counts to it.
			cur[i].Aborts = 0
			cur[i].LastAbort = nil
			cur[i].LastAbortCause = ""
			cur[i].BatteryStops = 0
			cur[i].ActivityStops = 0
			cur[i].CapKills = 0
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
	res := parseSub("resume", withHelp(args.Spec{}), argv, "away resume <id>|.", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) != 1 || len(res.Opts) > 0 {
		fmt.Fprintln(errw, "usage: away resume <id>|.")
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away resume: %v\n", err)
		return ExitRejected
	}
	if res.Args[0] != "." {
		return resumeOne(st, res.Args[0], out, errw)
	}
	// "." resumes every job of the current folder; exit 1 if any fails.
	ids, code := dotJobIDs(cfg, "resume", errw)
	if code != -1 {
		return code
	}
	code = ExitOK
	for _, id := range ids {
		if c := resumeOne(st, id, out, errw); c != ExitOK {
			code = c
		}
	}
	return code
}

func resumeOne(st *store.Store, id string, out, errw io.Writer) int {
	j, err := findJob(st, id)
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
				cur[i].StallTicks = 0 // D61: resume resets stall ticks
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
		printUsage(errw, usage)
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

// logIndexRe matches an explicit -N log selection token: a dash
// followed by plain digits (-0 is the newest log, -1 the one before
// it, and so on). The whole token is one number, so -200 works.
var logIndexRe = regexp.MustCompile(`^-([0-9]+)$`)

// logIndex is the outcome of scanning argv for a -N selection.
type logIndex struct {
	present bool
	back    int    // digits after the dash; 0 = newest
	err     string // usage reason, "" when the scan is clean
}

// scanLogIndex removes explicit -N tokens (anywhere after the job
// id, before `--`) from argv and reports the selection. A -N before
// any positional is a usage error, never a job id: job ids are
// alphanumeric, so a leading-dash first argument stays an error, as do
// multiple indexes and an overflowing one. The value of --keep is
// skipped, so `--keep -1` reaches the keep validation below instead
// of being misread as a selection. Tokens that are not exactly
// -<digits> (e.g. -1x) pass through to the option parser, which
// rejects them as unknown options.
func scanLogIndex(argv []string) ([]string, logIndex) {
	idx := logIndex{}
	var rest []string
	seenArg := false
	afterDashDash := false
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case afterDashDash:
			rest = append(rest, a)
		case a == "--":
			afterDashDash = true
			rest = append(rest, a)
		case a == "--keep":
			rest = append(rest, a)
			if i+1 < len(argv) {
				i++
				rest = append(rest, argv[i])
			}
		default:
			if m := logIndexRe.FindStringSubmatch(a); m != nil {
				switch {
				case idx.err != "":
					// Keep the first problem; the command
					// exits 2 either way.
				case !seenArg:
					idx.err = fmt.Sprintf("%s needs a job id before it", a)
				case idx.present:
					idx.err = "only one -N index may be given"
				default:
					n, err := strconv.Atoi(m[1])
					if err != nil {
						idx.err = fmt.Sprintf("invalid log index %q", a)
					} else {
						idx.present, idx.back = true, n
					}
				}
				continue
			}
			if a == "-" || !strings.HasPrefix(a, "-") {
				seenArg = true
			}
			rest = append(rest, a)
		}
	}
	return rest, idx
}

func runLogs(cfg Config, out, errw io.Writer, argv []string) int {
	usage := stackUsage(
		usageForm{head: "away logs <id>", flags: map[int]string{0: "[-N]", 1: "[-v]", 2: "[-r]"}},
		usageForm{head: "away logs .", flags: map[int]string{0: "[-N]", 1: "[-v]", 2: "[-r]"}},
		usageForm{head: "away logs -l [<id>|.]", flags: map[int]string{1: "[-v]", 2: "[-r]"}},
		usageForm{head: "away logs --prune --keep N"},
	)
	argv, idx := scanLogIndex(argv)
	res := parseSub("logs", withHelp(args.Spec{
		Shorts:    map[byte]args.Arity{'l': args.NoArg, 'v': args.NoArg, 'r': args.NoArg},
		ShortLong: map[byte]string{'l': "list", 'v': "verbose", 'r': "reverse"},
		Longs: map[string]args.Arity{
			"prune": args.NoArg, "keep": args.RequiredArg,
			"list": args.NoArg, "verbose": args.NoArg, "reverse": args.NoArg,
		},
	}), argv, usage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if idx.err != "" {
		fmt.Fprintf(errw, "away logs: %s\n", idx.err)
		printUsage(errw, usage)
		return ExitUsage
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
	list := res.Bool("list")
	verbose := res.Bool("verbose")
	reverse := res.Bool("reverse")
	if list && prune {
		fmt.Fprintln(errw, "away logs: -l cannot be combined with --prune")
		printUsage(errw, usage)
		return ExitUsage
	}
	if verbose && prune {
		fmt.Fprintln(errw, "away logs: -v cannot be combined with --prune")
		printUsage(errw, usage)
		return ExitUsage
	}
	if reverse && prune {
		fmt.Fprintln(errw, "away logs: -r cannot be combined with --prune")
		printUsage(errw, usage)
		return ExitUsage
	}
	if idx.present && prune {
		fmt.Fprintln(errw, "away logs: -N cannot be combined with --prune")
		printUsage(errw, usage)
		return ExitUsage
	}
	if list && idx.present {
		fmt.Fprintln(errw, "away logs: -N cannot be combined with -l (the listing shows every file)")
		printUsage(errw, usage)
		return ExitUsage
	}
	if idx.present && verbose {
		fmt.Fprintln(errw, "away logs: -N cannot be combined with -v (verbose streams every log)")
		printUsage(errw, usage)
		return ExitUsage
	}
	if idx.present && reverse {
		fmt.Fprintln(errw, "away logs: -N cannot be combined with -r (one selected log has no order)")
		printUsage(errw, usage)
		return ExitUsage
	}
	if reverse && !list && !verbose {
		fmt.Fprintln(errw, "away logs: -r requires -l or -v")
		printUsage(errw, usage)
		return ExitUsage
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
	if list {
		if len(res.Args) > 1 {
			printUsage(errw, usage)
			return ExitUsage
		}
		var groups []runlogs.JobLogs
		var labels map[string]job.Job
		switch {
		case len(res.Args) == 0:
			groups, err = runlogs.List(dir)
			if err != nil {
				fmt.Fprintf(errw, "away logs: %v\n", err)
				return ExitRejected
			}
			labels, err = loadJobMap(cfg)
			if err != nil {
				fmt.Fprintf(errw, "away logs: %v\n", err)
				return ExitRejected
			}
		case res.Args[0] == ".":
			// `-l .` is the grouped listing restricted to the
			// current folder's jobs, byte-for-byte
			// `list --logs .`: jobs without files are omitted
			// and there is never a hint line.
			jobs, jerr := jobsInCurrentDir(cfg)
			if jerr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", jerr)
				return ExitRejected
			}
			all, lerr := runlogs.List(dir)
			if lerr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", lerr)
				return ExitRejected
			}
			groups = filterRunLogGroups(all, jobs)
			labels = jobsByID(jobs)
		default:
			st, serr := openStore(cfg)
			if serr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", serr)
				return ExitRejected
			}
			j, ferr := findJob(st, res.Args[0])
			if ferr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", ferr)
				return ExitRejected
			}
			files, lerr := runlogs.ListJob(dir, j.ID)
			if lerr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", lerr)
				return ExitRejected
			}
			if len(files) == 0 {
				printNoLog(cfg, out, j)
				return ExitOK
			}
			groups = []runlogs.JobLogs{{JobID: j.ID, Files: files}}
			labels = jobsByID([]job.Job{j})
		}
		if verbose {
			if len(groups) == 0 {
				fmt.Fprintln(out, "no run logs found")
			} else if code := streamRunLogGroups(out, errw, groups, reverse); code != ExitOK {
				return code
			}
			return ExitOK
		}
		printRunLogGroups(out, groups, labels, reverse, cfgNow(cfg))
		return ExitOK
	}
	if len(res.Args) != 1 {
		printUsage(errw, usage)
		return ExitUsage
	}
	// "." is the only special selector: the store job(s) defined in
	// the current folder (exact folder, via jobsInDir). Every other
	// arg, including "./" and "..", keeps going through findJob.
	// Job ids are alphanumeric, so "." cannot collide with a prefix.
	var j job.Job
	if res.Args[0] == "." {
		folderJobs, ferr := jobsInCurrentDir(cfg)
		if ferr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", ferr)
			return ExitRejected
		}
		switch {
		case len(folderJobs) == 0:
			fmt.Fprintln(out, "no jobs in this folder")
			return ExitOK
		case len(folderJobs) > 1:
			if idx.present {
				fmt.Fprintln(errw, "away logs: several jobs in this folder; name one to read a log")
				printUsage(errw, usage)
				return ExitUsage
			}
			all, lerr := runlogs.List(dir)
			if lerr != nil {
				fmt.Fprintf(errw, "away logs: %v\n", lerr)
				return ExitRejected
			}
			groups := filterRunLogGroups(all, folderJobs)
			if verbose {
				if len(groups) == 0 {
					fmt.Fprintln(out, "no run logs found")
				} else if code := streamRunLogGroups(out, errw, groups, reverse); code != ExitOK {
					return code
				}
				return ExitOK
			}
			printRunLogGroups(out, groups, jobsByID(folderJobs), false, cfgNow(cfg))
			fmt.Fprintf(errw, "away logs: %d jobs in this folder; name one to read a log\n", len(folderJobs))
			return ExitOK
		}
		j = folderJobs[0] // exactly one: the id form below, unchanged
	} else {
		st, serr := openStore(cfg)
		if serr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", serr)
			return ExitRejected
		}
		jj, ferr := findJob(st, res.Args[0])
		if ferr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", ferr)
			return ExitRejected
		}
		j = jj
	}
	// Selection is by recency order over the retained files, not by
	// the stored last_run_log pointer: index 0 (or no index) is the
	// newest file by name order, -1 the one before it, and so on,
	// clamping at the oldest.
	files, err := runlogs.ListJob(dir, j.ID)
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	if len(files) == 0 {
		if idx.present || j.LastRunLog == "" {
			// An explicit index over no files gets the
			// no-log message and no showing line.
			printNoLog(cfg, out, j)
			return ExitOK
		}
		// No index and no files on disk: keep the recorded
		// pointer's diagnostics (pruned/missing, or a stored
		// path outside logs/ is an error).
		p, rerr := runlogs.Resolve(dir, j.LastRunLog)
		if rerr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", rerr)
			return ExitRejected
		}
		f, oerr := os.Open(p)
		if os.IsNotExist(oerr) {
			fmt.Fprintf(out, "run log pruned or missing: %s\n", j.LastRunLog)
			return ExitOK
		}
		if oerr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", oerr)
			return ExitRejected
		}
		defer func() { _ = f.Close() }()
		if _, serr := streamLogFile(out, f); serr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", serr)
			return ExitRejected
		}
		return ExitOK
	}
	if verbose {
		if code := streamRunLogGroups(out, errw, []runlogs.JobLogs{{JobID: j.ID, Files: files}}, reverse); code != ExitOK {
			return code
		}
		return ExitOK
	}
	eff := 0
	if idx.present {
		eff = idx.back
		if eff > len(files)-1 {
			eff = len(files) - 1 // past the oldest: clamp to it
		}
	}
	sel := files[eff]
	f, err := os.Open(sel.Path)
	if os.IsNotExist(err) {
		fmt.Fprintf(out, "run log pruned or missing: logs/%s/%s\n", j.ID, sel.Name)
		return ExitOK
	}
	if err != nil {
		fmt.Fprintf(errw, "away logs: %v\n", err)
		return ExitRejected
	}
	defer func() { _ = f.Close() }()
	last, serr := streamLogFile(out, f)
	if serr != nil {
		fmt.Fprintf(errw, "away logs: %v\n", serr)
		return ExitRejected
	}
	if eff == 0 {
		// The newest file is what "show me the log" means; say so when
		// it is not the job's latest run, so an older successful run
		// never masquerades as the failed one.
		noteStaleLog(cfg, out, j, last)
	}
	if idx.present {
		// After the log body: report the effective index
		// actually used (post-clamp) on stderr.
		if eff == 0 {
			fmt.Fprintln(errw, "away logs: showing 0")
		} else {
			fmt.Fprintf(errw, "away logs: showing -%d\n", eff)
		}
	}
	return ExitOK
}

// logListStamp renders a retained log filename's UTC start stamp as
// YYYY-MM-DD-HHMM for the listing, never the raw filename. Keys are
// the same 14-byte stamp prefix for files in the same minute; those
// files each keep their own line in raw recency order.
func logListStamp(name string) string {
	if len(name) >= 13 && name[8] == 'T' {
		return name[0:4] + "-" + name[4:6] + "-" + name[6:8] + "-" + name[9:11] + name[11:13]
	}
	return strings.TrimSuffix(name, ".log")
}

// logStreamEntry is one matched log file paired with its job id.
type logStreamEntry struct {
	jobID string
	file  runlogs.File
}

// logFileNameKey splits a run-log filename into its stamp and numeric
// collision suffix (0 for the unsuffixed name), matching runlogs'
// ordering so verbose streams sort oldest-first like the listing.
func logFileNameKey(name string) (string, int) {
	base := strings.TrimSuffix(name, ".log")
	if i := strings.LastIndexByte(base, '-'); i >= 0 {
		if n, err := strconv.Atoi(base[i+1:]); err == nil {
			return base[:i], n
		}
	}
	return base, 0
}

// streamRunLogGroups streams every matched retained log file to out in
// oldest-to-newest order (newest last), or newest-to-oldest with
// reverse. Across jobs, files are globally chronological, ties broken
// by job id; each file is streamed in the existing raw log format.
func streamRunLogGroups(out, errw io.Writer, groups []runlogs.JobLogs, reverse bool) int {
	var entries []logStreamEntry
	for _, g := range groups {
		for _, f := range g.Files {
			entries = append(entries, logStreamEntry{jobID: g.JobID, file: f})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		si, ni := logFileNameKey(entries[i].file.Name)
		sj, nj := logFileNameKey(entries[j].file.Name)
		if si != sj {
			return si < sj
		}
		if ni != nj {
			return ni < nj
		}
		if entries[i].jobID != entries[j].jobID {
			return entries[i].jobID < entries[j].jobID
		}
		return entries[i].file.Name < entries[j].file.Name
	})
	if reverse {
		for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
			entries[i], entries[j] = entries[j], entries[i]
		}
	}
	for _, e := range entries {
		f, err := os.Open(e.file.Path)
		if os.IsNotExist(err) {
			fmt.Fprintf(out, "run log pruned or missing: logs/%s/%s\n", e.jobID, e.file.Name)
			continue
		}
		if err != nil {
			fmt.Fprintf(errw, "away logs: %v\n", err)
			return ExitRejected
		}
		_, serr := streamLogFile(out, f)
		_ = f.Close()
		if serr != nil {
			fmt.Fprintf(errw, "away logs: %v\n", serr)
			return ExitRejected
		}
	}
	return ExitOK
}

// printRunLogGroups prints the shared log listing for `away logs -l`
// and `away list --logs`: a header row, then one line per retained
// file, "<id>  <timestamp>  <age>  <bytes>  <dir-basename>  <target>",
// where the timestamp is the filename's UTC start shown as
// YYYY-MM-DD-HHMM, with each job's files in runlogs order (newest
// first). Reverse flips the data line order (header stays on top).
// Only the id takes the job directory's D41 colour (target is plain);
// removed/unknown jobs fall back to the job ID as the colour key and
// print "-" for dir basename and target. The logs root goes to stderr
// at the end, keeping stdout data-only; no groups at all says "no run
// logs found" on stdout.
func printRunLogGroups(out io.Writer, groups []runlogs.JobLogs, jobs map[string]job.Job, reverse bool, now time.Time) {
	level := listColorLevel(out)
	if len(groups) == 0 {
		fmt.Fprintln(out, "no run logs found")
	} else {
		var rows []runRow
		home, _ := os.UserHomeDir()
		for _, g := range groups {
			for _, f := range g.Files {
				m := runMetaFor(g.JobID, f, jobs)
				rows = append(rows, runRow{id: g.JobID, stamp: logListStamp(f.Name), age: runAge(f.Name, now),
					value: strconv.FormatInt(f.Size, 10), base: m.base, target: m.target, dirKey: m.dirKey, path: tildeDir(f.Path, home)})
			}
		}
		// One listing across jobs, oldest start first: the log file name
		// is its UTC start stamp, to the millisecond.
		sort.SliceStable(rows, func(i, j int) bool {
			si, ni := logSortKey(rows[i].path)
			sj, nj := logSortKey(rows[j].path)
			if si != sj {
				return si < sj
			}
			return ni < nj
		})
		lines := formatRunRows(level, "bytes", rows)
		if reverse {
			// The header row stays on top.
			for i, j := 1, len(lines)-1; i < j; i, j = i+1, j-1 {
				lines[i], lines[j] = lines[j], lines[i]
			}
		}
		for _, line := range lines {
			fmt.Fprintln(out, line)
		}
	}
}

// logSortKey splits a log path into its UTC start stamp ("<stamp>Z") and
// the collision number of a same-millisecond file ("<stamp>Z-2.log" is 2,
// the plain file is 0), so files sort by start, then by creation.
func logSortKey(p string) (string, int) {
	name := strings.TrimSuffix(filepath.Base(p), ".log")
	stamp, rest, _ := strings.Cut(name, "Z")
	n, _ := strconv.Atoi(strings.TrimPrefix(rest, "-"))
	return stamp, n
}

// streamLogFile streams one run log to out and appends the
// missing-footer note when the file's final line is not a footer. It
// returns the file's final line so the caller can compare its footer
// with the job record.
func streamLogFile(out io.Writer, f io.Reader) (string, error) {
	// Stream: the body is bounded only by the cap for legit files, and
	// the footer check must not be fooled by body text that contains
	// the footer marker — only the file's final line counts.
	last, cerr := streamLog(out, f)
	if cerr != nil {
		return "", cerr
	}
	if !hasFooterLine(last) {
		fmt.Fprintln(out, "\nno footer recorded: the run is still in progress, or its supervisor died")
	}
	return last, nil
}

// noteStaleLog explains the case the newest file cannot: it is an older
// run than the job's last one, so the latest run left no log. A binary
// without run-log support (typically a stale installed away behind the
// scheduled task) or a failed write leaves no file, and the newest file
// is then an older, often successful run — printing it alone would read
// as if that were the run the job state describes. A running or crashed
// log has no footer and keeps its own note; a footer that is the last
// run (or newer, as a cancelled run's still completes) needs nothing.
func noteStaleLog(cfg Config, out io.Writer, j job.Job, lastLine string) {
	if j.LastRun == nil || !hasFooterLine(lastLine) {
		return
	}
	var foot struct {
		End string `json:"end"`
	}
	line := strings.TrimSpace(lastLine)
	if !strings.HasPrefix(line, footerLinePrefix) || json.Unmarshal([]byte(line[2:]), &foot) != nil || foot.End == "" {
		return
	}
	end, err := time.Parse("20060102T150405.000Z", foot.End)
	if err != nil || !end.Before(j.LastRun.Truncate(time.Millisecond)) {
		// Equal (the footer truncates the recorded instant to
		// milliseconds, so this is the job's own run) or newer (a
		// cancelled run whose log still completed after the record was
		// frozen): nothing to explain.
		return
	}
	fmt.Fprintf(out, "\nthe latest run %s (%s) has no run log: an away without run logs or a failed log write (see away.log); the newest file above is an older run\n",
		j.LastRun.Local().Format("2006-01-02 15:04:05"), outcomeLabel(j))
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

// outcomeLabel renders a job's state with its reason, the way the no-log
// messages describe the run that left no file.
func outcomeLabel(j job.Job) string {
	outcome := string(j.State)
	if j.Reason != "" {
		outcome += ", " + j.Reason
	}
	return outcome
}

// printNoLog explains a job without a recorded log: it never ran, or it
// ran without one, and then what is known about that run. The scheduler is
// asked only here, so the normal path stays fast.
func printNoLog(cfg Config, out io.Writer, j job.Job) {
	if j.LastRun == nil {
		fmt.Fprintf(out, "no run log recorded for %s: it has not run yet\n", j.ID)
		return
	}
	outcome := outcomeLabel(j)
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
