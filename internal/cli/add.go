// add: admission per away-spec.md section 4, owner decisions D36/D37
// (2026-12-12): folder+Makefile check, target existence via `make -pn`,
// then count seeding from a literal `remaining` target. Variables are
// stored verbatim (D36: away cannot assume the Makefile default is
// right; arbitrary VAR=value pairs are accepted and passed on the make
// command line at run time); malformed VAR args (no `=`) are usage
// errors as before. add NEVER runs the job target (D37: a batch can
// run for hours and admission cannot wait) — the old probe path is
// gone; last_count is seeded by running the `remaining` polling target
// when the Makefile defines it as a literal, variable-free rule
// (section 4.4 status-line regex, ~60 s cap; failure or timeout means
// a count-less job, never a rejection). Resume-contract admission
// (away-agent-tasks proposal): the target `away-resume` requires a
// literal `away-remaining` rule, seeds its count from it, and is
// limited to one non-terminal job per folder.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"away/internal/args"
	"away/internal/dur"
	"away/internal/envcap"
	"away/internal/job"
	"away/internal/makefile"
	"away/internal/pathutil"
	"away/internal/power"
	"away/internal/runner"
	"away/internal/store"
	"away/internal/toolpaths"
)

// remainingCap bounds the count-seeding run of the `remaining` polling
// target (D37): a quick cap so a broken remaining rule cannot stall
// admission. A timeout or failure means no count, not a rejection.
var remainingCap = 60 * time.Second

// remainingRun runs the `remaining` target (runner.Run) behind a var
// seam so count-seeding tests can fabricate outcomes deterministically.
var remainingRun = runner.Run

// defaultMaxRunSeconds is the spec section 5 per-run cap default
// (45 minutes, D57). An explicit --timeout 0 stores 0 = no cap; unset must
// never be stored as 0.
const defaultMaxRunSeconds = 45 * 60

// addArgs is the parsed `away add` invocation.
type addArgs struct {
	ui        bool
	maxRun    string // raw --timeout value, parsed after the target is known
	maxRunSet bool   // distinguishes unset from an explicit (possibly empty or zero) value
	checker   string // --checker: status-line fallback target (TASK-355)
	target    string
	vars      map[string]string
	help      bool
}

// addSpec is the `away add` option set. Options may appear anywhere in
// argv (GNU permute style); the target and VAR=value pairs are taken
// verbatim after option parsing, and `--` terminates option scanning.
// (`=` is only special after an option name.)
func addSpec() args.Spec {
	return withHelp(args.Spec{
		Longs: map[string]args.Arity{
			"ui":      args.NoArg,
			"timeout": args.RequiredArg,
			"checker": args.RequiredArg,
		},
	})
}

// parseAddArgs splits add arguments into options, the target, and
// VAR=value pairs. A second non-var positional, or a malformed VAR
// argument is an error. A help request (-h/--help) is not an error:
// addArgs.help reports it.
func parseAddArgs(argv []string) (*addArgs, error) {
	a := &addArgs{vars: map[string]string{}}
	res, err := addSpec().Parse(argv)
	if err != nil {
		return nil, err
	}
	if res.Help() {
		a.help = true
		return a, nil
	}
	if res.Bool("ui") {
		a.ui = true
	}
	if v, ok := res.Value("timeout"); ok {
		a.maxRun, a.maxRunSet = v, true
	}
	if v, ok := res.Value("checker"); ok {
		if v == "" || strings.HasPrefix(v, "-") || strings.ContainsAny(v, " \t") {
			return nil, fmt.Errorf("invalid checker target %q", v)
		}
		a.checker = v
	}
	if len(res.Args) == 0 {
		return nil, errors.New("missing target")
	}
	a.target = res.Args[0]
	for _, v := range res.Args[1:] {
		name, value, ok := strings.Cut(v, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("invalid variable argument %q (want VAR=value)", v)
		}
		a.vars[name] = value
	}
	return a, nil
}

// resolveJobDir is unused placeholder removal; the working directory is the
// job folder.

func runAdd(ctx context.Context, cfg Config, out, errw io.Writer, argv []string) int {
	a, err := parseAddArgs(argv)
	if err != nil {
		fmt.Fprintf(errw, "away add: %v\n", err)
		fmt.Fprintln(errw, "usage: away add [--checker <target>] [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...]")
		return ExitUsage
	}
	if a.help {
		printHelp(out)
		return ExitOK
	}
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away add: %v\n", err)
		return ExitRejected
	}
	j, reason, code := admit(ctx, st, cfg, a, errw)
	if code == ExitSignal {
		fmt.Fprintln(errw, "away add: interrupted")
		return code
	}
	if code == ExitUsage {
		fmt.Fprintln(errw, "usage: away add [--checker <target>] [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...]")
		return code
	}
	if reason != "" {
		fmt.Fprintf(errw, "rejected: %s\n", reason)
		return code
	}
	// Accept (spec section 4.3 step 6): store as active; print the bare
	// id as the last line (owner rule: the e2e harness takes the last
	// hex token of the output as the job id).
	stored, _, err := st.Add(*j)
	if err != nil {
		fmt.Fprintf(errw, "away add: store: %v\n", err)
		return ExitRejected
	}
	// A re-add of a previously rejected (or finished) record keeps its
	// old state in store.Add's idempotent update; admission just passed,
	// so revive it to active (spec section 6.1: re-add after rejected).
	// store.Add likewise keeps an existing record's last_count, so a
	// fresh probe seed (D35c) that differs must be synced here too —
	// for a brand-new record Add already stored it verbatim.
	seedDiffers := j.LastCount != nil &&
		(stored.LastCount == nil || *stored.LastCount != *j.LastCount)
	envDiffers := j.EnvRef != "" && stored.EnvRef != j.EnvRef
	if stored.State != job.StateActive || seedDiffers || stored.StallTicks != 0 || envDiffers {
		if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
			for i := range cur {
				if cur[i].ID != stored.ID {
					continue
				}
				if cur[i].State != job.StateActive {
					// Revive: fresh guard state for the re-admitted job.
					cur[i].State = job.StateActive
					cur[i].Reason = ""
					cur[i].KilledBy = ""
					cur[i].RunningSince = nil
					cur[i].RunPID = 0
					cur[i].ConsecutiveTimeouts = 0
					// Revive on re-add resets all six stop counters
					// (TASK-317, D59).
					cur[i].Aborts = 0
					cur[i].LastAbort = nil
					cur[i].LastAbortCause = ""
					cur[i].BatteryStops = 0
					cur[i].ActivityStops = 0
					cur[i].CapKills = 0
				}
				cur[i].StallTicks = 0 // D61: re-adding resets stall ticks
				if j.EnvRef != "" {
					cur[i].EnvRef = j.EnvRef // re-add captures the current environment
				}
				if j.LastCount != nil {
					c := *j.LastCount
					cur[i].LastCount = &c
				}
				store.ApplyState(&cur[i], nowUTC())
				break
			}
			return cur, nil
		}); err != nil {
			fmt.Fprintf(errw, "away add: store: %v\n", err)
			return ExitRejected
		}
	}
	fmt.Fprintf(out, "accepted %s (%s)\n", pathutil.ToReport(stored.Shown()), stored.Target)
	fmt.Fprintln(out, stored.ID)
	return ExitOK
}

// interrupted reports whether ctx was cancelled (in the binary, Ctrl-C
// via the signal context wired in cmd/away).
func interrupted(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled)
}

// admit runs the admission steps in order. On rejection it writes a
// rejected record when a folder+target identity exists, and returns the
// reason plus an exit code. On acceptance it returns the job (state unset;
// store.Add assigns active) with an empty reason.
func admit(ctx context.Context, st *store.Store, cfg Config, a *addArgs, errw io.Writer) (*job.Job, string, int) {
	j := &job.Job{Target: a.target, Vars: a.vars, UI: a.ui, Checker: a.checker}

	// --timeout must parse before anything expensive runs (usage error,
	// not a rejection: it is not a property of the job folder). Unset
	// stores the 45m spec default; an explicit 0/0s stores 0 = no cap;
	// an explicit empty or unparseable value is a usage error.
	maxRun := dur.Duration{Seconds: defaultMaxRunSeconds}
	if a.maxRunSet {
		d, err := dur.Parse(a.maxRun)
		if err != nil {
			return nil, "", ExitUsage
		}
		maxRun = d
	}
	j.MaxRun = maxRun

	// fail rejects with a persisted record unless the invocation was
	// interrupted (Ctrl-C): an interrupt exits 130 and persists nothing.
	fail := func(reason string, code int) (*job.Job, string, int) {
		if interrupted(ctx) {
			return nil, "", ExitSignal
		}
		return nil, rejectReason(st, j, reason), code
	}
	if interrupted(ctx) {
		return nil, "", ExitSignal
	}

	// Step 1: folder exists and contains a Makefile. away is always run
	// inside the job folder (spec section 1), so the folder is the
	// process working directory.
	folder := cfg.WorkDir
	if folder == "" {
		var err error
		folder, err = os.Getwd()
		if err != nil {
			return fail(fmt.Sprintf("cannot determine the working directory: %v", err), ExitRejected)
		}
	}
	if nfolder, err := pathutil.Normalize(folder); err == nil {
		folder = nfolder
	}
	// Links are resolved once, here: the job, its id, its lock and make's
	// working directory use the real folder; messages show the user's path.
	j.ShownDir = folder
	folder = pathutil.Resolve(folder)
	j.Dir = folder

	// Long paths WARN, never reject (owner rule / spec section 4.3 step
	// 3). Emitted early so the warning survives a later step's failure.
	if w, warn := pathutil.LongPathWarning(folder); warn {
		fmt.Fprintf(errw, "warning: %s\n", w)
	}

	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return fail(fmt.Sprintf("folder does not exist: %s", pathutil.ToReport(folder)), ExitRejected)
	}
	if _, err := makefile.FindMakefile(folder); err != nil {
		return fail("no Makefile in folder (looked for GNUmakefile, makefile, Makefile)", ExitRejected)
	}

	// D36: user variables are stored verbatim (only DRY is stripped,
	// spec section 4.1: DRY is never stored). No Makefile-spelling
	// normalization and no unknown-variable rejection: away cannot
	// assume the Makefile default is right, and make receives the vars
	// on its command line at run time (spec section 5).
	j.Vars = userVars(a.vars)

	// Step 2 (owner order): target existence via make -pn, classified by
	// exit code only. Reject only when the target does not exist (D37
	// step 1); the job's own target is never run here (D37 step 3).
	// Make resolution (TASK-332/333): the tier-1 config list wins,
	// then PATH, then built-in known locations. "" keeps the makefile
	// package's own default resolution when nothing hits.
	makeExe := toolpaths.Lookup("make", cfg.toolConfig, nil)
	exists, err := checkTargetWith(ctx, cfg.MakeRunner, folder, makeExe, a.target)
	if err != nil {
		return fail(fmt.Sprintf("target check failed: %v", err), ExitRejected)
	}
	if !exists {
		return fail(fmt.Sprintf("target %q has no rule in the Makefile", a.target), ExitRejected)
	}

	if a.checker != "" {
		cexists, err := checkTargetWith(ctx, cfg.MakeRunner, folder, makeExe, a.checker)
		if err != nil {
			return fail(fmt.Sprintf("checker check failed: %v", err), ExitRejected)
		}
		if !cexists {
			return fail(fmt.Sprintf("checker target %q has no rule in the Makefile", a.checker), ExitRejected)
		}
	}

	// Warn when the target has a wet/dry switch in its recipe (via
	// Makefile knobs named wet or dry) but the job is added without
	// either wet=1 or dry=0. A dry-gated target would otherwise be
	// scheduled to do nothing every run.
	if hasWetDryKnob(folder, a.target) && !wetDryEnabled(a.vars) {
		fmt.Fprintf(errw, "warning: target %q has a wet/dry switch but was added without wet=1 or dry=0; it may run dry\n", a.target)
	}

	// Resume contract: one away-resume job per folder (away-agent-tasks
	// proposal, PM decision). A second away-resume for the same
	// normalized dir is refused while another is not in a terminal
	// state (a done/failed/cancelled/rejected away-resume does not
	// block a fresh one). Checked before the seeding run so a refused
	// add never pays the 60 s cap. Same refusal style as the other
	// admission steps.
	if a.target == "away-resume" {
		cur, conflict, err := activeResume(st, folder)
		if err != nil {
			return fail(fmt.Sprintf("cannot check for an existing away-resume job: %v", err), ExitRejected)
		}
		if conflict {
			return fail(fmt.Sprintf("an away-resume job is already %s in this folder (id %s); cancel or wait for it before adding another", cur.State, cur.ID), ExitRejected)
		}
	}

	// D37 step 2 (count seeding, keeping D35c's spirit): when the
	// Makefile defines a literal `remaining` polling target, run it
	// (cheap, no batch work) and seed last_count from its count via the
	// full section 4.4 status-line regex. No remaining target, a failed
	// run, or a timeout leaves the job count-less (last_count nil) —
	// never a rejection.
	//
	// away-resume (resume contract, away-agent-tasks proposal): the
	// contract requires a literal `away-remaining` rule; its absence is
	// a rejection naming the missing target, and the count is seeded
	// from `away-remaining` under the same cap and count-less rules.
	// Every other target keeps today's behaviour.
	seed := "remaining"
	if a.target == "away-resume" {
		if !remainingTargetIsLiteral(folder, "away-remaining") {
			return fail("no literal away-remaining: rule in the Makefile (the away-resume contract requires a literal, variable-free away-remaining target)", ExitRejected)
		}
		seed = "away-remaining"
	}
	if c, ok := remainingCount(ctx, folder, seed, cfg.toolConfig, cfg.SeedRunner); ok {
		j.LastCount = &c
	}
	if interrupted(ctx) {
		return nil, "", ExitSignal
	}

	// TASK-355: the target (or its checker) must print the status line.
	// A missing line is a warning, never a rejection.
	if !statusLineAvailable(ctx, folder, makeExe, cfg.toolConfig, cfg.MakeRunner, cfg.SeedRunner, j) {
		fmt.Fprintf(errw, "warning: no status line found: neither %s shows \"remaining work = yes|no\"; the job will stay scheduled without one\n", targetsTried(j))
		if st != nil && st.Logger != nil {
			st.Logger.Log("add_no_status_line", "", job.KV{Key: "target", Value: j.Target})
		}
	}
	if interrupted(ctx) {
		return nil, "", ExitSignal
	}

	// --timeout already validated above.

	// Spec 4.3 step 4 / 7.2 (TASK-381): power and sleep warnings never
	// reject the add. Query failures stay silent here.
	warnAddPowerAndSleep(cfg, errw)

	// D5/D7: capture PATH, the resolved make path and the scrubbed
	// environment in a shared sidecar under <state>/env; runs replay it.
	stateDir := ""
	if st != nil {
		stateDir = st.Dir
	}
	ref, err := envcap.Save(stateDir, envcap.CaptureFrom(nil, makeExe))
	if err != nil {
		return fail(fmt.Sprintf("cannot store environment capture: %v", err), ExitRejected)
	}
	j.EnvRef = ref

	return j, "", ExitOK
}

// warnAddPowerAndSleep emits the add-time power and sleep warnings
// (away-spec.md section 4.3 step 4 and 7.2). It never returns an error
// and never rejects the add.
func warnAddPowerAndSleep(cfg Config, errw io.Writer) {
	pc := cfg.Power
	if pc == nil {
		pc = newPowerSource()
	}
	if ps, err := pc.Status(); err == nil && !ps.OnAC && !ps.Unknown {
		if ps.Charging {
			fmt.Fprintf(errw, "warning: power source is battery (charging, %d%%); a run may stop if unplugged and battery drops below %d%%\n", ps.Percent, power.BatteryStopPercent)
		} else {
			fmt.Fprintf(errw, "warning: power source is battery (%d%%); new runs need at least %d%% battery and stop below %d%%\n", ps.Percent, power.BatteryStartPercent, power.BatteryStopPercent)
		}
	}
	sleepFn := cfg.Sleep
	if sleepFn == nil {
		sleepFn = power.Sleep
	}
	if ss, err := sleepFn(); err == nil && ss.SleepEnabled() {
		fmt.Fprintf(errw, "warning: sleep is enabled (AC standby %ds, DC standby %ds); a running job may pause while asleep\n", ss.ACStandbySeconds, ss.DCStandbySeconds)
	}
}

// statusDryRunner is the make runner for the `make -n` status-line check;
// nil means the real one. A seam for tests.
var statusDryRunner makefile.Runner

// targetsTried names the targets the status-line check looked at.
func targetsTried(j *job.Job) string {
	if j.Checker != "" {
		return fmt.Sprintf("%q nor its checker %q", j.Target, j.Checker)
	}
	return fmt.Sprintf("%q", j.Target)
}

// statusLineAvailable implements the TASK-355 admission check: `make -n
// <target> <vars>` must show a status-line recipe (recursive make lines
// included); failing that, the checker target is run for real and its
// status line parsed. Check failures other than a missing line (make
// cannot start, interrupt) count as available: they warn nowhere.
func statusLineAvailable(ctx context.Context, folder, makeExe string, toolConfig map[string][]string, makeRunner makefile.Runner, seedRunner func(context.Context, runner.Options) (runner.RunResult, error), j *job.Job) bool {
	vars := runner.SortedVars(j.Vars)
	dry := statusDryRunner
	if makeRunner != nil {
		dry = makeRunner
	}
	shows, err := makefile.ShowsStatusLine(ctx, folder, makeExe, j.Target, vars, dry)
	if err != nil || shows {
		return true
	}
	if j.Checker == "" {
		return false
	}
	run := seedRunner
	if run == nil {
		run = remainingRun
	}
	res, err := run(ctx, runner.Options{
		Dir:        folder,
		Target:     j.Checker,
		Vars:       vars,
		Cap:        checkerCap,
		ToolConfig: toolConfig,
	})
	if err != nil {
		return true
	}
	if res.Killed || res.KilledBy != "" {
		return false
	}
	return res.Remaining != "unknown"
}

// checkTargetWith runs makefile.CheckTarget through r when a test seam
// supplies one, else through the real make process.
func checkTargetWith(ctx context.Context, r makefile.Runner, folder, makeExe, target string) (bool, error) {
	if r != nil {
		return makefile.CheckTargetWithRunner(ctx, folder, makeExe, target, r)
	}
	return makefile.CheckTarget(ctx, folder, makeExe, target)
}

// checkerCap bounds the admission run of the checker target.
var checkerCap = 2 * time.Minute

// activeResume reports whether the store already holds a non-terminal
// (active, stalled or blocked) away-resume job for the folder, and
// returns that record. A store that cannot be loaded is an error, not
// "no conflict": the one-per-folder guarantee must not silently
// disappear on a corrupt store.
func activeResume(st *store.Store, folder string) (job.Job, bool, error) {
	jobs, err := st.Load()
	if err != nil {
		return job.Job{}, false, err
	}
	for _, cur := range jobs {
		if cur.Target == "away-resume" && store.InDir(cur, folder) && !cur.State.Terminal() {
			return cur, true, nil
		}
	}
	return job.Job{}, false, nil
}

// hasWetDryKnob reports whether the target is gated by a wet/dry switch:
// its rule, recipe or a prerequisite references a wet or dry variable
// directly or through a Makefile variable definition.
func hasWetDryKnob(folder, target string) bool {
	return makefile.TargetUsesWetDry(folder, target)
}

// wetDryEnabled reports whether the invocation explicitly turns the
// target wet: wet=1 or dry=0 (exact make assignments).
func wetDryEnabled(vars map[string]string) bool {
	for k, v := range vars {
		if k == "wet" && v == "1" {
			return true
		}
		if k == "dry" && v == "0" {
			return true
		}
	}
	return false
}

// userVars returns a copy of the parsed VAR=value pairs with DRY (any
// case) removed, except dry=0 which is the explicit wet switch some
// targets expect. Everything else is kept verbatim (D36).
func userVars(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if makefile.IsDryName(k) && v != "0" {
			continue
		}
		out[k] = v
	}
	return out
}

// remainingTargetIsLiteral reports whether one of the Makefile-set files
// defines a literal, variable-free `name` rule (a column-0
// `name:` line, recipes and comments excluded). D37 step 2 guards
// the seeding run against targets that only exist through variable
// expansion or pattern rules, which away cannot invoke safely bare.
// Includes are not followed (documented makefile-package limitation);
// a false negative only costs the count, a false positive is caught by
// the run below failing (also count-less).
func remainingTargetIsLiteral(folder, name string) bool {
	ruleRe := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `\s*:`)
	for _, mf := range makefile.MakefileNames {
		data, err := os.ReadFile(filepath.Join(folder, mf)) //nolint:gosec // fixed names joined to the job folder
		if err != nil {
			continue
		}
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSuffix(raw, "\r")
			if strings.HasPrefix(line, "\t") {
				continue // recipe line
			}
			if idx := strings.Index(line, "#"); idx >= 0 {
				line = line[:idx]
			}
			if ruleRe.MatchString(line) {
				return true
			}
		}
	}
	return false
}

// remainingCount runs the `seed` polling target and returns its
// count. Any failure — make could not start, the run failed, it was
// killed by the ~60 s cap, or no status line printed — is count-less
// (ok=false), never an error and never a rejection (D37 step 2).
func remainingCount(ctx context.Context, folder, seed string, toolConfig map[string][]string, seedRunner func(context.Context, runner.Options) (runner.RunResult, error)) (int, bool) {
	if !remainingTargetIsLiteral(folder, seed) {
		return 0, false
	}
	run := seedRunner
	if run == nil {
		run = remainingRun
	}
	res, err := run(ctx, runner.Options{
		Dir:        folder,
		Target:     seed,
		Cap:        remainingCap,
		ToolConfig: toolConfig,
	})
	if err != nil {
		return 0, false
	}
	if res.KilledBy == runner.KilledByCap || res.Killed {
		return 0, false
	}
	if res.Count != nil {
		return *res.Count, true
	}
	return 0, false
}

// rejectReason stores a rejected record for the identity (best effort: a
// store failure must not mask the rejection reason) and returns the reason.
//
// store.Add alone does not transition an existing record (it updates only
// UI/MaxRun and keeps state), so after Add the record is transitioned to
// rejected — state, reason, and Finished via store.ApplyState — in one
// locked Update whether it already existed or was just inserted. That
// makes a re-add of an active job whose probe now fails land as rejected
// with the new reason, and a repeat rejection update the reason, instead
// of leaving the old state/reason in place.
func rejectReason(st *store.Store, j *job.Job, reason string) string {
	rec := *j
	rec.State = job.StateRejected
	rec.Reason = reason
	if rec.Dir != "" {
		if stored, _, err := st.Add(rec); err == nil {
			_ = st.Update(func(cur []job.Job) ([]job.Job, error) {
				for i := range cur {
					if cur[i].ID == stored.ID {
						cur[i].State = job.StateRejected
						cur[i].Reason = reason
						store.ApplyState(&cur[i], nowUTC())
						break
					}
				}
				return cur, nil
			})
		}
	}
	return reason
}

// sortedVarString renders vars for list output.
func sortedVarString(vars map[string]string) string {
	if len(vars) == 0 {
		return "-"
	}
	names := make([]string, 0, len(vars))
	for k := range vars {
		names = append(names, k)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = k + "=" + vars[k]
	}
	return strings.Join(parts, " ")
}
