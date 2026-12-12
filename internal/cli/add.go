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
// a count-less job, never a rejection).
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
	"away/internal/job"
	"away/internal/makefile"
	"away/internal/pathutil"
	"away/internal/runner"
	"away/internal/store"
)

// remainingCap bounds the count-seeding run of the `remaining` polling
// target (D37): a quick cap so a broken remaining rule cannot stall
// admission. A timeout or failure means no count, not a rejection.
var remainingCap = 60 * time.Second

// remainingRun runs the `remaining` target (runner.Run) behind a var
// seam so count-seeding tests can fabricate outcomes deterministically.
var remainingRun = runner.Run

// defaultMaxRunSeconds is the spec section 5 per-run cap default
// (20 minutes). An explicit --timeout 0 stores 0 = no cap; unset must
// never be stored as 0.
const defaultMaxRunSeconds = 20 * 60

// addArgs is the parsed `away add` invocation.
type addArgs struct {
	ui        bool
	maxRun    string // raw --timeout value, parsed after the target is known
	maxRunSet bool   // distinguishes unset from an explicit (possibly empty or zero) value
	target    string
	vars      map[string]string
	help      bool
}

// addSpec is the `away add` option set. StopAtFirstArg preserves the
// long-standing rule that flags come before the target and everything
// after the target is taken verbatim (VAR=value pairs must survive
// intact; `=` is only special after an option name).
func addSpec() args.Spec {
	return withHelp(args.Spec{
		StopAtFirstArg: true,
		Longs: map[string]args.Arity{
			"ui":      args.NoArg,
			"timeout": args.RequiredArg,
		},
	})
}

// parseAddArgs splits add arguments into options, the target, and
// VAR=value pairs. Flags after the target, a second non-var argument,
// or a malformed VAR argument is an error. A help request (-h/--help)
// is not an error: addArgs.help reports it.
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
		fmt.Fprintln(errw, "usage: away add [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...] (flags before the target)")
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
		fmt.Fprintln(errw, "usage: away add [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...] (flags before the target)")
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
	if stored.State != job.StateActive || seedDiffers {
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
					cur[i].StallTicks = 0
					cur[i].ConsecutiveTimeouts = 0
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
	fmt.Fprintf(out, "accepted %s (%s)\n", pathutil.ToReport(stored.Dir), stored.Target)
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
	j := &job.Job{Target: a.target, Vars: a.vars, UI: a.ui}

	// --timeout must parse before anything expensive runs (usage error,
	// not a rejection: it is not a property of the job folder). Unset
	// stores the 20m spec default; an explicit 0/0s stores 0 = no cap;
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
	folder, err := os.Getwd()
	if err != nil {
		return fail(fmt.Sprintf("cannot determine the working directory: %v", err), ExitRejected)
	}
	if nfolder, err := pathutil.Normalize(folder); err == nil {
		folder = nfolder
	}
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
	exists, err := makefile.CheckTarget(ctx, folder, "", a.target)
	if err != nil {
		return fail(fmt.Sprintf("target check failed: %v", err), ExitRejected)
	}
	if !exists {
		return fail(fmt.Sprintf("target %q has no rule in the Makefile", a.target), ExitRejected)
	}

	// D37 step 2 (count seeding, keeping D35c's spirit): when the
	// Makefile defines a literal `remaining` polling target, run it
	// (cheap, no batch work) and seed last_count from its count via the
	// full section 4.4 status-line regex. No remaining target, a failed
	// run, or a timeout leaves the job count-less (last_count nil) —
	// never a rejection.
	if c, ok := remainingCount(ctx, folder); ok {
		j.LastCount = &c
	}
	if interrupted(ctx) {
		return nil, "", ExitSignal
	}

	// --timeout already validated above.

	return j, "", ExitOK
}

// userVars returns a copy of the parsed VAR=value pairs with DRY (any
// case) removed. Everything else is kept verbatim (D36).
func userVars(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if makefile.IsDryName(k) {
			continue
		}
		out[k] = v
	}
	return out
}

// remainingTargetIsLiteral reports whether one of the Makefile-set files
// defines a literal, variable-free `remaining` rule (a column-0
// `remaining:` line, recipes and comments excluded). D37 step 2 guards
// the seeding run against targets that only exist through variable
// expansion or pattern rules, which away cannot invoke safely bare.
// Includes are not followed (documented makefile-package limitation);
// a false negative only costs the count, a false positive is caught by
// the run below failing (also count-less).
func remainingTargetIsLiteral(folder string) bool {
	for _, name := range makefile.MakefileNames {
		data, err := os.ReadFile(filepath.Join(folder, name)) //nolint:gosec // fixed names joined to the job folder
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
			if remainingRuleRe.MatchString(line) {
				return true
			}
		}
	}
	return false
}

// remainingRuleRe matches a literal `remaining` rule header at column 0.
var remainingRuleRe = regexp.MustCompile(`^remaining\s*:`)

// remainingCount runs the `remaining` polling target and returns its
// count. Any failure — make could not start, the run failed, it was
// killed by the ~60 s cap, or no status line printed — is count-less
// (ok=false), never an error and never a rejection (D37 step 2).
func remainingCount(ctx context.Context, folder string) (int, bool) {
	if !remainingTargetIsLiteral(folder) {
		return 0, false
	}
	res, err := remainingRun(ctx, runner.Options{
		Dir:    folder,
		Target: "remaining",
		Cap:    remainingCap,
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
