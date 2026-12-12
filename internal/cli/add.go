// add: admission per away-spec.md section 4, in the owner-mandated order:
// folder+Makefile check, make target existence (make -pn), variable
// normalization via internal/makefile, long-path WARN only, then the probe.
// The probe calls internal/runner.Run directly with DRY=1 and the 5-minute
// probe cap — not the job.Runner adapter (the adapter's lossy mapping is for
// the supervisor, not admission).
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"away/internal/dur"
	"away/internal/job"
	"away/internal/makefile"
	"away/internal/pathutil"
	"away/internal/runner"
	"away/internal/store"
)

// probeCap is the fixed 5-minute probe timeout (spec section 4.4). A
// var seam so tests can shorten it instead of waiting 5 minutes.
var probeCap = 5 * time.Minute

// probeRun runs the probe (runner.Run, D33) behind a var seam so probe
// classification tests can fabricate cap/cancel/kill-failed outcomes
// deterministically.
var probeRun = runner.Run

// rejection is unused placeholder removal (rejections are plain strings).

// defaultMaxRunSeconds is the spec section 5 per-run cap default
// (20 minutes). An explicit --max-run 0 stores 0 = no cap; unset must
// never be stored as 0.
const defaultMaxRunSeconds = 20 * 60

// addArgs is the parsed `away add` invocation.
type addArgs struct {
	ui        bool
	maxRun    string // raw --max-run value, parsed after the target is known
	maxRunSet bool   // distinguishes unset from an explicit (possibly empty or zero) value
	target    string
	vars      map[string]string
}

// parseAddArgs splits add arguments into flags (before the target), the
// target, and VAR=value pairs. Flags after the target, a second non-var
// argument, or a malformed VAR argument is a usage error (nil return).
func parseAddArgs(args []string) (*addArgs, int) {
	a := &addArgs{vars: map[string]string{}}
	i := 0
	for ; i < len(args); i++ {
		s := args[i]
		switch {
		case s == "--ui":
			a.ui = true
		case s == "--max-run":
			if i+1 >= len(args) {
				return nil, ExitUsage
			}
			i++
			a.maxRun = args[i]
			a.maxRunSet = true
		case strings.HasPrefix(s, "--max-run="):
			a.maxRun = strings.TrimPrefix(s, "--max-run=")
			a.maxRunSet = true
		case strings.HasPrefix(s, "--"):
			return nil, ExitUsage
		default:
			goto target
		}
	}
target:
	if i >= len(args) {
		return nil, ExitUsage
	}
	a.target = args[i]
	i++
	for ; i < len(args); i++ {
		name, value, ok := strings.Cut(args[i], "=")
		if !ok || name == "" {
			return nil, ExitUsage
		}
		a.vars[name] = value
	}
	return a, ExitOK
}

// resolveJobDir is unused placeholder removal; the working directory is the
// job folder.

func runAdd(ctx context.Context, cfg Config, out, errw io.Writer, args []string) int {
	a, code := parseAddArgs(args)
	if a == nil {
		fmt.Fprintln(errw, "usage: away add [--ui] [--max-run <duration>] <target> [VAR=value ...] (flags before the target)")
		return code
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
		fmt.Fprintln(errw, "usage: away add [--ui] [--max-run <duration>] <target> [VAR=value ...] (flags before the target)")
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

// classifyProbe maps a probe outcome to a rejection reason and exit
// code (spec section 3: 130 = Ctrl-C, 3 = probe timeout). ExitSignal
// means interrupted: the caller persists nothing and prints no
// rejection. Classification uses only the runner's confirmed KilledBy
// and errors.Is(err, runner.ErrKillFailed) — never substring matching
// on error text, and never an inferred killed_by (spec section 9: a
// kill is recorded only when confirmed; ErrKillFailed leaves
// Killed/KilledBy unset by design and is its own infra rejection,
// never a fabricated "probe timed out").
func classifyProbe(ctx context.Context, res runner.RunResult, err error) (string, int) {
	if interrupted(ctx) {
		return "", ExitSignal
	}
	if err != nil {
		switch {
		case errors.Is(err, runner.ErrKillFailed):
			return fmt.Sprintf("probe kill attempted but not confirmed: %v", err), ExitRejected
		case res.KilledBy == runner.KilledByCancel:
			return "", ExitSignal
		case res.KilledBy == runner.KilledByCap:
			return fmt.Sprintf("probe timed out after %s", probeCap), ExitTimeout
		default:
			return fmt.Sprintf("probe could not start: %v", err), ExitRejected
		}
	}
	switch {
	case res.KilledBy == runner.KilledByCancel:
		return "", ExitSignal
	case res.KilledBy == runner.KilledByCap:
		return fmt.Sprintf("probe timed out after %s", probeCap), ExitTimeout
	case res.Killed:
		// Killed with no confirmed cause: the runner invariant says
		// this cannot happen; never infer a timeout from it.
		return "probe killed with unconfirmed cause", ExitRejected
	case res.ExitCode != 0:
		return fmt.Sprintf("probe exited %d: %s", res.ExitCode, strings.Join(res.Tail, "; ")), ExitRejected
	case res.Remaining == "unknown":
		return "probe printed no \"remaining work = yes|no\" status line", ExitRejected
	case res.Remaining == "no":
		return fmt.Sprintf("probe reported no remaining work (count=%d)", derefOrZero(res.Count)), ExitRejected
	}
	return "", ExitOK
}

// admit runs the admission steps in order. On rejection it writes a
// rejected record when a folder+target identity exists, and returns the
// reason plus an exit code. On acceptance it returns the job (state unset;
// store.Add assigns active) with an empty reason.
func admit(ctx context.Context, st *store.Store, cfg Config, a *addArgs, errw io.Writer) (*job.Job, string, int) {
	j := &job.Job{Target: a.target, Vars: a.vars, UI: a.ui}

	// --max-run must parse before anything expensive runs (usage error,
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

	// Job identity (spec section 4.1) is over normalized vars, so
	// discover + normalize as soon as a Makefile is available — before
	// the target check can reject — and let early rejections persist
	// under the normalized identity. Errors are deferred and reported
	// after the target check, preserving the previous reporting order
	// (target errors win over discovery/normalization errors).
	//
	// Identity deferral, explicitly: where normalization is impossible
	// (no folder/Makefile above, or discovery/normalization itself
	// fails, e.g. an unknown variable), the rejected record persists
	// under the raw user vars because the Makefile spelling is
	// unknowable without a successful discovery. A later re-add that
	// reaches normalization computes the normalized id, so fixing the
	// folder/Makefile and re-adding may orphan a record persisted
	// under a deferred (raw-vars) identity. Persisting the rejection
	// under the deferred identity is kept — rather than dropping the
	// record — because failed admissions are expected to leave a
	// rejected record (existing store consumers rely on it).
	disc, discErr := makefile.Discover(ctx, folder, "")
	var normErr error
	if discErr == nil {
		var norm map[string]string
		norm, normErr = makefile.NormalizeVars(a.vars, disc)
		if normErr == nil {
			j.Vars = norm
		}
	}

	// Step 2 (owner order): target existence via make -pn, classified by
	// exit code only.
	exists, err := makefile.CheckTarget(ctx, folder, "", a.target)
	if err != nil {
		return fail(fmt.Sprintf("target check failed: %v", err), ExitRejected)
	}
	if !exists {
		return fail(fmt.Sprintf("target %q has no rule in the Makefile", a.target), ExitRejected)
	}
	if discErr != nil {
		return fail(fmt.Sprintf("variable discovery failed: %v", discErr), ExitRejected)
	}
	if normErr != nil {
		return fail(normErr.Error(), ExitRejected)
	}

	// Step 5: the probe — `make <target> <normalized vars> DRY=1` under a
	// 5-minute cap, run directly through runner.Run (not the job.Runner
	// adapter). TODO(wave B/D seams): the 20s/60s progress markers and
	// the snapshot tripwire (directory mtimes + file count) belong to the
	// runner/probe layer and are not wired yet; the probe here relies on
	// the runner's status-line parse (D1) only.
	res, err := probeRun(ctx, runner.Options{
		Dir:    folder,
		Target: a.target,
		Vars:   runner.SortedVars(j.Vars),
		Probe:  true,
		Cap:    probeCap,
	})
	reason, pcode := classifyProbe(ctx, res, err)
	if pcode == ExitSignal {
		return nil, "", ExitSignal
	}
	if reason != "" {
		return fail(reason, pcode)
	}

	// --max-run already validated above.

	// D35c: seed last_count from the probe's count so counted jobs
	// and count-less jobs stall on the same run count (otherwise the
	// first real run silently becomes a free baseline and counted
	// jobs stall one run late). The probe count was previously
	// discarded here.
	if res.Count != nil {
		c := *res.Count
		j.LastCount = &c
	}

	return j, "", ExitOK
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

func derefOrZero(p *int) int {
	if p == nil {
		return 0
	}
	return *p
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
