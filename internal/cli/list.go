// list and status (away-spec.md section 3).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/store"
)

// stateOrder is the display grouping order.
var stateOrder = []job.State{
	job.StateActive, job.StateBlocked, job.StateStalled,
	job.StateFailed, job.StateDone, job.StateCancelled, job.StateRejected,
}

func runList(cfg Config, out, errw io.Writer, args []string) int {
	jsonOut := false
	var filter string
	for _, a := range args {
		switch {
		case a == "--json":
			jsonOut = true
		case strings.HasPrefix(a, "--"):
			fmt.Fprintf(errw, "away list: unknown flag %q\n", a)
			return ExitUsage
		case filter == "":
			filter = a
		default:
			fmt.Fprintln(errw, "usage: away list [active|done|rejected|cancelled|failed|stalled|blocked] [--json]")
			return ExitUsage
		}
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away list: %v\n", err)
		return ExitRejected
	}
	jobs, err := st.Load()
	if err != nil {
		fmt.Fprintf(errw, "away list: %v\n", err)
		return ExitRejected
	}
	if jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(jobs); err != nil {
			fmt.Fprintf(errw, "away list: %v\n", err)
			return ExitRejected
		}
		return ExitOK
	}
	if filter != "" && !knownState(filter) {
		fmt.Fprintf(errw, "away list: unknown state %q\n", filter)
		return ExitUsage
	}
	if len(jobs) == 0 {
		fmt.Fprintln(out, "no jobs")
		return ExitOK
	}
	shown := 0
	for _, s := range stateOrder {
		if filter != "" && string(s) != filter {
			continue
		}
		var group []job.Job
		for _, j := range jobs {
			if j.State == s {
				group = append(group, j)
			}
		}
		if len(group) == 0 {
			continue
		}
		fmt.Fprintf(out, "%s (%d)\n", s, len(group))
		for _, j := range group {
			fmt.Fprintf(out, "  %s  dir=%s target=%s vars=%s",
				j.ID, pathutil.ToReport(j.Dir), j.Target, sortedVarString(j.Vars))
			if j.UI {
				fmt.Fprint(out, " ui")
			}
			if j.Reason != "" {
				fmt.Fprintf(out, " reason=%q", j.Reason)
			}
			fmt.Fprint(out, "\n")
			shown++
		}
	}
	if shown == 0 {
		fmt.Fprintln(out, "no jobs match")
		return ExitRejected
	}
	return ExitOK
}

func knownState(s string) bool {
	for _, st := range stateOrder {
		if string(st) == s {
			return true
		}
	}
	return false
}

func runStatus(cfg Config, out, errw io.Writer, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(errw, "usage: away status")
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away status: %v\n", err)
		return ExitRejected
	}
	jobs, err := st.Load()
	if err != nil {
		fmt.Fprintf(errw, "away status: %v\n", err)
		return ExitRejected
	}
	counts := map[job.State]int{}
	for _, j := range jobs {
		counts[j.State]++
	}
	fmt.Fprintln(out, "jobs:")
	for _, s := range stateOrder {
		if counts[s] > 0 {
			fmt.Fprintf(out, "  %-9s %d\n", s, counts[s])
		}
	}
	if len(jobs) == 0 {
		fmt.Fprintln(out, "  none")
	}
	// Wave D/E seams: real data arrives with the scheduler and power
	// packages. Print the section headers with TODO markers, never fake
	// values.
	fmt.Fprintln(out, "task:   TODO (wave D: scheduled task state via the Scheduler seam)")
	fmt.Fprintln(out, "battery: TODO (wave E: power checks via the PowerChecker seam)")
	fmt.Fprintln(out, "sleep:  TODO (wave E: sleep/wake warnings)")
	return ExitOK
}

// resolvedStateOf is a small helper for tests and cancel flows.
func findJob(st *store.Store, prefix string) (job.Job, error) {
	jobs, err := st.Load()
	if err != nil {
		return job.Job{}, err
	}
	m, err := store.FindByIDOrPrefix(jobs, prefix)
	if err != nil {
		return job.Job{}, err
	}
	return m[0], nil
}
