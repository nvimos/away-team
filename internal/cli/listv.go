// Verbose stats for `away list -v` (decision D43): a per-job stats block
// derived from the existing job record (internal/job is not edited) plus
// read-only parsing of away.log and its rotated siblings.
package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"away/internal/errcode"
	"away/internal/job"
	"away/internal/log"
)

// verboseJob is the JSON shape for `away list --json -v`: the job record
// as-is plus the derived fields. Existing job fields keep their JSON
// names; derived fields are added at the top level.
type verboseJob struct {
	job.Job
	LastRunAt             string   `json:"last_run_at,omitempty"`
	FinishedAt            string   `json:"finished_at,omitempty"`
	CreatedAt             string   `json:"created_at,omitempty"`
	AgeSeconds            *float64 `json:"age_seconds,omitempty"`
	RemainingCount        *int     `json:"remaining_count,omitempty"`
	RemainingPollingRule  bool     `json:"remaining_polling_rule"`
	LastRunDurationSecond *float64 `json:"last_run_duration_seconds,omitempty"`
	RunsInLogs            *int     `json:"runs_in_logs,omitempty"`
}

// localStamp renders a UTC stored time in local time, or "" when absent.
func localStamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

// verboseJobs derives the verbose JSON entries for all jobs, reading the
// retained logs from the state directory once.
func verboseJobs(cfg Config, jobs []job.Job, now time.Time) ([]verboseJob, error) {
	stats := map[string]log.RunStats{}
	if sd, err := stateDir(cfg); err == nil {
		stats, _ = log.ParseRunStats(sd) // absent logs = absent fields
	}
	out := make([]verboseJob, len(jobs))
	for i, j := range jobs {
		var st *log.RunStats
		if s, ok := stats[j.ID]; ok {
			st = &s
		}
		out[i] = buildVerboseJob(j, st, now)
	}
	return out, nil
}

// buildVerboseJob derives the verbose fields for one job. logStats may be
// nil (no retained log data); absent data is omitted, never zeroed.
func buildVerboseJob(j job.Job, stats *log.RunStats, now time.Time) verboseJob {
	v := verboseJob{Job: j}
	if s := localStamp(j.LastRun); s != "" {
		v.LastRunAt = s
	}
	if s := localStamp(j.Finished); s != "" {
		v.FinishedAt = s
	}
	v.CreatedAt = j.Created.Local().Format("2006-01-02 15:04:05")
	age := now.Sub(j.Created).Seconds()
	v.AgeSeconds = &age
	if j.LastCount != nil {
		v.RemainingCount = j.LastCount
	}
	// away-resume jobs are seeded from the away-remaining rule (resume
	// contract); every other target from the remaining rule.
	seedRule := "remaining"
	if j.Target == "away-resume" {
		seedRule = "away-remaining"
	}
	v.RemainingPollingRule = j.Dir != "" && remainingTargetIsLiteral(j.Dir, seedRule)
	if stats != nil && stats.HasDuration {
		d := stats.Duration.Seconds()
		v.LastRunDurationSecond = &d
	}
	if stats != nil {
		runs := stats.Runs
		v.RunsInLogs = &runs
	}
	return v
}

// listKV is one aligned key/value line of a list block.
type listKV struct{ k, v string }

// quoteValue renders a free-text value without escape sequences (owner,
// 2026-12-13): plain when unambiguous, otherwise the first wrapper that
// does not collide with the value («...», then [[...]]), with Go quoting
// as a last resort only.
func quoteValue(s string) string {
	if s == "" {
		return `""`
	}
	plain := !strings.ContainsAny(s, "«»[]\"") &&
		!strings.HasPrefix(s, " ") && !strings.HasSuffix(s, " ") &&
		!strings.Contains(s, "  ")
	if plain {
		return s
	}
	if !strings.ContainsAny(s, "«»") {
		return "«" + s + "»"
	}
	if !strings.Contains(s, "]]") {
		return "[[" + s + "]]"
	}
	return strconv.Quote(s)
}

// verboseLines returns the aligned key/value lines for one job's verbose
// block (D43, owner list format 2026-12-13). Lines for absent data are
// omitted, not zeroed. The caller owns key-column alignment.
func verboseLines(j job.Job, stats *log.RunStats, now time.Time) []listKV {
	var lines []listKV
	add := func(k, v string) { lines = append(lines, listKV{k, v}) }
	if s := localStamp(j.LastRun); s != "" {
		add("last run", s+" (local)")
	}
	if s := localStamp(j.Finished); s != "" {
		add("finished", s+" (local)")
	}
	add("created", fmt.Sprintf("%s (local)  age: %s",
		j.Created.Local().Format("2006-01-02 15:04:05"), humanAge(now.Sub(j.Created))))
	if j.Checker != "" {
		add("checker", j.Checker)
	}
	if j.LastCount != nil {
		rem := fmt.Sprintf("%d", *j.LastCount)
		seedRule := "remaining"
		if j.Target == "away-resume" {
			seedRule = "away-remaining"
		}
		if j.Dir != "" && remainingTargetIsLiteral(j.Dir, seedRule) {
			rem += "  (variable-free `" + seedRule + ":` polling rule present)"
		}
		add("remaining", rem)
	}
	if j.StallTicks != 0 {
		add("stall ticks", fmt.Sprintf("%d", j.StallTicks))
	}
	if j.ConsecutiveTimeouts != 0 {
		add("cap-timeouts", fmt.Sprintf("%d", j.ConsecutiveTimeouts))
	}
	if j.KilledBy != "" {
		add("killed by", j.KilledBy)
	}
	if j.Aborts > 0 {
		// TASK-317: one line, "<n> times, last <local time> (local),
		// <cause>". list --json carries the same fields on the job
		// record itself (aborts/last_abort/last_abort_cause).
		if s := localStamp(j.LastAbort); s != "" {
			add("aborted", fmt.Sprintf("%d times, last %s (local), %s", j.Aborts, s, j.LastAbortCause))
		} else {
			add("aborted", fmt.Sprintf("%d times, %s", j.Aborts, j.LastAbortCause))
		}
	}
	if j.LastError != "" {
		add("last error", quoteValue(errcode.Annotate(j.LastError)))
	}
	if j.Reason != "" {
		add("reason", quoteValue(errcode.Annotate(j.Reason)))
	}
	if stats != nil && stats.HasDuration {
		add("last run duration", stats.Duration.String())
	}
	if stats != nil {
		add("runs in away.log", fmt.Sprintf("%d (older runs rotate away)", stats.Runs))
	}
	return lines
}

// humanAge renders a duration as a compact human age (d/h/m/s).
func humanAge(d time.Duration) string {
	if d < time.Minute {
		s := int(d.Seconds())
		return fmt.Sprintf("%ds", s)
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}
