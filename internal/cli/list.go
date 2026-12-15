// list and status (away-spec.md section 3).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"away/internal/args"
	"away/internal/job"
	"away/internal/log"
	"away/internal/pathutil"
	"away/internal/runlogs"
	"away/internal/store"
)

// stateOrder is the display grouping order.
var stateOrder = []job.State{
	job.StateActive, job.StateBlocked, job.StateStalled,
	job.StateFailed, job.StateDone, job.StateCancelled, job.StateRejected,
}

// displayGroup is one `away list` section (D42, 2026-12-13): the frozen
// active state is split at the display layer into running (State active
// AND the RunningSince crash marker set — the marker is written before a
// run and cleared after, so it is the "currently executing" signal) and
// scheduled (State active, no marker — waiting for the next idle
// window). `active` is never a group header, only a filter that shows
// both groups.
type displayGroup struct {
	name  string
	state job.State
	// running selects marker-set jobs within state (active split only;
	// false for plain states where the value is meaningless).
	running bool
}

var displayGroups = []displayGroup{
	{name: "running", state: job.StateActive, running: true},
	{name: "scheduled", state: job.StateActive},
	{name: "blocked", state: job.StateBlocked},
	{name: "stalled", state: job.StateStalled},
	{name: "failed", state: job.StateFailed},
	{name: "done", state: job.StateDone},
	{name: "cancelled", state: job.StateCancelled},
	{name: "rejected", state: job.StateRejected},
}

const listUsage = "away list [--id <id>] [-v|--verbose] [.] [running|scheduled|active|done|rejected|cancelled|failed|stalled|blocked] [--json] [--logs] [-t|--table]"

// tildeDir renders dir for the listing, with the home folder as ~. Only
// whole folder names match, ignoring case. Display only: the stored dir
// is never changed.
func tildeDir(dir, home string) string {
	shown := pathutil.ToReport(dir)
	h := strings.TrimSuffix(pathutil.ToReport(home), "/")
	if h == "" || len(shown) < len(h) || !strings.EqualFold(shown[:len(h)], h) {
		return shown
	}
	if rest := shown[len(h):]; rest == "" || rest[0] == '/' {
		return "~" + rest
	}
	return shown
}

// jobsInDir keeps the jobs whose folder is exactly dir (no subfolders),
// compared as Windows paths. The result is never nil, so --json prints [].
func jobsInDir(jobs []job.Job, dir string) []job.Job {
	here := []job.Job{}
	for _, j := range jobs {
		if pathutil.EqualFold(filepath.Clean(j.Dir), filepath.Clean(dir)) {
			here = append(here, j)
		}
	}
	return here
}

// jobsInCurrentDir loads the store and keeps the jobs whose folder is
// exactly the current working directory (the "." selector shared by
// `list .` and `logs .`), sorted by ascending id so a grouped listing
// matches runlogs.List ordering. A missing store is an empty result,
// never created state.
func jobsInCurrentDir(cfg Config) ([]job.Job, error) {
	st, err := openStore(cfg)
	if err != nil {
		return nil, err
	}
	jobs, err := st.Load()
	if err != nil {
		return nil, err
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	here := jobsInDir(jobs, wd)
	sort.Slice(here, func(i, j int) bool { return here[i].ID < here[j].ID })
	return here, nil
}

// dotJobIDs resolves the "." selector for a per-job command: the ids of
// the jobs registered for exactly the current folder (jobsInCurrentDir).
// No job there prints "away <cmd>: no job registered in <dir>" and
// returns ExitRejected; code is -1 on success.
func dotJobIDs(cfg Config, cmd string, errw io.Writer) ([]string, int) {
	here, err := jobsInCurrentDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away %s: %v\n", cmd, err)
		return nil, ExitRejected
	}
	if len(here) == 0 {
		wd, _ := os.Getwd()
		fmt.Fprintf(errw, "away %s: no job registered in %s\n", cmd, pathutil.ToReport(wd))
		return nil, ExitRejected
	}
	ids := make([]string, len(here))
	for i, j := range here {
		ids[i] = j.ID
	}
	return ids, -1
}

// filterRunLogGroups keeps only the groups whose job is in jobs (the
// shared restriction behind `list --logs .`/`<state>` and `logs -l .`);
// groups keep runlogs.List order, jobs without files never appear.
func filterRunLogGroups(groups []runlogs.JobLogs, jobs []job.Job) []runlogs.JobLogs {
	allowed := map[string]bool{}
	for _, j := range jobs {
		allowed[j.ID] = true
	}
	var kept []runlogs.JobLogs
	for _, g := range groups {
		if allowed[g.JobID] {
			kept = append(kept, g)
		}
	}
	return kept
}

// jobsByID indexes jobs for the log-listing columns (dir basename,
// target) and the directory colour key.
func jobsByID(jobs []job.Job) map[string]job.Job {
	byID := make(map[string]job.Job, len(jobs))
	for _, j := range jobs {
		byID[j.ID] = j
	}
	return byID
}

// loadJobMap reads the store without creating state and indexes jobs by
// id; a missing store is an empty map.
func loadJobMap(cfg Config) (map[string]job.Job, error) {
	st, err := openStore(cfg)
	if err != nil {
		return nil, err
	}
	jobs, err := st.Load()
	if err != nil {
		return nil, err
	}
	return jobsByID(jobs), nil
}

func runList(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("list", withHelp(args.Spec{
		Shorts:    map[byte]args.Arity{'v': args.NoArg, 't': args.NoArg},
		ShortLong: map[byte]string{'v': "verbose", 't': "table"},
		Longs:     map[string]args.Arity{"id": args.RequiredArg, "json": args.NoArg, "verbose": args.NoArg, "logs": args.NoArg, "table": args.NoArg},
	}), argv, listUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	idQuery := ""
	for _, o := range res.Opts {
		if o.Name != "id" {
			continue
		}
		if o.Value == "" {
			fmt.Fprintf(errw, "away list: --id requires a non-empty id\nusage: %s\n", listUsage)
			return ExitUsage
		}
		if idQuery != "" {
			fmt.Fprintf(errw, "away list: --id may be given only once\nusage: %s\n", listUsage)
			return ExitUsage
		}
		idQuery = o.Value
	}
	jsonOut := res.Bool("json")
	verbose := res.Bool("verbose")
	var filter string
	here := false
	for _, a := range res.Args {
		switch {
		case a == "." && !here:
			here = true
		case a != "." && filter == "":
			filter = a
		default:
			printUsage(errw, listUsage)
			return ExitUsage
		}
	}
	table := res.Bool("table")
	if table {
		for _, c := range []struct {
			on   bool
			flag string
		}{{jsonOut, "--json"}, {verbose, "-v"}, {res.Bool("logs"), "--logs"}} {
			if c.on {
				fmt.Fprintf(errw, "away list: --table cannot be combined with %s\n", c.flag)
				printUsage(errw, listUsage)
				return ExitUsage
			}
		}
	}
	detectDeadRuns(cfg)
	if res.Bool("logs") {
		// Text listing only: --json and -v are usage errors here.
		if jsonOut {
			fmt.Fprintln(errw, "away list: --logs cannot be combined with --json")
			printUsage(errw, listUsage)
			return ExitUsage
		}
		if verbose {
			fmt.Fprintln(errw, "away list: --logs cannot be combined with -v")
			printUsage(errw, listUsage)
			return ExitUsage
		}
		if filter != "" && !knownFilter(filter) {
			fmt.Fprintf(errw, "away list: unknown state %q\n", filter)
			return ExitUsage
		}
		// Unrestricted: every job directory under logs/, orphans
		// included. With `.` or a state, restrict to the matching
		// store jobs; orphans drop out.
		var restrictJobs []job.Job
		restricted := false
		if here || filter != "" || idQuery != "" {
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
			if idQuery != "" {
				jobs, err = store.FindByIDOrPrefix(jobs, idQuery)
				if err != nil {
					fmt.Fprintf(errw, "away list: %v\n", err)
					return ExitRejected
				}
			}
			if here {
				wd, err := os.Getwd()
				if err != nil {
					fmt.Fprintf(errw, "away list: %v\n", err)
					return ExitRejected
				}
				jobs = jobsInDir(jobs, wd)
			}
			if filter != "" {
				var kept []job.Job
				for _, j := range jobs {
					if jobInStateFilter(j, filter) {
						kept = append(kept, j)
					}
				}
				jobs = kept
			}
			restrictJobs, restricted = jobs, true
		}
		sd, err := stateDir(cfg)
		if err != nil {
			fmt.Fprintf(errw, "away list: %v\n", err)
			return ExitRejected
		}
		groups, err := runlogs.List(sd)
		if err != nil {
			fmt.Fprintf(errw, "away list: %v\n", err)
			return ExitRejected
		}
		var labels map[string]job.Job
		if restricted {
			groups = filterRunLogGroups(groups, restrictJobs)
			labels = jobsByID(restrictJobs)
		} else {
			labels, err = loadJobMap(cfg)
			if err != nil {
				fmt.Fprintf(errw, "away list: %v\n", err)
				return ExitRejected
			}
		}
		printRunLogGroups(out, groups, labels, false, cfgNow(cfg))
		return ExitOK
	}
	// Drift warnings are for the human text/table surfaces only (never
	// --json, which must stay valid JSON). They use the fast task probe,
	// not PowerShell, and print before any store-load error so a newer
	// store schema still explains itself.
	var drift []string
	if !jsonOut && !res.Bool("logs") {
		drift = driftWarnings(cfg)
		printDriftWarnings(out, drift)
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
	if idQuery != "" {
		jobs, err = store.FindByIDOrPrefix(jobs, idQuery)
		if err != nil {
			fmt.Fprintf(errw, "away list: %v\n", err)
			return ExitRejected
		}
	}
	if here {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(errw, "away list: %v\n", err)
			return ExitRejected
		}
		jobs = jobsInDir(jobs, wd)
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
	if filter != "" && !knownFilter(filter) {
		fmt.Fprintf(errw, "away list: unknown state %q\n", filter)
		return ExitUsage
	}
	if table {
		home, _ := os.UserHomeDir()
		return printJobTable(out, jobs, filter, here, home, listColorLevel(out))
	}
	if len(jobs) == 0 {
		if here {
			fmt.Fprintln(out, "no jobs in this folder")
		} else {
			fmt.Fprintln(out, "no jobs")
		}
		return ExitOK
	}
	shown := 0
	home, _ := os.UserHomeDir()  // unknown home = full paths
	level := listColorLevel(out) // D41: no color in --json (handled above)
	// D43: log-derived stats are parsed once, read-only, only for -v.
	var stats map[string]log.RunStats
	if verbose {
		if sd, err := stateDir(cfg); err == nil {
			stats, _ = log.ParseRunStats(sd) // absent logs = absent lines
		}
	}
	now := time.Now()
	// The listing is rendered in two passes: key/value blocks are
	// collected first so the key column width can be aligned across the
	// whole listing (owner format, 2026-12-13).
	type block struct{ lines []listKV }
	type groupOut struct {
		header string
		blocks []block
	}
	var groups []groupOut
	maxKey := 0
	maxName := 0
	for _, g := range displayGroups {
		// "active" is a filter over both halves of the split, not a
		// group name; any other filter matches its group name only.
		if filter != "" && !((filter == "active" && g.state == job.StateActive) || g.name == filter) {
			continue
		}
		var group []job.Job
		for _, j := range jobs {
			if !groupMatches(g, j) {
				continue
			}
			group = append(group, j)
		}
		if len(group) == 0 {
			continue
		}
		grp := groupOut{header: fmt.Sprintf("%s:%d", g.name, len(group))}
		if n := len(g.name); n > maxName {
			maxName = n
		}
		for _, j := range group {
			var b block
			b.lines = append(b.lines, listKV{"id", colorizeDir(level, j.Dir, j.ID)})
			head := tildeDir(j.Dir, home) +
				" target: " + j.Target + " vars: " + sortedVarString(j.Vars)
			if j.UI {
				head += " ui"
			}
			b.lines = append(b.lines, listKV{"dir", head})
			var st *log.RunStats
			if v, ok := stats[j.ID]; ok {
				st = &v
			}
			if verbose {
				b.lines = append(b.lines, verboseLines(j, st, now)...)
			} else if j.Reason != "" {
				b.lines = append(b.lines, listKV{"reason", quoteValue(j.Reason)})
			}
			for _, l := range b.lines {
				if len(l.k) > maxKey {
					maxKey = len(l.k)
				}
			}
			grp.blocks = append(grp.blocks, b)
			shown++
		}
		groups = append(groups, grp)
	}
	for _, g := range groups {
		fmt.Fprintln(out, g.header)
		// Indent the task blocks so their key colons line up with the
		// section headers' colons (owner format, 2026-12-13): the
		// widest header name sets the colon column for all items.
		pad := maxName - maxKey
		if pad < 0 {
			pad = 0
		}
		indent := strings.Repeat(" ", pad)
		for _, b := range g.blocks {
			for _, l := range b.lines {
				fmt.Fprintf(out, "%s%*s: %s\n", indent, maxKey, l.k, l.v)
			}
			fmt.Fprintln(out)
		}
	}
	if shown == 0 {
		fmt.Fprintln(out, "no jobs match")
		return ExitRejected
	}
	return ExitOK
}

// printJobTable renders `away list -t`: one header row, then one row per
// job in display-group order (state, id, dir, target, vars), columns
// padded to the longest value and two spaces apart. Only the id carries
// the job directory's palette colour; padding stays outside the colour
// codes.
func printJobTable(out io.Writer, jobs []job.Job, filter string, here bool, home string, level colorLevel) int {
	header := []string{"state", "id", "dir", "target", "vars"}
	type row struct {
		cells []string
		dir   string
	}
	var rows []row
	for _, g := range displayGroups {
		if filter != "" && !((filter == "active" && g.state == job.StateActive) || g.name == filter) {
			continue
		}
		for _, j := range jobs {
			if !groupMatches(g, j) {
				continue
			}
			vars := sortedVarString(j.Vars) // "-" when none
			rows = append(rows, row{[]string{g.name, j.ID, tildeDir(j.Dir, home), j.Target, vars}, j.Dir})
		}
	}
	if len(rows) == 0 {
		switch {
		case filter != "":
			fmt.Fprintln(out, "no jobs match")
			return ExitRejected
		case here:
			fmt.Fprintln(out, "no jobs in this folder")
		default:
			fmt.Fprintln(out, "no jobs")
		}
		return ExitOK
	}
	width := make([]int, len(header))
	for i, h := range header {
		width[i] = len(h)
	}
	for _, r := range rows {
		for i, c := range r.cells {
			if len(c) > width[i] {
				width[i] = len(c)
			}
		}
	}
	line := func(cells []string, dir string) {
		var b strings.Builder
		last := len(cells) - 1
		for i, c := range cells {
			shown := c
			if dir != "" && i == 1 {
				shown = colorizeDir(level, dir, c)
			}
			b.WriteString(shown)
			if i < last {
				b.WriteString(strings.Repeat(" ", width[i]-len(c)+2))
			}
		}
		fmt.Fprintln(out, b.String())
	}
	line(header, "")
	for _, r := range rows {
		line(r.cells, r.dir)
	}
	return ExitOK
}

// groupMatches reports whether job j belongs to display group g.
// Plain states match on state alone; the active split (D42) matches on
// the RunningSince crash marker.
func groupMatches(g displayGroup, j job.Job) bool {
	if j.State != g.state {
		return false
	}
	if g.state == job.StateActive {
		return (j.RunningSince != nil) == g.running
	}
	return true
}

// jobInStateFilter reports whether j matches the `list` state
// filter, using the same display-group split as the plain listing
// (`active` matches running and scheduled alike).
func jobInStateFilter(j job.Job, filter string) bool {
	for _, g := range displayGroups {
		if (filter == "active" && g.state == job.StateActive) || g.name == filter {
			if groupMatches(g, j) {
				return true
			}
		}
	}
	return false
}

// knownFilter accepts every display group name plus `active`, which is
// not a group header but a filter showing both running and scheduled.
func knownFilter(s string) bool {
	if s == "active" {
		return true
	}
	for _, g := range displayGroups {
		if g.name == s {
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
