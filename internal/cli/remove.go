// remove (owner decision D40, 2026-12-12): delete job records from the
// store — the opposite of add. Deletion is permanent: records vanish,
// they are not moved to another state. A live run (running_since set AND
// run_pid alive) must be cancelled first, never deleted. D42
// (2026-12-13) splits the active selector: --running targets active jobs
// with the crash marker (for stale markers after a crash), --scheduled
// active jobs without it; --active still means both.
package cli

import (
	"fmt"
	"io"
	"os"
	"sort"

	"away/internal/args"
	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/store"
)

var removeUsage = stackUsage(
	usageForm{head: "away remove [--id <id>] [--rejected] [--failed] [--cancelled] [--stalled] [--active|--running|--scheduled|--all]"},
	usageForm{head: "away remove ."},
)

// runRemove implements `away remove`. Flags: --id <id>, --rejected,
// --failed, --cancelled, --stalled, --active, --running, --scheduled,
// --all; state flags may combine and --all overrides them. --id picks
// one job (exact id or unique prefix) and may repeat; it cannot be
// combined with state flags. The positional "." selects every job
// tied to the current folder (exact folder, via jobsInDir) and cannot
// be combined with other selection flags. --running selects active
// jobs with the RunningSince crash marker; --scheduled active jobs
// without it; --active both. With no selector: usage error (exit 2)
// naming the required flags.
func runRemove(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("remove", withHelp(args.Spec{
		Longs: map[string]args.Arity{
			"id":        args.RequiredArg,
			"rejected":  args.NoArg,
			"cancelled": args.NoArg,
			"stalled":   args.NoArg,
			"active":    args.NoArg,
			"running":   args.NoArg,
			"scheduled": args.NoArg,
			"all":       args.NoArg,
			"failed":    args.NoArg,
		},
	}), argv, removeUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 {
		if res.Args[0] != "." {
			fmt.Fprintf(errw, "away remove: unexpected argument %q\n", res.Args[0])
			printUsage(errw, removeUsage)
			return ExitUsage
		}
		if len(res.Args) > 1 {
			fmt.Fprintf(errw, "away remove: unexpected argument %q\n", res.Args[1])
			printUsage(errw, removeUsage)
			return ExitUsage
		}
	}
	folder := len(res.Args) == 1
	var ids []string
	for _, o := range res.Opts {
		if o.Name != "id" {
			continue
		}
		if o.Value == "" {
			fmt.Fprintln(errw, "away remove: --id requires a non-empty id")
			printUsage(errw, removeUsage)
			return ExitUsage
		}
		ids = append(ids, o.Value)
	}
	all := res.Bool("all")
	markerFlags := res.Bool("running") || res.Bool("scheduled")
	states := map[job.State]bool{}
	if res.Bool("rejected") {
		states[job.StateRejected] = true
	}
	if res.Bool("failed") {
		states[job.StateFailed] = true
	}
	if res.Bool("cancelled") {
		states[job.StateCancelled] = true
	}
	if res.Bool("stalled") {
		states[job.StateStalled] = true
	}
	if res.Bool("active") {
		states[job.StateActive] = true
	}
	if len(ids) > 0 && (all || len(states) > 0 || markerFlags) {
		fmt.Fprintln(errw, "away remove: --id cannot be combined with other selection flags")
		printUsage(errw, removeUsage)
		return ExitUsage
	}
	if folder && (len(ids) > 0 || all || len(states) > 0 || markerFlags) {
		fmt.Fprintln(errw, "away remove: . cannot be combined with other selection flags")
		printUsage(errw, removeUsage)
		return ExitUsage
	}
	if len(ids) == 0 && !all && len(states) == 0 && !markerFlags && !folder {
		fmt.Fprintf(errw, "away remove: pick what to remove: --id <id>, --rejected, --failed, --cancelled, --stalled, --active, --running, --scheduled, --all, or . (removing active jobs must be deliberate)\n")
		printUsage(errw, removeUsage)
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away remove: %v\n", err)
		return ExitRejected
	}
	jobs, lerr := st.Load()
	if lerr != nil {
		fmt.Fprintf(errw, "away remove: %v\n", lerr)
		return ExitRejected
	}
	var byID map[string]bool
	if len(ids) > 0 {
		byID = map[string]bool{}
		for _, q := range ids {
			found, ferr := store.FindByIDOrPrefix(jobs, q)
			if ferr != nil {
				fmt.Fprintf(errw, "away remove: %v\n", ferr)
				return ExitRejected
			}
			for _, j := range found {
				byID[j.ID] = true
			}
		}
	}
	var folderIDs map[string]bool
	if folder {
		wd, werr := os.Getwd()
		if werr != nil {
			fmt.Fprintf(errw, "away remove: %v\n", werr)
			return ExitRejected
		}
		folderIDs = map[string]bool{}
		for _, j := range jobsInDir(jobs, wd) {
			folderIDs[j.ID] = true
		}
	}
	// --all overrides the individual state flags.
	if all {
		states = nil
	}
	// match selects what this invocation would delete.
	match := func(j job.Job) bool {
		if folder {
			return folderIDs[j.ID]
		}
		if byID != nil {
			return byID[j.ID]
		}
		if all {
			return true
		}
		if states[j.State] {
			return true
		}
		if j.State != job.StateActive {
			return false
		}
		if res.Bool("running") {
			return j.RunningSince != nil
		}
		if res.Bool("scheduled") {
			return j.RunningSince == nil
		}
		return false
	}
	// Live-run guard (D40, refined by D42): a job whose RunPID is still
	// alive is refused (exit 2, naming the id) — delete its record only
	// after cancel. --running exists for the stale-marker case: a
	// marker with a dead or gone PID (crash residue) is removable.
	for _, j := range jobs {
		if j.RunningSince != nil && match(j) && st.PIDAlive(j.RunPID, 0) {
			fmt.Fprintf(errw, "away remove: job %s is running (dir %s); cancel it first, then remove (a stale marker after a crash can be cleared with --running)\n", j.ID, pathutil.ToReport(j.Shown()))
			return ExitUsage
		}
	}
	removed, err := st.Delete(match)
	if err != nil {
		fmt.Fprintf(errw, "away remove: %v\n", err)
		return ExitRejected
	}
	// Deterministic output order: store order is id-sorted after save,
	// but sort the removed slice anyway so the summary never depends on
	// the predicate evaluation order.
	sort.Slice(removed, func(i, k int) bool { return removed[i].ID < removed[k].ID })
	perState := map[job.State]int{}
	for _, j := range removed {
		perState[j.State]++
		fmt.Fprintf(out, "removed %s  dir=%s  target=%s\n", j.ID, pathutil.ToReport(j.Shown()), j.Target)
	}
	if len(removed) == 0 {
		fmt.Fprintln(out, "removed 0")
		return ExitOK
	}
	fmt.Fprintf(out, "removed %d%s\n", len(removed), perStateSummary(perState))
	return ExitOK
}

// perStateSummary renders " (rejected:2, cancelled:1)" in the fixed
// stateOrder display order.
func perStateSummary(counts map[job.State]int) string {
	s := ""
	for _, st := range stateOrder {
		if counts[st] > 0 {
			s += fmt.Sprintf(", %s:%d", st, counts[st])
		}
	}
	if s == "" {
		return ""
	}
	return " (" + s[2:] + ")"
}
