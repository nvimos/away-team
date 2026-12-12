package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"away/internal/job"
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
