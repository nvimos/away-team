package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"away/internal/args"
	awayconfig "away/internal/config"
	"away/internal/errcode"
	"away/internal/job"
	"away/internal/runlogs"
	"away/internal/usage"
)

const infoUsage = "away info"

// infoCount is how many rows each info section shows (per job for the
// first section, overall for the others).
const infoCount = 3

// runInfo implements `away info`: a one-screen overview with four
// sections: runs per job, runner, recent runs.
// Read-only: it never creates or changes the scheduled task.
func runInfo(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("info", withHelp(args.Spec{}), argv, infoUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 {
		fmt.Fprintf(errw, "away info: unexpected argument %q\nusage: %s\n", res.Args[0], infoUsage)
		return ExitUsage
	}
	detectDeadRuns(cfg)
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	drift := driftWarnings(cfg)
	groups, err := runlogs.List(dir)
	if err != nil {
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	jobs, err := loadJobMap(cfg)
	if err != nil {
		printDriftWarnings(out, drift)
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	exitOf := func(f runlogs.File) string { return runExit(f.Path) }
	level := listColorLevel(out)

	fmt.Fprintln(out, "runs per job:")
	now := cfgNow(cfg)
	printInfoRows(out, level, false, perJobRows(groups, jobs, exitOf, now))

	printUsageTotals(out, groups)

	fmt.Fprintln(out, "\nrunner:")
	printInfoRunner(out, cfg, dir)

	fmt.Fprintln(out, "\nrecent runs:")
	printInfoRows(out, level, true, latestRows(groups, jobs, exitOf, now))
	printDriftWarnings(out, drift)
	return ExitOK
}

// printUsageTotals prints what each job's agents spent, summed over the
// run logs still kept; nothing when no run reported any (TASK-386).
func printUsageTotals(out io.Writer, groups []runlogs.JobLogs) {
	rows := [][]string{{"id", "runs", "tokens in", "tokens out", "cost $"}}
	for _, g := range groups {
		var sum *usage.Usage
		runs := 0
		for _, f := range g.Files {
			if o, ok := readFooter(f.Path); ok && o.Usage != nil {
				sum = usage.Add(sum, o.Usage)
				runs++
			}
		}
		if sum != nil {
			rows = append(rows, []string{g.JobID, strconv.Itoa(runs), strconv.FormatInt(sum.In, 10),
				strconv.FormatInt(sum.Out, 10), fmt.Sprintf("%.4f", sum.Cost)})
		}
	}
	if len(rows) == 1 {
		return
	}
	fmt.Fprintln(out, "\nagent use per job (kept logs):")
	w := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			w[i] = max(w[i], len(c))
		}
	}
	for _, r := range rows {
		line := r[0] + colPad(r[0], w[0])
		for i, c := range r[1:] {
			line += "  " + colPad(c, w[i+1]) + c
		}
		fmt.Fprintln(out, line)
	}
}

// infoRow is one runRow line (runCells column order) followed by
// "<vars>  [<path>]"; dirKey picks the palette colour.
type infoRow struct {
	runRow
	vars, bytes, path string
}

// infoBytes formats a log size: plain bytes below 1024 KiB, else whole
// KiB with a `k` suffix.
func infoBytes(size int64) string {
	if size < 1024*1024 {
		return fmt.Sprint(size)
	}
	return fmt.Sprintf("%dk", size/1024)
}

// newInfoRow fills a row: dir/target/vars from the store, or from the
// log header for removed jobs (runMetaFor); path is the log file with
// the home folder as ~.
func newInfoRow(jobID string, f runlogs.File, jobs map[string]job.Job, value string, now time.Time) infoRow {
	m := runMetaFor(jobID, f, jobs)
	home, _ := os.UserHomeDir()
	return infoRow{runRow: runRow{id: jobID, stamp: logListStamp(f.Name), age: strings.TrimSuffix(runAge(f.Name, now), " ago"), value: value,
		base: m.base, target: m.target, dirKey: m.dirKey}, vars: m.vars, bytes: infoBytes(f.Size), path: tildeDir(f.Path, home)}
}

// perJobRows keeps each job's infoCount newest runs, newest first,
// jobs in runlogs order (sorted by id).
func perJobRows(groups []runlogs.JobLogs, jobs map[string]job.Job, valueOf func(runlogs.File) string, now time.Time) []infoRow {
	var rows []infoRow
	for _, g := range groups {
		for i, f := range g.Files {
			if i == infoCount {
				break
			}
			rows = append(rows, newInfoRow(g.JobID, f, jobs, valueOf(f), now))
		}
	}
	return rows
}

// latestRows keeps the infoCount newest files across all jobs, newest
// at the bottom (the `away runs` order).
func latestRows(groups []runlogs.JobLogs, jobs map[string]job.Job, valueOf func(runlogs.File) string, now time.Time) []infoRow {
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
	if len(entries) > infoCount {
		entries = entries[len(entries)-infoCount:]
	}
	rows := make([]infoRow, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, newInfoRow(e.jobID, e.file, jobs, valueOf(e.file), now))
	}
	return rows
}

// printInfoRows prints a header row and the rows indented two spaces,
// in the `away runs` column order followed by vars and, with showLog,
// bytes (right-aligned) and the log path; or "-" when there are none.
func printInfoRows(out io.Writer, level colorLevel, showLog bool, rows []infoRow) {
	if len(rows) == 0 {
		fmt.Fprintln(out, "  -")
		return
	}
	extra := func(vars, bytes, path string) []tableCell {
		cells := []tableCell{{text: vars}}
		if showLog {
			cells = append(cells, tableCell{text: bytes, right: true}, tableCell{text: path})
		}
		return cells
	}
	const valueName = "exit"
	table := [][]tableCell{append(runCells(runHeader(valueName), valueName), extra("vars", "bytes", "path")...)}
	keys := []string{""}
	for _, r := range rows {
		table = append(table, append(runCells(r.runRow, valueName), extra(r.vars, r.bytes, r.path)...))
		keys = append(keys, r.dirKey)
	}
	for _, line := range formatTable(level, table, keys) {
		fmt.Fprintln(out, "  "+strings.TrimRight(line, " "))
	}
}

// printInfoRunner reports the scheduled task's state, its trigger mode
// and its repeat interval from the config (read-only).
func printInfoRunner(out io.Writer, cfg Config, dir string) {
	task := "unknown"
	actionExe := ""
	lastResult, hasLastResult := 0, false
	quickOK := false
	if cfg.Scheduler == nil {
		q := quickTaskProbe()
		if q.ok {
			quickOK = true
			task = q.state
			actionExe = q.exe
			if q.name != "" && q.state != "not registered (run: away enable)" {
				lastResult, hasLastResult = quickLastResult(q.name)
			}
		}
	}
	if !quickOK {
		if s, err := scheduler(cfg); err != nil {
			task = err.Error()
		} else if ts, err := s.Status(); err != nil {
			task = err.Error()
		} else if !ts.Exists {
			task = "not registered (run: away enable)"
		} else {
			if ts.Enabled {
				task = "enabled"
			} else {
				task = "disabled"
			}
			if a, ok := s.(interface{ ActionExe() string }); ok {
				actionExe = a.ActionExe()
			}
			if lr, ok := s.(interface{ LastTaskResult() (int, bool) }); ok {
				lastResult, hasLastResult = lr.LastTaskResult()
			}
		}
	}
	if actionExe != "" {
		if _, err := os.Stat(actionExe); err != nil {
			fmt.Fprintf(out, "   warning  task action exe does not exist: %s (run: away enable)\n", filepath.ToSlash(actionExe))
		}
	}
	if hasLastResult && lastResult != 0 {
		fmt.Fprintf(out, "last result  %s\n", errcode.Format(lastResult))
	}
	idleOnly, hang, every := true, false, awayconfig.DefaultRestartEveryMinutes
	if cf, err := awayconfig.Load(dir); err == nil && cf != nil {
		if cf.Idle.IdleOnly != nil {
			idleOnly = *cf.Idle.IdleOnly
		}
		if cf.Idle.HangAround != nil {
			hang = *cf.Idle.HangAround
		}
		if cf.Task.RestartEveryMinutes > 0 {
			every = cf.Task.RestartEveryMinutes
		}
	}
	mode := "schedule (runs whether idle or not)"
	if idleOnly {
		mode = "idle (runs only while the machine is idle)"
	}
	interval := fmt.Sprintf("at logon + every %dm", every)
	if hang {
		interval += ", supervisor stays up (hang_around)"
	}
	fmt.Fprintf(out, "      task  %s\n", task)
	for _, line := range tickerStoppingLines(dir) {
		fmt.Fprintf(out, "    %s\n", line)
	}
	fmt.Fprintf(out, "   trigger  %s\n", mode)
	fmt.Fprintf(out, "  interval  %s\n", interval)
}
