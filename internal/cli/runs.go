package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"away/internal/args"
	"away/internal/job"
	"away/internal/runlogs"
)

const runsUsage = "away runs [.]"

// runRuns implements `away runs [.]`: a header row, then one line per
// retained run log, oldest first (newest at the bottom), as
// "<exit>  <id>  <YYYY-MM-DD-HHMM>  <age>  <dir-basename>  <target>". The exit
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
	printRuns(out, groups, jobs, func(f runlogs.File) string { return runExit(f.Path) }, cfgNow(cfg))
	return ExitOK
}

// printRuns prints the run lines oldest first; exitOf supplies the
// result column (a seam for tests).
func printRuns(out io.Writer, groups []runlogs.JobLogs, jobs map[string]job.Job, exitOf func(runlogs.File) string, now time.Time) {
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
			age: runAge(e.file.Name, now), value: exitOf(e.file), base: m.base, target: m.target, dirKey: m.dirKey})
	}
	for _, line := range formatRunRows(level, "exit", rows) {
		fmt.Fprintln(out, line)
	}
}

// runRow is one line of `away runs` / `away logs -l` / `away info`;
// value is the exit code or byte size.
type runRow struct {
	id, stamp, age, value, base, target, dirKey, path string
}

// tableCell is one cell of an aligned table: right-aligned or not,
// and coloured with the dirKey palette colour or plain.
type tableCell struct {
	text  string
	right bool
	color bool
}

// runCells orders a row's columns: with valueName "exit" the order is
// exit, id, start, age, dir, target; otherwise (bytes) it is id,
// start, age, <value>, dir, target. Numbers, age and dir are right-
// aligned; only id is coloured (target stays plain).
func runCells(r runRow, valueName string) []tableCell {
	id := tableCell{text: r.id, color: true}
	stamp := tableCell{text: r.stamp}
	age := tableCell{text: r.age, right: true}
	value := tableCell{text: r.value, right: true}
	target := tableCell{text: r.target}
	dir := tableCell{text: r.base, right: true}
	if valueName == "exit" {
		return []tableCell{value, id, stamp, age, dir, target}
	}
	return []tableCell{id, stamp, age, value, dir, target, {text: r.path}}
}

// runHeader is the header row for runCells.
func runHeader(valueName string) runRow {
	return runRow{id: "id", stamp: "start", age: "age", value: valueName, base: "dir", target: "target", path: "path"}
}

// formatRunRows prints a header row then the rows, columns padded to
// the widest value (header included); padding sits outside colour codes.
func formatRunRows(level colorLevel, valueName string, rows []runRow) []string {
	table := [][]tableCell{runCells(runHeader(valueName), valueName)}
	keys := []string{""}
	for _, r := range rows {
		table = append(table, runCells(r, valueName))
		keys = append(keys, r.dirKey)
	}
	return formatTable(level, table, keys)
}

// formatTable aligns cells by column with two spaces between columns;
// row 0 is the header and is never coloured. The last column of a
// left-aligned cell gets no trailing padding.
func formatTable(level colorLevel, table [][]tableCell, keys []string) []string {
	var widths []int
	for _, row := range table {
		for i, c := range row {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], len(c.text))
		}
	}
	lines := make([]string, 0, len(table))
	for ri, row := range table {
		var b strings.Builder
		for i, c := range row {
			if i > 0 {
				b.WriteString("  ")
			}
			text := c.text
			if c.color && ri > 0 {
				text = colorizeDir(level, keys[ri], c.text)
			}
			pad := colPad(c.text, widths[i])
			switch {
			case c.right:
				b.WriteString(pad + text)
			case i == len(row)-1:
				b.WriteString(text)
			default:
				b.WriteString(text + pad)
			}
		}
		lines = append(lines, b.String())
	}
	return lines
}

// runAge renders how long ago the run in log file name started:
// "Ns ago" under a minute, "Nm ago" under an hour, else whole hours
// "Nh ago"; "-" when the name carries no stamp.
func runAge(name string, now time.Time) string {
	if len(name) < 15 {
		return "-"
	}
	start, err := time.Parse("20060102T150405", name[:15])
	if err != nil {
		return "-"
	}
	d := now.Sub(start)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	default:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
}

// cfgNow is the current time for age columns: cfg.Now when set (tests).
func cfgNow(cfg Config) time.Time {
	if cfg.Now != nil {
		return cfg.Now()
	}
	return time.Now()
}

// colPad returns the spaces that widen s to w columns.
func colPad(s string, w int) string {
	if len(s) >= w {
		return ""
	}
	return strings.Repeat(" ", w-len(s))
}

// runExit returns the footer's exit code, or "-" when the log has no
// footer or cannot be read.
func runExit(path string) string {
	o, ok := readFooter(path)
	if !ok {
		return "-"
	}
	return strconv.Itoa(o.Exit)
}

// readFooter reads the log's final line; ok is false when it is no footer.
func readFooter(path string) (o runlogs.Outcome, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return o, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return o, false
	}
	const tail = 4096
	off := fi.Size() - tail
	if off < 0 {
		off = 0
	}
	buf := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
		return o, false
	}
	return parseFooter(string(buf))
}

// parseFooter reads the footer that is the text's final line.
func parseFooter(text string) (o runlogs.Outcome, ok bool) {
	text = strings.TrimRight(text, "\r\n \t")
	last := text[strings.LastIndexByte(text, '\n')+1:]
	if !hasFooterLine(last) {
		return o, false
	}
	err := json.Unmarshal([]byte(strings.TrimSpace(last)[2:]), &o)
	return o, err == nil
}
