// Package deadrun detects jobs whose run process died mid-recipe and left
// the crash marker (running_since/run_pid) behind (TASK-364). Detection
// uses the recorded pid's liveness and process start time (a reused pid is
// not the run), falling back to a footerless run log when no pid was
// recorded. A detected dead run is marked failed, the marker cleared and
// the run log closed with a died footer.
package deadrun

import (
	"fmt"
	"os"
	"time"

	"away/internal/job"
	"away/internal/runlogs"
	"away/internal/store"
)

// reusedSlack tolerates clock rounding between the recorded start marker
// and the OS process creation time.
const reusedSlack = 2 * time.Second

// Detect scans st for dead running markers, mutates them to failed and
// appends a died footer to their run log. logf may be nil. Returns the
// number of jobs marked failed.
func Detect(st *store.Store, now time.Time, logf func(event, id string, kv ...job.KV)) (int, error) {
	jobs, err := st.Load()
	if err != nil {
		return 0, err
	}
	hasMarker := false
	for _, j := range jobs {
		if j.RunningSince != nil {
			hasMarker = true
			break
		}
	}
	if !hasMarker {
		return 0, nil
	}
	fixed := 0
	err = st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			j := &cur[i]
			if j.RunningSince == nil {
				continue
			}
			reason := deadReason(j, st)
			if reason == "" {
				continue
			}
			if j.LastRunLog != "" {
				_ = runlogs.AppendDiedFooter(st.Dir, j.LastRunLog, now, reason)
			}
			from := j.State
			oldPID := j.RunPID
			j.State = job.StateFailed
			j.Reason = "run died: " + reason
			j.LastError = "run died: " + reason
			j.RunningSince = nil
			j.RunPID = 0
			store.ApplyState(j, now)
			fixed++
			if logf != nil {
				logf("run_died", j.ID,
					job.KV{Key: "from", Value: string(from)},
					job.KV{Key: "reason", Value: reason},
					job.KV{Key: "pid", Value: fmt.Sprint(oldPID)})
			}
		}
		return cur, nil
	})
	if err != nil {
		return 0, err
	}
	return fixed, nil
}

func deadReason(j *job.Job, st *store.Store) string {
	if j.RunPID > 0 {
		if !st.PIDAlive(j.RunPID, 0) {
			return fmt.Sprintf("pid %d is gone", j.RunPID)
		}
		if start, ok := store.ProcessStartTime(j.RunPID); ok && start.After(j.RunningSince.Add(reusedSlack)) {
			return fmt.Sprintf("pid %d was reused", j.RunPID)
		}
		return ""
	}
	// No pid recorded (markers written by older builds): rely on the
	// run log having no footer. Markers without a log (tests, legacy)
	// keep the old age-based reap path.
	if j.LastRunLog != "" {
		path, err := runlogs.Resolve(st.Dir, j.LastRunLog)
		if err != nil {
			return ""
		}
		if !runlogs.HasFooter(path) {
			return "no recorded pid and the run log has no footer"
		}
		if _, err := os.Stat(path); err == nil {
			return ""
		}
	}
	return ""
}
