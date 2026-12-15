package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"away/internal/args"
	awayconfig "away/internal/config"
	"away/internal/job"
	"away/internal/runlogs"
)

const infoUsage = "away info"

// infoCount is how many rows each info section shows (per job for the
// first section, overall for the others).
const infoCount = 3

// runInfo implements `away info`: a one-screen overview with four
// sections: recent runs per job, runner, recent logs, latest runs.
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
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	groups, err := runlogs.List(dir)
	if err != nil {
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	jobs, err := loadJobMap(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away info: %v\n", err)
		return ExitRejected
	}
	exitOf := func(f runlogs.File) string { return runExit(f.Path) }
	level := listColorLevel(out)

	fmt.Fprintln(out, "runs per job:")
	printInfoRows(out, level, perJobRows(groups, jobs, exitOf))

	fmt.Fprintln(out, "\nrunner:")
	printInfoRunner(out, cfg, dir)

	fmt.Fprintln(out, "\nrecent logs:")
	printInfoRows(out, level, latestRows(groups, jobs, func(f runlogs.File) string {
		return fmt.Sprint(f.Size)
	}))

	fmt.Fprintln(out, "\nlatest runs:")
	printInfoRows(out, level, latestRows(groups, jobs, exitOf))
	return ExitOK
}

// infoRow is one "<id>  <stamp>  <value>  <dir-basename>  <target>" line;
// dirKey picks the palette colour.
type infoRow struct {
	id, stamp, value, base, target, dirKey string
}

func newInfoRow(jobID string, f runlogs.File, jobs map[string]job.Job, value string) infoRow {
	r := infoRow{id: jobID, stamp: logListStamp(f.Name), value: value, base: "-", target: "-", dirKey: jobID}
	if j, ok := jobs[jobID]; ok {
		if j.Dir != "" {
			r.dirKey = j.Dir
		}
		if b := filepath.Base(filepath.Clean(j.Dir)); b != "" && b != "." && b != string(filepath.Separator) {
			r.base = b
		}
		if j.Target != "" {
			r.target = j.Target
		}
	}
	return r
}

// perJobRows keeps each job's infoCount newest runs, newest first,
// jobs in runlogs order (sorted by id).
func perJobRows(groups []runlogs.JobLogs, jobs map[string]job.Job, valueOf func(runlogs.File) string) []infoRow {
	var rows []infoRow
	for _, g := range groups {
		for i, f := range g.Files {
			if i == infoCount {
				break
			}
			rows = append(rows, newInfoRow(g.JobID, f, jobs, valueOf(f)))
		}
	}
	return rows
}

// latestRows keeps the infoCount newest files across all jobs, newest
// at the bottom (the `away runs` order).
func latestRows(groups []runlogs.JobLogs, jobs map[string]job.Job, valueOf func(runlogs.File) string) []infoRow {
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
		rows = append(rows, newInfoRow(e.jobID, e.file, jobs, valueOf(e.file)))
	}
	return rows
}

// printInfoRows prints rows with aligned columns (padding computed on
// the plain text, colour added after), or "-" when there are none.
func printInfoRows(out io.Writer, level colorLevel, rows []infoRow) {
	if len(rows) == 0 {
		fmt.Fprintln(out, "  -")
		return
	}
	var wID, wStamp, wValue, wBase int
	for _, r := range rows {
		wID = max(wID, len(r.id))
		wStamp = max(wStamp, len(r.stamp))
		wValue = max(wValue, len(r.value))
		wBase = max(wBase, len(r.base))
	}
	pad := func(s string, w int) string { return strings.Repeat(" ", w-len(s)) }
	for _, r := range rows {
		fmt.Fprintf(out, "  %s%s  %s%s  %s%s  %s%s  %s\n",
			colorizeDir(level, r.dirKey, r.id), pad(r.id, wID),
			colorizeDir(level, r.dirKey, r.stamp), pad(r.stamp, wStamp),
			pad(r.value, wValue), r.value,
			colorizeDir(level, r.dirKey, r.base), pad(r.base, wBase),
			r.target)
	}
}

// printInfoRunner reports the scheduled task's state, its trigger mode
// and its repeat interval from the config (read-only).
func printInfoRunner(out io.Writer, cfg Config, dir string) {
	task := "unknown"
	if s, err := scheduler(cfg); err != nil {
		task = err.Error()
	} else if ts, err := s.Status(); err != nil {
		task = err.Error()
	} else if !ts.Exists {
		task = "not registered (run: away enable)"
	} else if ts.Enabled {
		task = "enabled"
	} else {
		task = "disabled"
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
	fmt.Fprintf(out, "   trigger  %s\n", mode)
	fmt.Fprintf(out, "  interval  %s\n", interval)
}
