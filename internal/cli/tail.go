// away tail (TASK-372, openspec away-refine-output): follow the latest
// run log of any job, one job, or the job of the current folder. The log
// path (home as ~) goes to stderr first, then the content streams to
// stdout and keeps following appended bytes until the run's footer is
// written or the invocation is cancelled (Ctrl-C, exit 130).
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"away/internal/args"
	"away/internal/runlogs"
)

// tailPollInterval is how often followLog checks a footerless log for
// new bytes. A var so tests can shorten it.
var tailPollInterval = 100 * time.Millisecond

var tailUsage = stackUsage(
	usageForm{head: "away tail"},
	usageForm{head: "away tail <id>"},
	usageForm{head: "away tail ."},
)

func runTail(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("tail", withHelp(args.Spec{}), argv, tailUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 1 {
		fmt.Fprintln(errw, "away tail: too many arguments")
		printUsage(errw, tailUsage)
		return ExitUsage
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	var sel runlogs.File
	switch {
	case len(res.Args) == 0:
		sel, err = newestRunLog(dir)
		if err != nil {
			fmt.Fprintf(errw, "away tail: %v\n", err)
			return ExitRejected
		}
	case res.Args[0] == ".":
		here, jerr := jobsInCurrentDir(cfg)
		if jerr != nil {
			fmt.Fprintf(errw, "away tail: %v\n", jerr)
			return ExitRejected
		}
		if len(here) == 0 {
			wd, _ := os.Getwd()
			fmt.Fprintf(errw, "away tail: no job registered in %s\n", wd)
			return ExitRejected
		}
		if len(here) > 1 {
			ids := make([]string, len(here))
			for i, j := range here {
				ids[i] = j.ID
			}
			fmt.Fprintf(errw, "away tail: several jobs in this folder (%s); name one\n", strings.Join(ids, ", "))
			printUsage(errw, tailUsage)
			return ExitUsage
		}
		sel, err = latestJobLog(dir, here[0].ID)
		if err != nil {
			fmt.Fprintf(errw, "away tail: %v\n", err)
			return ExitRejected
		}
	default:
		st, serr := openStore(cfg)
		if serr != nil {
			fmt.Fprintf(errw, "away tail: %v\n", serr)
			return ExitRejected
		}
		j, ferr := findJob(st, res.Args[0])
		if ferr != nil {
			fmt.Fprintf(errw, "away tail: %v\n", ferr)
			return ExitRejected
		}
		sel, err = latestJobLog(dir, j.ID)
		if err != nil {
			fmt.Fprintf(errw, "away tail: %v\n", err)
			return ExitRejected
		}
	}
	home, _ := os.UserHomeDir()
	fmt.Fprintln(errw, tildeDir(sel.Path, home))
	code, ferr := followLog(ctx, out, sel.Path)
	if ferr != nil {
		fmt.Fprintf(errw, "away tail: %v\n", ferr)
	}
	return code
}

// newestRunLog picks the newest retained log across every job directory
// (removed jobs included), by the same name ordering as logs selection;
// ties on stamp and suffix break by job id, matching the newest end of
// the verbose stream order.
func newestRunLog(stateDir string) (runlogs.File, error) {
	groups, err := runlogs.List(stateDir)
	if err != nil {
		return runlogs.File{}, err
	}
	var best runlogs.File
	var bestID string
	found := false
	for _, g := range groups {
		if len(g.Files) == 0 {
			continue
		}
		f := g.Files[0] // newest file of this job
		if !found {
			best, bestID, found = f, g.JobID, true
			continue
		}
		si, ni := logFileNameKey(f.Name)
		sj, nj := logFileNameKey(best.Name)
		if si > sj || (si == sj && (ni > nj || (ni == nj && g.JobID > bestID))) {
			best, bestID = f, g.JobID
		}
	}
	if !found {
		return runlogs.File{}, errors.New("no run logs found")
	}
	return best, nil
}

// latestJobLog returns the newest retained log of one job.
func latestJobLog(stateDir, jobID string) (runlogs.File, error) {
	files, err := runlogs.ListJob(stateDir, jobID)
	if err != nil {
		return runlogs.File{}, err
	}
	if len(files) == 0 {
		return runlogs.File{}, fmt.Errorf("no run log for %s", jobID)
	}
	return files[0], nil
}

// followLog streams path from its start to out, then polls for appended
// bytes until the file's last line is a footer record (exit 0) or ctx is
// cancelled (exit 130).
func followLog(ctx context.Context, out io.Writer, path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return ExitRejected, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 32<<10)
	var tail []byte // rolling last 8 KiB, enough for one footer line
	for {
		if err := ctx.Err(); err != nil {
			return tailCancelCode(err), nil
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return ExitRejected, werr
			}
			tail = append(tail, buf[:n]...)
			if len(tail) > 8<<10 {
				tail = append([]byte(nil), tail[len(tail)-(8<<10):]...)
			}
		}
		if rerr != nil && rerr != io.EOF {
			return ExitRejected, rerr
		}
		if rerr == io.EOF {
			if tailHasFooter(tail) {
				return ExitOK, nil
			}
			timer := time.NewTimer(tailPollInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return tailCancelCode(ctx.Err()), nil
			case <-timer.C:
			}
		}
	}
}

func tailCancelCode(err error) int {
	if errors.Is(err, context.Canceled) {
		return ExitSignal
	}
	return ExitRejected
}

// tailHasFooter reports whether the buffered tail ends with a footer
// record: "# " followed by valid JSON on the final line.
func tailHasFooter(tail []byte) bool {
	if len(tail) == 0 {
		return false
	}
	s := strings.TrimRight(string(tail), "\r\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return hasFooterLine(s)
}
