package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"away/internal/args"
	"away/internal/job"
	"away/internal/runlogs"
)

const runsUsage = "away runs [.]"

// runRuns implements `away runs [.]`: one line per retained run log,
// oldest first (newest at the bottom), as
// "<id>  <YYYY-MM-DD-HHMM>  <exit>  <dir-basename>  <target>". The exit
// column is the footer's exit code, or "-" when the log has no footer
// (still running, or its supervisor died). Run history is the run-log
// files: the same traversal as `away logs -l`.
func runRuns(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("runs", withHelp(args.Spec{}), argv, runsUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	dot := false
	if len(res.Args) > 0 {
		if res.Args[0] != "." || len(res.Args) > 1 {
			fmt.Fprintf(errw, "away runs: unexpected argument %q\nusage: %s\n", res.Args[0], runsUsage)
			return ExitUsage
		}
		dot = true
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away runs: %v\n", err)
		return ExitRejected
	}
	groups, err := runlogs.List(dir)
	if err != nil {
		fmt.Fprintf(errw, "away runs: %v\n", err)
		return ExitRejected
	}
	jobs, err := loadJobMap(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away runs: %v\n", err)
		return ExitRejected
	}
	if dot {
		here, err := jobsInCurrentDir(cfg)
		if err != nil {
			fmt.Fprintf(errw, "away runs: %v\n", err)
			return ExitRejected
		}
		groups = filterRunLogGroups(groups, here)
	}
	printRuns(out, groups, jobs, func(f runlogs.File) string { return runExit(f.Path) })
	return ExitOK
}

// printRuns prints the run lines oldest first; exitOf supplies the
// result column (a seam for tests).
func printRuns(out io.Writer, groups []runlogs.JobLogs, jobs map[string]job.Job, exitOf func(runlogs.File) string) {
	type entry struct {
		jobID string
		file  runlogs.File
	}
	var entries []entry
	for _, g := range groups {
		for _, f := range g.Files {
			entries = append(entries, entry{g.JobID, f})
		}
	}
	if len(entries) == 0 {
		fmt.Fprintln(out, "no runs found")
		return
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
		return entries[i].jobID < entries[j].jobID
	})
	level := listColorLevel(out)
	rows := make([]runRow, 0, len(entries))
	for _, e := range entries {
		m := runMetaFor(e.jobID, e.file, jobs)
		rows = append(rows, runRow{id: e.jobID, stamp: logListStamp(e.file.Name),
			value: exitOf(e.file), base: m.base, target: m.target, dirKey: m.dirKey})
	}
	for _, line := range formatRunRows(level, rows) {
		fmt.Fprintln(out, line)
	}
}

// runRow is one "<id>  <stamp>  <value>  <dir-basename>  <target>" line
// of `away runs` / `away logs -l`; value is the exit code or byte size.
type runRow struct {
	id, stamp, value, base, target, dirKey string
}

// formatRunRows pads id, stamp and dir to the widest value over all rows
// and right-aligns value; padding sits outside the colour codes.
func formatRunRows(level colorLevel, rows []runRow) []string {
	var wID, wStamp, wValue, wBase int
	for _, r := range rows {
		wID = max(wID, len(r.id))
		wStamp = max(wStamp, len(r.stamp))
		wValue = max(wValue, len(r.value))
		wBase = max(wBase, len(r.base))
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("%s%s  %s%s  %s%s  %s%s  %s",
			colorizeDir(level, r.dirKey, r.id), colPad(r.id, wID),
			colorizeDir(level, r.dirKey, r.stamp), colPad(r.stamp, wStamp),
			colPad(r.value, wValue), r.value,
			colorizeDir(level, r.dirKey, r.base), colPad(r.base, wBase),
			r.target))
	}
	return lines
}

// colPad returns the spaces that widen s to w columns.
func colPad(s string, w int) string {
	if len(s) >= w {
		return ""
	}
	return strings.Repeat(" ", w-len(s))
}

// runExit reads the log's final line and returns the footer's exit
// code, or "-" when there is no footer or the file is unreadable.
func runExit(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "-"
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "-"
	}
	const tail = 4096
	off := fi.Size() - tail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
		return "-"
	}
	return footerExit(string(buf))
}

// footerExit extracts the exit code from text whose final line is a
// run-log footer; "-" otherwise.
func footerExit(text string) string {
	text = strings.TrimRight(text, "\r\n \t")
	last := text
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		last = text[i+1:]
	}
	if !hasFooterLine(last) {
		return "-"
	}
	var o runlogs.Outcome
	if json.Unmarshal([]byte(strings.TrimSpace(last)[2:]), &o) != nil {
		return "-"
	}
	return strconv.Itoa(o.Exit)
}
