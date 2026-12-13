// remove (owner decision D40, 2026-12-12): delete job records from the
// store — the opposite of add. Deletion is permanent: records vanish,
// they are not moved to another state. A live run (running_since set)
// must be cancelled first, never deleted.
package cli

import (
	"fmt"
	"io"
	"sort"

	"away/internal/args"
	"away/internal/job"
	"away/internal/pathutil"
)

const removeUsage = "away remove --rejected | --cancelled | --active | --all"

// runRemove implements `away remove`. Flags: --rejected, --cancelled,
// --active, --all; several may combine, --all overrides the others.
// With no state flag: usage error (exit 2) naming a required flag.
func runRemove(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("remove", withHelp(args.Spec{
		Longs: map[string]args.Arity{
			"rejected":  args.NoArg,
			"cancelled": args.NoArg,
			"active":    args.NoArg,
			"all":       args.NoArg,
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
		fmt.Fprintf(errw, "away remove: unexpected argument %q\nusage: %s\n", res.Args[0], removeUsage)
		return ExitUsage
	}
	all := res.Bool("all")
	states := map[job.State]bool{}
	if res.Bool("rejected") {
		states[job.StateRejected] = true
	}
	if res.Bool("cancelled") {
		states[job.StateCancelled] = true
	}
	if res.Bool("active") {
		states[job.StateActive] = true
	}
	if !all && len(states) == 0 {
		fmt.Fprintf(errw, "away remove: pick what to remove: --rejected, --cancelled, --active, or --all (removing active jobs must be deliberate)\n")
		fmt.Fprintln(errw, "usage: "+removeUsage)
		return ExitUsage
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away remove: %v\n", err)
		return ExitRejected
	}
	// Refuse live runs up front (exit 2, naming the id): a running job
	// must be cancelled first, not deleted. A live run is an active job
	// with the running_since crash marker still set (the frozen job
	// contract has no separate running state). Only jobs the invocation
	// would delete trigger the refusal.
	jobs, lerr := st.Load()
	if lerr != nil {
		fmt.Fprintf(errw, "away remove: %v\n", lerr)
		return ExitRejected
	}
	if all {
		// --all overrides the individual state flags.
		states = nil
	}
	for _, j := range jobs {
		if j.RunningSince != nil && (all || states[j.State]) {
			fmt.Fprintf(errw, "away remove: job %s is running (dir %s); cancel it first, then remove\n", j.ID, pathutil.ToReport(j.Dir))
			return ExitUsage
		}
	}
	match := func(j job.Job) bool {
		if all {
			return true
		}
		return states[j.State]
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
		fmt.Fprintf(out, "removed %s  dir=%s  target=%s\n", j.ID, pathutil.ToReport(j.Dir), j.Target)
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
