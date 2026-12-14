package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"away/internal/job"
	"away/internal/pathutil"
	"away/internal/runner"
	"away/internal/store"
)

// fakeMakePath prepends the dir holding the runner package's fakemake, built
// as "make", to PATH, so admission's target check and
// remaining-seeding run all run against it. Behaviour is driven per test
// through environment variables (see the fakemake header).
func fakeMakePath(t *testing.T) {
	t.Helper()
	bin := buildFake(t, "make", "away/internal/runner/testdata/fakemake")
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeBin builds the fakemake stand-in once per test run; TestMain removes it.
var fakeBin struct {
	sync.Once
	dir, path string
	err       error
}

func buildFake(t *testing.T, name, pkg string) string {
	t.Helper()
	fakeBin.Do(func() {
		if fakeBin.dir, fakeBin.err = os.MkdirTemp("", "fakemake"); fakeBin.err != nil {
			return
		}
		fakeBin.path = filepath.Join(fakeBin.dir, name)
		if runtime.GOOS == "windows" {
			fakeBin.path += ".exe"
		}
		if out, err := exec.Command("go", "build", "-o", fakeBin.path, pkg).CombinedOutput(); err != nil {
			fakeBin.err = fmt.Errorf("%v\n%s", err, out)
		}
	})
	if fakeBin.err != nil {
		t.Fatalf("build fakemake: %v", fakeBin.err)
	}
	return fakeBin.path
}

func TestMain(m *testing.M) {
	code := m.Run()
	if fakeBin.dir != "" {
		_ = os.RemoveAll(fakeBin.dir)
	}
	os.Exit(code)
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

// setFakeEnv configures the fakemake for the whole admission sequence.
func setFakeEnv(t *testing.T, kv ...string) {
	t.Helper()
	for i := 0; i < len(kv); i += 2 {
		t.Setenv(kv[i], kv[i+1])
	}
}

// unsetFakeEnv removes a fakemake env var (t.Setenv cannot unset).
func unsetFakeEnv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			os.Setenv(key, old)
		}
	})
}

func writeMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeRemainingMakefile writes a Makefile whose literal, variable-free
// `remaining` rule satisfies the D37 step 2 scan (the seeding run itself is
// stubbed per test).
func writeRemainingMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n\nremaining:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeResumeMakefile writes a Makefile satisfying the resume contract:
// literal, variable-free `away-resume` and `away-remaining` rules.
func writeResumeMakefile(t *testing.T) {
	t.Helper()
	if err := os.WriteFile("Makefile", []byte("all:\n\t@echo hi\n\naway-resume:\n\t@echo hi\n\naway-remaining:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// insertJob writes a job record straight into the store (used to stage
// pre-existing away-resume jobs for the duplicate guard).
func insertJob(t *testing.T, st *store.Store, j job.Job) {
	t.Helper()
	if _, _, err := st.Add(j); err != nil {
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

// stubRemaining replaces the remaining-seeding runner for one test
// (restored after).
func stubRemaining(t *testing.T, fn func(ctx context.Context, opts runner.Options) (runner.RunResult, error)) {
	t.Helper()
	old := remainingRun
	remainingRun = fn
	t.Cleanup(func() { remainingRun = old })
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

// TestAddAcceptsArbitraryVariables pins D36: away add accepts VAR=value
// pairs the Makefile never defines (away cannot assume the default is
// right) and stores them verbatim; only a malformed VAR arg (no `=`)
// stays a usage error.
func TestAddAcceptsArbitraryVariables(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "FOO=bar", "EMPTY=")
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
	if v := jobs[0].Vars["FOO"]; v != "bar" {
		t.Fatalf("vars = %v, want FOO=bar stored verbatim", jobs[0].Vars)
	}
	if v, ok := jobs[0].Vars["EMPTY"]; !ok || v != "" {
		t.Fatalf("vars = %v, want EMPTY= (empty value) stored", jobs[0].Vars)
	}
	if _, ok := jobs[0].Vars["DRY"]; ok {
		t.Fatalf("DRY was stored: %v", jobs[0].Vars)
	}
	if lastLine(out.String()) == "" {
		t.Fatalf("no id printed: %q", out.String())
	}

	// Malformed VAR args (no =) remain a usage error, as before D36.
	code, _, errw = runMain(Config{StateDir: st.Dir}, "add", "all", "NOTAVAR")
	if code != ExitUsage {
		t.Fatalf("malformed var exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
	}
}

// TestAddStoresUserSpellingVerbatim: with no normalization (D36), the
// user's spelling is what the identity and the stored vars use — even
// when the Makefile defines case-variant twins.
func TestAddStoresUserSpellingVerbatim(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "Jobs=3")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v", jobs)
	}
	if v, ok := jobs[0].Vars["Jobs"]; !ok || v != "3" {
		t.Fatalf("vars = %v, want verbatim Jobs=3", jobs[0].Vars)
	}
}

func TestAddAcceptsAndPrintsBareIDLast(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "add", "--timeout", "20m", "all", "jobs=4", "DRY=1")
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
	// D36: user vars verbatim; DRY never stored (spec section 4.1).
	if v, ok := j.Vars["jobs"]; !ok || v != "4" {
		t.Fatalf("vars = %v, want verbatim jobs=4", j.Vars)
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
	code1, out1, _ := runMain(Config{StateDir: st.Dir}, "add", "all")
	code2, out2, _ := runMain(Config{StateDir: st.Dir}, "add", "all")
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

// TestAddSeedsLastCountFromRemaining pins D37 step 2 (and D35c's
// spirit): when the Makefile defines a literal `remaining` target, add
// runs it and seeds last_count from its count, so a re-add re-seeds
// from the fresh count. A count-less remaining line seeds nothing.
func TestAddSeedsLastCountFromRemaining(t *testing.T) {
	st := admitFixture(t)
	writeRemainingMakefile(t)
	count := 5
	stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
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
		t.Fatalf("last_count = %v, want remaining seed 5", jobs[0].LastCount)
	}

	// Re-add with a moved remaining count re-seeds the existing record.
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

// TestAddCountLessRemainingLeavesLastCountNil: a remaining line without
// a count token seeds nothing (the stall guard degrades to run
// counting in tick).
func TestAddCountLessRemainingLeavesLastCountNil(t *testing.T) {
	st := admitFixture(t)
	writeRemainingMakefile(t)
	stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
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

// TestAddRemainingTimeoutIsCountLessNotRejection: a remaining run
// killed by the ~60 s cap (or one that fails to start) is a count-less
// job, never a rejection (D37 step 2).
func TestAddRemainingTimeoutIsCountLessNotRejection(t *testing.T) {
	cases := []struct {
		name string
		res  runner.RunResult
		err  error
	}{
		{"cap kill", runner.RunResult{Killed: true, KilledBy: runner.KilledByCap}, nil},
		{"spawn failure", runner.RunResult{}, context.DeadlineExceeded},
		{"nonzero exit", runner.RunResult{ExitCode: 2}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeRemainingMakefile(t)
			stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
				return tc.res, tc.err
			})
			code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
			if code != ExitOK {
				t.Fatalf("exit = %d, want accepted (stderr: %s)", code, errw.String())
			}
			jobs, _ := st.Load()
			if len(jobs) != 1 || jobs[0].LastCount != nil {
				t.Fatalf("store = %+v, want one accepted count-less job", jobs)
			}
		})
	}
}

// TestAddNoRemainingTargetNeverRunsAnything: without a literal
// `remaining` rule the job is count-less and the seeding run is never
// invoked (projects without the convention get count-less jobs, D37
// step 4; the stall guard still works via completed-run counting).
func TestAddNoRemainingTargetNeverRunsAnything(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		t.Error("remaining run invoked without a literal remaining rule")
		return runner.RunResult{}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].LastCount != nil {
		t.Fatalf("store = %+v, want one accepted count-less job", jobs)
	}
}

// TestAddRemainingVariableDefinedRuleIsNotSeeded: a `remaining` rule
// that exists only through a variable or pattern is not a literal
// target, so the scan must not match it (D37 step 2 "variable-free").
func TestAddRemainingVariableDefinedRuleIsNotSeeded(t *testing.T) {
	st := admitFixture(t)
	if err := os.WriteFile("Makefile", []byte("T = remaining\n$(T):\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		t.Error("remaining run invoked for a variable-defined rule")
		return runner.RunResult{}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].LastCount != nil {
		t.Fatalf("store = %+v, want one accepted count-less job", jobs)
	}
}

// TestAddMaxRunStoredValue pins the three --timeout sentinels at the
// stored level (spec section 5): unset = 45m default, explicit 0/0s =
// no cap (stored 0), --timeout=<dur> = that duration. The storage field
// stays MaxRun — the frozen internal/job contract owns the name.
func TestAddMaxRunStoredValue(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantSeconds int64
	}{
		{"unset defaults to 45m", []string{"all"}, 2700},
		{"explicit space form", []string{"--timeout", "30m", "all"}, 30 * 60},
		{"equals form", []string{"--timeout=1h", "all"}, 60 * 60},
		{"explicit 0 is no cap", []string{"--timeout", "0", "all"}, 0},
		{"explicit 0s is no cap", []string{"--timeout", "0s", "all"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeMakefile(t)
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
		{"equals empty", []string{"--timeout=", "all"}},
		{"separate empty arg", []string{"--timeout", "", "all"}},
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
// existing active job whose target check now fails must transition the
// EXISTING record to rejected (state, new reason, Finished set) —
// store.Add alone keeps the old state. A repeat rejection must update
// the reason on the same record.
func TestAddRejectAfterAcceptTransitionsToRejected(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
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

	// Target check now fails (make -pn exits 2: no rule): same identity,
	// rejected.
	setFakeEnv(t, "FAKE_EXIT", "2")
	code, _, errw = runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("reject exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	wantReason := `target "all" has no rule in the Makefile`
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

	// Repeat rejection with a different failure (no Makefile at all)
	// updates the reason on the same record.
	unsetFakeEnv(t, "FAKE_EXIT")
	if err := os.Remove("Makefile"); err != nil {
		t.Fatal(err)
	}
	code, _, errw = runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("repeat reject exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want still one record", jobs)
	}
	j = jobs[0]
	if j.ID != acceptedID || j.State != job.StateRejected || !strings.Contains(j.Reason, "no Makefile in folder") || j.Finished == nil {
		t.Fatalf("repeat-rejected record = %+v (stderr %q)", j, errw.String())
	}
}

// TestAddReAddAfterRejectedRevivesToActive pins the mirror transition:
// a successful re-add of a rejected record transitions the existing
// record back to active (same id, reason cleared, Finished cleared).
func TestAddReAddAfterRejectedRevivesToActive(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	cfg := Config{StateDir: st.Dir}
	setFakeEnv(t, "FAKE_EXIT", "2")
	code, _, _ := runMain(cfg, "add", "all", "jobs=4")
	if code != ExitRejected {
		t.Fatalf("first add exit = %d, want %d", code, ExitRejected)
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateRejected || jobs[0].Finished == nil {
		t.Fatalf("rejected record = %+v", jobs)
	}
	rejectedID := jobs[0].ID

	unsetFakeEnv(t, "FAKE_EXIT")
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
	if v, ok := j.Vars["jobs"]; !ok || v != "4" {
		t.Fatalf("vars = %v, want verbatim jobs=4", j.Vars)
	}
}

// TestAddEarlyRejectionUsesRawIdentity: a rejection before acceptance
// persists under the identity built from the raw user vars (D36: vars
// are stored verbatim, so the id is over the verbatim spelling).
func TestAddEarlyRejectionUsesRawIdentity(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	setFakeEnv(t, "FAKE_EXIT", "2")
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "FOO=bar")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("store = %+v, want one rejected record", jobs)
	}
	j := jobs[0]
	if v, ok := j.Vars["FOO"]; !ok || v != "bar" {
		t.Fatalf("vars = %v, want verbatim FOO=bar", j.Vars)
	}
	wantID, err := store.ComputeID(j.Dir, "all", map[string]string{"FOO": "bar"})
	if err != nil {
		t.Fatal(err)
	}
	if j.ID != wantID {
		t.Fatalf("id = %s, want raw-identity id %s", j.ID, wantID)
	}
}

// TestAddPreCancelledContextIs130NoPersist: Ctrl-C before/during
// admission (here: already-cancelled context) exits 130 and persists
// no rejected record.
func TestAddPreCancelledContextIs130NoPersist(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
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

func TestAddBadMaxRunIsUsage(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "--timeout", "5x", "all")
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
	var out, errw bytes.Buffer
	cfg := Config{StateDir: st.Dir, Stdout: &out, Stderr: &errw, Args: []string{"add", "--timeout", "20m", "all"}}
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

// TestAddOptionsAnywhere pins the follow-up: add's own options are
// recognised wherever they appear in argv, including after the target,
// and are not treated as make variables.
func TestAddOptionsAnywhere(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		target  string
		ui      bool
		timeout string
		vars    map[string]string
	}{
		{"timeout after target", []string{"add", "all", "--timeout", "45m", "wet=1"}, "all", false, "45m", map[string]string{"wet": "1"}},
		{"ui after target", []string{"add", "all", "--ui"}, "all", true, "", nil},
		{"mixed order", []string{"add", "all", "wet=1", "--timeout", "45m"}, "all", false, "45m", map[string]string{"wet": "1"}},
		{"timeout equals after target", []string{"add", "all", "--timeout=30m"}, "all", false, "30m", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeMakefile(t)
			code, _, errw := runMain(Config{StateDir: st.Dir}, tc.args...)
			if code != ExitOK {
				t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
			}
			jobs, _ := st.Load()
			if len(jobs) != 1 {
				t.Fatalf("store = %+v", jobs)
			}
			j := jobs[0]
			if j.Target != tc.target {
				t.Fatalf("target = %q, want %q", j.Target, tc.target)
			}
			if j.UI != tc.ui {
				t.Fatalf("ui = %v, want %v", j.UI, tc.ui)
			}
			if tc.timeout != "" && j.MaxRun.String() != tc.timeout {
				t.Fatalf("max_run = %s, want %s", j.MaxRun, tc.timeout)
			}
			for k, v := range tc.vars {
				if j.Vars[k] != v {
					t.Fatalf("vars = %v, want %s=%s", j.Vars, k, v)
				}
			}
			if _, ok := j.Vars["timeout"]; ok {
				t.Fatalf("timeout was stored as a make var: %v", j.Vars)
			}
		})
	}
}

// TestAddHelpAfterTargetIsHelp: --help anywhere in argv prints help.
func TestAddHelpAfterTargetIsHelp(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "--help")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String()+errw.String(), "add") {
		t.Fatalf("help not recognized: stdout=%q stderr=%q", out.String(), errw.String())
	}
}

// TestAddUnknownFlagAfterTargetIsUsage: an unknown flag after the target is
// still a usage error, not a make variable.
func TestAddUnknownFlagAfterTargetIsUsage(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all", "--nope")
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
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
			start = end + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// --- resume-contract admission (away-agent-tasks proposal, lane R2) ---

// resumeActive stages an existing away-resume job for the current
// working directory (admit normalizes the folder before comparing).
func resumeActive(t *testing.T, st *store.Store, state job.State) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := pathutil.Normalize(wd)
	if err != nil {
		dir = wd
	}
	insertJob(t, st, job.Job{
		ID:     "abc123",
		Dir:    dir,
		Target: "away-resume",
		State:  state,
	})
}

// TestAddResumeMissingAwayRemainingRejects: adding away-resume without a
// literal, column-0 `away-remaining:` rule in the Makefile set is a
// rejection naming the missing target.
func TestAddResumeMissingAwayRemainingRejects(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	// Guard-before-seeding: the rejection must happen before any
	// seeding run is attempted.
	stubRemaining(t, func(_ context.Context, opts runner.Options) (runner.RunResult, error) {
		t.Errorf("seeding run invoked for target %q before the literal-rule guard", opts.Target)
		return runner.RunResult{}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "away-resume")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "away-remaining") {
		t.Fatalf("stderr = %q, want a rejection naming away-remaining", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateRejected {
		t.Fatalf("store = %+v, want one rejected record", jobs)
	}
}

// TestAddResumeSeedsCountFromAwayRemaining: with the contract rules
// present, the count is seeded by running away-remaining (never the job
// target itself) under the D37 cap; timeout/failure stays count-less,
// never a rejection.
func TestAddResumeSeedsCountFromAwayRemaining(t *testing.T) {
	cases := []struct {
		name  string
		res   runner.RunResult
		err   error
		count *int
	}{
		{"counted", func() runner.RunResult { c := 7; return runner.RunResult{Remaining: "yes", Count: &c} }(), nil, func() *int { c := 7; return &c }()},
		{"cap kill", runner.RunResult{Killed: true, KilledBy: runner.KilledByCap}, nil, nil},
		{"nonzero exit", runner.RunResult{ExitCode: 2}, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeResumeMakefile(t)
			stubRemaining(t, func(_ context.Context, opts runner.Options) (runner.RunResult, error) {
				if opts.Target != "away-remaining" {
					t.Errorf("seeding target = %q, want away-remaining", opts.Target)
				}
				return tc.res, tc.err
			})
			code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "away-resume")
			if code != ExitOK {
				t.Fatalf("exit = %d, want accepted (stderr: %s)", code, errw.String())
			}
			jobs, _ := st.Load()
			if len(jobs) != 1 || jobs[0].State != job.StateActive {
				t.Fatalf("store = %+v, want one active job", jobs)
			}
			if tc.count == nil && jobs[0].LastCount != nil {
				t.Fatalf("last_count = %v, want nil (count-less)", *jobs[0].LastCount)
			}
			if tc.count != nil && (jobs[0].LastCount == nil || *jobs[0].LastCount != *tc.count) {
				t.Fatalf("last_count = %v, want %d", jobs[0].LastCount, *tc.count)
			}
		})
	}
}

// TestAddResumeDuplicateActiveRefused: a second active away-resume for
// the same dir is refused (a stalled one counts as active too).
func TestAddResumeDuplicateActiveRefused(t *testing.T) {
	for _, state := range []job.State{job.StateActive, job.StateStalled, job.StateBlocked} {
		t.Run(string(state), func(t *testing.T) {
			st := admitFixture(t)
			writeResumeMakefile(t)
			resumeActive(t, st, state)
			stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
				return runner.RunResult{}, nil
			})
			code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "away-resume")
			if code != ExitRejected {
				t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
			}
			if !strings.Contains(errw.String(), "already "+string(state)) {
				t.Fatalf("stderr = %q, want a duplicate-active refusal", errw.String())
			}
		})
	}
}

// TestAddResumeDuplicateCaseFoldedRefused: the per-folder guard matches
// directories case-insensitively (pathutil.EqualFold), like the rest of
// the CLI; a stored dir differing only in case still blocks the add.
func TestAddResumeDuplicateCaseFoldedRefused(t *testing.T) {
	st := admitFixture(t)
	writeResumeMakefile(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := pathutil.Normalize(wd)
	if err != nil {
		dir = wd
	}
	insertJob(t, st, job.Job{
		ID:     "abc123",
		Dir:    strings.ToUpper(dir[:1]) + dir[1:],
		Target: "away-resume",
		State:  job.StateActive,
	})
	stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
		return runner.RunResult{}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "away-resume")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
}

// TestAddResumeTerminalDoesNotBlock: a done (or cancelled) away-resume
// job in the same folder does not block a fresh add.
func TestAddResumeTerminalDoesNotBlock(t *testing.T) {
	for _, state := range []job.State{job.StateDone, job.StateCancelled, job.StateFailed, job.StateRejected} {
		t.Run(string(state), func(t *testing.T) {
			st := admitFixture(t)
			writeResumeMakefile(t)
			resumeActive(t, st, state)
			count := 1
			stubRemaining(t, func(context.Context, runner.Options) (runner.RunResult, error) {
				return runner.RunResult{Remaining: "yes", Count: &count}, nil
			})
			code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "away-resume")
			if code != ExitOK {
				t.Fatalf("exit = %d, want accepted (stderr: %s)", code, errw.String())
			}
		})
	}
}

// TestAddOtherTargetsKeepRemainingSeeding: only away-resume gets the
// contract admission; other targets keep today's behaviour — seeding
// from a literal `remaining` rule, and an away-remaining rule alone
// neither seeds nor triggers a run.
func TestAddOtherTargetsKeepRemainingSeeding(t *testing.T) {
	st := admitFixture(t)
	writeResumeMakefile(t)
	stubRemaining(t, func(_ context.Context, opts runner.Options) (runner.RunResult, error) {
		t.Errorf("seeding run invoked for target %q", opts.Target)
		return runner.RunResult{}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].LastCount != nil {
		t.Fatalf("store = %+v, want one accepted count-less job", jobs)
	}
}
