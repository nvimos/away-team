// Verbose stats for `away list -v` (decision D43): a per-job stats block
// derived from the existing job record (internal/job is not edited) plus
// read-only parsing of away.log and its rotated siblings.
package cli

import (
	"fmt"
	"io"
	"time"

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
	v.RemainingPollingRule = j.Dir != "" && remainingTargetIsLiteral(j.Dir)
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

// writeVerboseBlock prints the indented stats block under one job entry.
// Lines for absent data are omitted, not zeroed (D43).
func writeVerboseBlock(out io.Writer, j job.Job, stats *log.RunStats, now time.Time) {
	const p = "      " // job entries print at two spaces
	if s := localStamp(j.LastRun); s != "" {
		fmt.Fprintf(out, "%slast run: %s (local)\n", p, s)
	}
	if s := localStamp(j.Finished); s != "" {
		fmt.Fprintf(out, "%sfinished: %s (local)\n", p, s)
	}
	fmt.Fprintf(out, "%screated: %s (local)  age: %s\n", p,
		j.Created.Local().Format("2006-01-02 15:04:05"), humanAge(now.Sub(j.Created)))
	if j.LastCount != nil {
		line := fmt.Sprintf("%sremaining: %d", p, *j.LastCount)
		if j.Dir != "" && remainingTargetIsLiteral(j.Dir) {
			line += "  (variable-free `remaining:` polling rule present)"
		}
		fmt.Fprintln(out, line)
	}
	if j.StallTicks != 0 {
		fmt.Fprintf(out, "%sstall ticks: %d\n", p, j.StallTicks)
	}
	if j.ConsecutiveTimeouts != 0 {
		fmt.Fprintf(out, "%sconsecutive cap-timeouts: %d\n", p, j.ConsecutiveTimeouts)
	}
	if j.KilledBy != "" {
		fmt.Fprintf(out, "%skilled by: %s\n", p, j.KilledBy)
	}
	if j.LastError != "" {
		fmt.Fprintf(out, "%slast error: %q\n", p, j.LastError)
	}
	if j.Reason != "" {
		fmt.Fprintf(out, "%sreason: %q\n", p, j.Reason)
	}
	if stats != nil && stats.HasDuration {
		fmt.Fprintf(out, "%slast run duration: %s\n", p, stats.Duration)
	}
	if stats != nil {
		fmt.Fprintf(out, "%sruns in retained logs: %d (older runs rotate away)\n", p, stats.Runs)
	}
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
