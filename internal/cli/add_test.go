package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
)

// fakeMakePath builds the runner package's fakemake stand-in as "make" in a
// fresh dir and prepends that dir to PATH, so admission's makefile
// discovery, target check and probe all run against it. Behaviour is driven
// per test through environment variables (see the fakemake header).
func fakeMakePath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "make")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "away/internal/runner/testdata/fakemake")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fakemake: %v\n%s", err, out)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// admitFixture chdirs into a fresh folder (away always runs in the job
// folder) and returns the store pointing at a temp state dir.
func admitFixture(t *testing.T) *store.Store {
	t.Helper()
	fakeMakePath(t)
	chdir(t, t.TempDir())
	return &store.Store{Dir: t.TempDir()}
}

// chdir changes the process working directory for the test (go 1.23 has no
// t.Chdir) and restores it at cleanup.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

// dumpLines is the fakemake FAKE_LINES payload of a healthy Makefile
// database dump (one matchable variable JOBS) plus a passing probe status
// line. The extra status line is ignored by the dump parser.
const healthyDump = "# Variables|# makefile (from 'Makefile', line 1)|JOBS = 2|remaining work = yes [count=2]"

// noStatusDump is a parseable dump with no status line: discovery and
// the target check pass, but the probe reports no remaining-work line.
const noStatusDump = "# Variables|# makefile (from 'Makefile', line 1)|JOBS = 2"

// setFakeEnv configures the fakemake for the whole admission sequence.
func setFakeEnv(t *testing.T, kv ...string) {
	t.Helper()
	for i := 0; i < len(kv); i += 2 {
		t.Setenv(kv[i], kv[i+1])
	}
}

func writeMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runMain(cfg Config, args ...string) (int, bytes.Buffer, bytes.Buffer) {
	var out, errw bytes.Buffer
	cfg.Args = args
	cfg.Stdout, cfg.Stderr = &out, &errw
	code := Main(cfg)
	return code, out, errw
}

func TestAddRejectsNoMakefile(t *testing.T) {
	st := admitFixture(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	want := "rejected: no Makefile in folder (looked for GNUmakefile, makefile, Makefile)"
	if errw.String() != want+"\n" {
		t.Fatalf("stderr = %q, want %q", errw.String(), want)
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].State != job.StateRejected || jobs[0].Reason != want[len("rejected: "):] {
		t.Fatalf("store = %+v, want one rejected record with the reason", jobs)
	}
}

func TestAddRejectsMissingTarget(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_EXIT", "2") // make -pn exits 2: no rule
	code, _, errw := runMain(Config{StateDir: st.Dir}, "all")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if want := `rejected: target "all" has no rule in the Makefile`; errw.String() != want+"\n" {
		t.Fatalf("stderr = %q, want %q", errw.String(), want)
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].Reason != `target "all" has no rule in the Makefile` {
		t.Fatalf("store = %+v", jobs)
	}
}

func TestAddRejectsUnknownVariable(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "NOT_THERE=1")
	if code != ExitRejected {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if want := `rejected: unknown variable "NOT_THERE": not defined by Makefile; defined variables: JOBS`; errw.String() != want+"\n" {
		t.Fatalf("stderr = %q, want %q", errw.String(), want)
	}
}

func TestAddRejectsAmbiguousCaseVariants(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	// Two case-variant spellings of the same variable: a non-exact user
	// spelling is ambiguous.
	dump := "# Variables|# makefile (from 'Makefile', line 1)|jobs = 1|# makefile (from 'Makefile', line 2)|JOBS = 2"
	setFakeEnv(t, "FAKE_LINES", dump)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "Jobs=3")
	if code != ExitRejected {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if !bytes.Contains([]byte(errw.String()), []byte("ambiguous variable")) {
		t.Fatalf("stderr = %q, want ambiguity rejection", errw.String())
	}
}

func TestAddAcceptsAndPrintsBareIDLast(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "add", "--max-run", "20m", "all", "jobs=4", "DRY=1")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	lines := splitLines(out.String())
	if len(lines) < 1 {
		t.Fatalf("output %q", out.String())
	}
	id := lines[len(lines)-1]
	if len(id) != 6 {
		t.Fatalf("last line %q is not a bare 6-char id; full output %q", id, out.String())
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want exactly the accepted job", jobs)
	}
	j := jobs[0]
	if j.ID != id || j.State != job.StateActive || j.Target != "all" {
		t.Fatalf("stored = %+v", j)
	}
	// Variable normalization: user spelling folded to the Makefile
	// spelling; DRY never stored (spec section 4.2).
	if v, ok := j.Vars["JOBS"]; !ok || v != "4" {
		t.Fatalf("vars = %v, want JOBS=4 (normalized spelling)", j.Vars)
	}
	if _, ok := j.Vars["DRY"]; ok {
		t.Fatalf("DRY was stored: %v", j.Vars)
	}
	if j.MaxRun.String() != "20m" {
		t.Fatalf("max_run = %s, want 20m", j.MaxRun)
	}
}

func TestAddReAddIsIdempotent(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	cfg := Config{StateDir: st.Dir}
	code1, out1, _ := runMain(cfg, "add", "all")
	code2, out2, _ := runMain(cfg, "add", "all")
	if code1 != ExitOK || code2 != ExitOK {
		t.Fatalf("exits %d/%d", code1, code2)
	}
	if lastLine(out1.String()) != lastLine(out2.String()) {
		t.Fatalf("re-add produced a different id: %q vs %q", out1.String(), out2.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 {
		t.Fatalf("re-add duplicated the record: %+v", jobs)
	}
}

// TestAddSeedsLastCountFromProbe pins D35c: the admission probe's
// count is kept as the job's last_count seed (instead of discarded),
// so a zero-progress counted job stalls on the 3rd completed run —
// the same count as a count-less job. A count-less probe leaves the
// seed nil; a re-add re-seeds from the fresh probe.
func TestAddSeedsLastCountFromProbe(t *testing.T) {
	st := probeFixture(t)
	count := 5
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Remaining: "yes", Count: &count}, nil
	})
	cfg := Config{StateDir: st.Dir}
	code, _, errw := runMain(cfg, "add", "all")
	if code != ExitOK {
		t.Fatalf("add exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want one accepted job", jobs)
	}
	if jobs[0].LastCount == nil || *jobs[0].LastCount != 5 {
		t.Fatalf("last_count = %v, want probe seed 5", jobs[0].LastCount)
	}

	// Re-add with a moved probe count re-seeds the existing record.
	count = 3
	code, _, errw = runMain(cfg, "add", "all")
	if code != ExitOK {
		t.Fatalf("re-add exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 || jobs[0].LastCount == nil || *jobs[0].LastCount != 3 {
		t.Fatalf("after re-add: %+v, want single record re-seeded to 3", jobs)
	}
}

// TestAddCountLessProbeLeavesLastCountNil: a count-less probe line
// seeds nothing (the D1 guard degrades to run counting in tick).
// (Separate test: a second admitFixture in one test breaks the
// fakemake build cwd.)
func TestAddCountLessProbeLeavesLastCountNil(t *testing.T) {
	st := probeFixture(t)
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Remaining: "yes", Count: nil}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("count-less add exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].LastCount != nil {
		t.Fatalf("count-less store = %+v, want one record with nil last_count", jobs)
	}
}

// TestAddMaxRunStoredValue pins the three --max-run sentinels at the
// stored level (spec section 5): unset = 20m default, explicit 0/0s =
// no cap (stored 0), --max-run=<dur> = that duration.
func TestAddMaxRunStoredValue(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantSeconds int64
	}{
		{"unset defaults to 20m", []string{"all"}, 20 * 60},
		{"explicit space form", []string{"--max-run", "30m", "all"}, 30 * 60},
		{"equals form", []string{"--max-run=1h", "all"}, 60 * 60},
		{"explicit 0 is no cap", []string{"--max-run", "0", "all"}, 0},
		{"explicit 0s is no cap", []string{"--max-run", "0s", "all"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeMakefile(t)
			setFakeEnv(t, "FAKE_LINES", healthyDump)
			cfgArgs := append([]string{"add"}, tc.args...)
			code, _, errw := runMain(Config{StateDir: st.Dir}, cfgArgs...)
			if code != ExitOK {
				t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
			}
			jobs, err := st.Load()
			if err != nil {
				t.Fatal(err)
			}
			if len(jobs) != 1 {
				t.Fatalf("store = %+v, want one accepted job", jobs)
			}
			if jobs[0].MaxRun.Seconds != tc.wantSeconds {
				t.Fatalf("stored max_run = %s (%ds), want %ds", jobs[0].MaxRun, jobs[0].MaxRun.Seconds, tc.wantSeconds)
			}
		})
	}
}

// TestAddMaxRunEmptyIsUsage: --max-run= (and --max-run "") is a usage
// error, never silently the unset/no-cap sentinel, and persists nothing.
func TestAddMaxRunEmptyIsUsage(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"equals empty", []string{"--max-run=", "all"}},
		{"separate empty arg", []string{"--max-run", "", "all"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeMakefile(t)
			code, _, errw := runMain(Config{StateDir: st.Dir}, append([]string{"add"}, tc.args...)...)
			if code != ExitUsage {
				t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
			}
			jobs, err := st.Load()
			if err != nil {
				t.Fatal(err)
			}
			if len(jobs) != 0 {
				t.Fatalf("store = %+v, want nothing persisted on a usage error", jobs)
			}
		})
	}
}

// TestAddRejectAfterAcceptTransitionsToRejected pins F4: re-adding an
// existing active job whose probe now fails must transition the
// EXISTING record to rejected (state, new reason, Finished set) —
// store.Add alone keeps the old state. A repeat rejection must update
// the reason on the same record.
func TestAddRejectAfterAcceptTransitionsToRejected(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	cfg := Config{StateDir: st.Dir}
	code, _, errw := runMain(cfg, "add", "all", "jobs=4")
	if code != ExitOK {
		t.Fatalf("accept exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateActive {
		t.Fatalf("after accept: %+v", jobs)
	}
	acceptedID := jobs[0].ID

	// Probe now fails (no status line): same identity, rejected.
	setFakeEnv(t, "FAKE_LINES", noStatusDump)
	code, _, errw = runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("reject exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	wantReason := `probe printed no "remaining work = yes|no" status line`
	if errw.String() != "rejected: "+wantReason+"\n" {
		t.Fatalf("stderr = %q", errw.String())
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want the single existing record", jobs)
	}
	j := jobs[0]
	if j.ID != acceptedID || j.State != job.StateRejected || j.Reason != wantReason || j.Finished == nil {
		t.Fatalf("transitioned record = %+v", j)
	}

	// Repeat rejection with a different failure updates the reason.
	setFakeEnv(t, "FAKE_LINES", healthyDump, "FAKE_EXIT", "1")
	code, _, errw = runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("repeat reject exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want still one record", jobs)
	}
	j = jobs[0]
	if j.ID != acceptedID || j.State != job.StateRejected || !strings.Contains(j.Reason, "target check failed") || j.Finished == nil {
		t.Fatalf("repeat-rejected record = %+v (stderr %q)", j, errw.String())
	}
}

// TestAddReAddAfterRejectedRevivesToActive pins the mirror transition:
// a successful re-add of a rejected record transitions the existing
// record back to active (same id, reason cleared, Finished cleared).
func TestAddReAddAfterRejectedRevivesToActive(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", noStatusDump)
	cfg := Config{StateDir: st.Dir}
	code, _, _ := runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("first add exit = %d, want %d", code, ExitRejected)
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateRejected || jobs[0].Finished == nil {
		t.Fatalf("rejected record = %+v", jobs)
	}
	rejectedID := jobs[0].ID

	setFakeEnv(t, "FAKE_LINES", healthyDump)
	code, out, errw := runMain(cfg, "add", "all", "jobs=4")
	if code != ExitOK {
		t.Fatalf("re-add exit = %d (stderr: %s)", code, errw.String())
	}
	if got := lastLine(out.String()); got != rejectedID {
		t.Fatalf("re-add printed id %q, want existing %q", got, rejectedID)
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want one record", jobs)
	}
	j := jobs[0]
	if j.ID != rejectedID || j.State != job.StateActive || j.Reason != "" || j.Finished != nil {
		t.Fatalf("revived record = %+v", j)
	}
	if v, ok := j.Vars["JOBS"]; !ok || v != "4" {
		t.Fatalf("vars = %v, want normalized JOBS=4", j.Vars)
	}
}

// TestAddEarlyRejectionUsesNormalizedIdentity: a rejection before the
// probe (here: missing target) must persist under the identity built
// from normalized vars (JOBS), not the raw user spelling (jobs) —
// otherwise fixing the target forks a second record. The fakemake
// exit-2 on -pq forces the regex-scan fallback, which finds JOBS in
// the Makefile file, so normalization succeeds before the target check.
func TestAddEarlyRejectionUsesNormalizedIdentity(t *testing.T) {
	st := admitFixture(t)
	if err := os.WriteFile("Makefile", []byte("JOBS = 2\n\nall:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setFakeEnv(t, "FAKE_EXIT", "2", "FAKE_LINES", healthyDump)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if want := `rejected: target "all" has no rule in the Makefile`; errw.String() != want+"\n" {
		t.Fatalf("stderr = %q, want %q", errw.String(), want+"\n")
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want one rejected record", jobs)
	}
	j := jobs[0]
	if v, ok := j.Vars["JOBS"]; !ok || v != "4" {
		t.Fatalf("vars = %v, want normalized JOBS=4", j.Vars)
	}
	if _, ok := j.Vars["jobs"]; ok {
		t.Fatalf("raw spelling stored: %v", j.Vars)
	}
	wantID, err := store.ComputeID(j.Dir, "all", map[string]string{"JOBS": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if j.ID != wantID {
		t.Fatalf("id = %s, want normalized-identity id %s", j.ID, wantID)
	}
	rawID, err := store.ComputeID(j.Dir, "all", map[string]string{"jobs": "4"})
	if err != nil {
		t.Fatal(err)
	}
	if j.ID == rawID {
		t.Fatalf("id %s equals the raw-vars identity; normalization was not applied", j.ID)
	}
}

// stubProbe replaces the probe runner for one test (restored after).
func stubProbe(t *testing.T, fn func(ctx context.Context, opts runner.Options) (runner.RunResult, error)) {
	t.Helper()
	old := probeRun
	probeRun = fn
	t.Cleanup(func() { probeRun = old })
}

// probeFixture is an admit fixture whose discovery/target check pass
// against fakemake; the probe itself is stubbed per test.
func probeFixture(t *testing.T) *store.Store {
	t.Helper()
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	return st
}

// TestProbeCapKillIsTimeout: a runner-confirmed cap kill is the one
// probe outcome reported as "probe timed out" (exit 3, persisted rejected).
func TestProbeCapKillIsTimeout(t *testing.T) {
	st := probeFixture(t)
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Killed: true, KilledBy: runner.KilledByCap}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitTimeout {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitTimeout, errw.String())
	}
	if want := "rejected: probe timed out after 5m0s\n"; errw.String() != want {
		t.Fatalf("stderr = %q, want %q", errw.String(), want)
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateRejected || jobs[0].Finished == nil {
		t.Fatalf("store = %+v, want one rejected record with Finished", jobs)
	}
}

// TestProbeUserCancelIs130NotTimeout: a user cancel during the probe
// (KilledBy=cancel) is exit 130, persists nothing, and is never
// reported as a probe timeout.
func TestProbeUserCancelIs130NotTimeout(t *testing.T) {
	st := probeFixture(t)
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Killed: true, KilledBy: runner.KilledByCancel}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitSignal {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitSignal, errw.String())
	}
	if strings.Contains(errw.String(), "timed out") || strings.Contains(errw.String(), "rejected:") {
		t.Fatalf("stderr = %q, want an interrupt, never a timeout/rejection", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 0 {
		t.Fatalf("store = %+v, want nothing persisted on interrupt", jobs)
	}
}

// TestProbeKillFailedIsHonestRejectionNotTimeout: an unconfirmed kill
// (ErrKillFailed, Killed=false by design) is its own infra rejection
// with an honest reason — never a fabricated "probe timed out", and
// killed_by is never inferred (spec section 9).
func TestProbeKillFailedIsHonestRejectionNotTimeout(t *testing.T) {
	st := probeFixture(t)
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{}, errors.Join(runner.ErrKillFailed, errors.New("verifier offline"))
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "kill attempted but not confirmed") {
		t.Fatalf("stderr = %q, want the honest kill-failed reason", errw.String())
	}
	if strings.Contains(errw.String(), "timed out") {
		t.Fatalf("stderr = %q, must never claim a timeout for an unconfirmed kill", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateRejected || jobs[0].KilledBy != "" {
		t.Fatalf("store = %+v, want one rejected record with no inferred killed_by", jobs)
	}
}

// TestProbeStartErrorWithKillSubstringIsNotTimeout pins the removal of
// substring-based kill classification: an error whose text merely
// contains "kill" ("skill") is a could-not-start rejection, not a timeout.
func TestProbeStartErrorWithKillSubstringIsNotTimeout(t *testing.T) {
	st := probeFixture(t)
	stubProbe(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{}, errors.New("skill: exec format error")
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "probe could not start") || strings.Contains(errw.String(), "timed out") {
		t.Fatalf("stderr = %q, want could-not-start, never timed out", errw.String())
	}
}

// TestAddPreCancelledContextIs130NoPersist: Ctrl-C before/during
// admission (here: already-cancelled context) exits 130 and persists
// no rejected record.
func TestAddPreCancelledContextIs130NoPersist(t *testing.T) {
	st := probeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, _, errw := runMain(Config{StateDir: st.Dir, Context: ctx}, "add", "all")
	if code != ExitSignal {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitSignal, errw.String())
	}
	if strings.Contains(errw.String(), "rejected:") || strings.Contains(errw.String(), "timed out") {
		t.Fatalf("stderr = %q, want an interrupt only", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 0 {
		t.Fatalf("store = %+v, want nothing persisted on interrupt", jobs)
	}
}

// TestClassifyProbe pins every probe-classification branch directly,
// including context precedence and the no-inference rules.
func TestClassifyProbe(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	yesCount := 3
	cases := []struct {
		name       string
		ctx        context.Context
		res        runner.RunResult
		err        error
		wantCode   int
		wantReason string // substring; "" means reason must be empty
	}{
		{"cap kill is timeout", context.Background(), runner.RunResult{Killed: true, KilledBy: runner.KilledByCap}, nil, ExitTimeout, "probe timed out after"},
		{"user cancel is 130", context.Background(), runner.RunResult{Killed: true, KilledBy: runner.KilledByCancel}, nil, ExitSignal, ""},
		{"cancelled ctx beats cap result", cancelled, runner.RunResult{Killed: true, KilledBy: runner.KilledByCap}, nil, ExitSignal, ""},
		{"cancelled ctx beats kill-failed", cancelled, runner.RunResult{}, runner.ErrKillFailed, ExitSignal, ""},
		{"kill failed is honest rejection", context.Background(), runner.RunResult{}, runner.ErrKillFailed, ExitRejected, "not confirmed"},
		{"plain error with kill substring", context.Background(), runner.RunResult{}, errors.New("skill issue"), ExitRejected, "could not start"},
		{"killed without cause never inferred", context.Background(), runner.RunResult{Killed: true}, nil, ExitRejected, "unconfirmed cause"},
		{"nonzero exit", context.Background(), runner.RunResult{ExitCode: 2, Tail: []string{"boom"}}, nil, ExitRejected, "probe exited 2"},
		{"no status line", context.Background(), runner.RunResult{Remaining: "unknown"}, nil, ExitRejected, "no \"remaining work"},
		{"no remaining work", context.Background(), runner.RunResult{Remaining: "no", Count: &yesCount}, nil, ExitRejected, "no remaining work (count=3)"},
		{"success", context.Background(), runner.RunResult{Remaining: "yes", Count: &yesCount}, nil, ExitOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, code := classifyProbe(tc.ctx, tc.res, tc.err)
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d (reason %q)", code, tc.wantCode, reason)
			}
			if tc.wantReason == "" {
				if reason != "" {
					t.Fatalf("reason = %q, want empty", reason)
				}
			} else if !strings.Contains(reason, tc.wantReason) {
				t.Fatalf("reason = %q, want substring %q", reason, tc.wantReason)
			}
			if code != ExitTimeout && strings.Contains(reason, "timed out") {
				t.Fatalf("reason = %q claims a timeout at code %d", reason, code)
			}
		})
	}
}

func TestAddBadMaxRunIsUsage(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "--max-run", "5x", "all")
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
	}
}

func TestAddLongPathWarnsButAccepts(t *testing.T) {
	st := admitFixture(t)
	// Deep folder: the cwd path itself carries >= 260 UTF-16 units.
	deep := t.TempDir()
	long := filepath.Join(deep, "L")
	for len(long) < 300 {
		long = filepath.Join(long, "dddddddddddddddddddddddddddddddddddddddd")
	}
	if err := os.MkdirAll(long, 0o755); err != nil {
		t.Skipf("cannot create a long path on this filesystem: %v", err)
	}
	chdir(t, long)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_LINES", healthyDump)
	var out, errw bytes.Buffer
	cfg := Config{StateDir: st.Dir, Stdout: &out, Stderr: &errw, Args: []string{"add", "--max-run", "20m", "all"}}
	code := Main(cfg)
	if !bytes.Contains(errw.Bytes(), []byte("warning:")) || !bytes.Contains(errw.Bytes(), []byte("UTF-16")) {
		t.Fatalf("stderr = %q, want the long-path warning", errw.String())
	}
	if code != ExitOK {
		// On a filesystem without long paths enabled, make itself cannot
		// exec from the long cwd; the owner rule is warn-not-reject, and
		// the warning is what this test pins (pathutil.LongPathWarning is
		// unit-tested for the threshold itself).
		t.Skipf("make cannot run from the long cwd on this filesystem (exit %d, stderr %s)", code, errw.String())
	}
}

func lastLine(s string) string {
	lines := splitLines(s)
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			end := i
			if end > start && s[end-1] == '\r' {
				end--
			}
			out = append(out, s[start:end])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
