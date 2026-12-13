// list and status (away-spec.md section 3).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"away/internal/args"
	"away/internal/job"
	"away/internal/log"
	"away/internal/pathutil"
	"away/internal/store"
)

// stateOrder is the display grouping order.
var stateOrder = []job.State{
	job.StateActive, job.StateBlocked, job.StateStalled,
	job.StateFailed, job.StateDone, job.StateCancelled, job.StateRejected,
}

func runList(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("list", withHelp(args.Spec{
		Shorts:    map[byte]args.Arity{'v': args.NoArg},
		ShortLong: map[byte]string{'v': "verbose"},
		Longs:     map[string]args.Arity{"json": args.NoArg, "verbose": args.NoArg},
	}), argv, "away list [-v|--verbose] [active|done|rejected|cancelled|failed|stalled|blocked] [--json]", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	jsonOut := res.Bool("json")
	verbose := res.Bool("verbose")
	var filter string
	switch len(res.Args) {
	case 0:
	case 1:
		filter = res.Args[0]
	default:
		fmt.Fprintln(errw, "usage: away list [-v|--verbose] [active|done|rejected|cancelled|failed|stalled|blocked] [--json]")
		return ExitUsage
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
		if verbose {
			vjobs, err := verboseJobs(cfg, jobs, time.Now())
			if err != nil {
				fmt.Fprintf(errw, "away list: %v\n", err)
				return ExitRejected
			}
			if err := enc.Encode(vjobs); err != nil {
				fmt.Fprintf(errw, "away list: %v\n", err)
				return ExitRejected
			}
			return ExitOK
		}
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
	level := listColorLevel(out) // D41: no color in --json (handled above)
	// D43: log-derived stats are parsed once, read-only, only for -v.
	var stats map[string]log.RunStats
	if verbose {
		if sd, err := stateDir(cfg); err == nil {
			stats, _ = log.ParseRunStats(sd) // absent logs = absent lines
		}
	}
	now := time.Now()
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
		fmt.Fprintf(out, "%s:%d\n", s, len(group))
		for _, j := range group {
			fmt.Fprintf(out, "  %s  dir=%s target=%s vars=%s",
				j.ID, colorizeDir(level, j.Dir, pathutil.ToReport(j.Dir)), j.Target, sortedVarString(j.Vars))
			if j.UI {
				fmt.Fprint(out, " ui")
			}
			if j.Reason != "" {
				fmt.Fprintf(out, " reason=%q", j.Reason)
			}
			fmt.Fprint(out, "\n")
			if verbose {
				var st *log.RunStats
				if v, ok := stats[j.ID]; ok {
					st = &v
				}
				writeVerboseBlock(out, j, st, now)
			}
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

func runStatus(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("status", withHelp(args.Spec{}), argv, "away status", errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 || len(res.Opts) > 0 {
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
	// Task section is real now (Scheduler seam, read-only); battery and
	// sleep stay wave E seams: headers with TODO markers, never fake
	// values.
	runStatusTask(cfg, out)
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
