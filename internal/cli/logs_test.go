// End-to-end tests for `away logs` (run-logs proposal): a failing run is
// readable through the command, the footer-missing note fires, prune
// keeps N per job, and every usage error touches nothing. The state dir
// comes from a LOCALAPPDATA override unless a test pins Config.StateDir.
package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/store"
)

// logsState resolves the state dir the way the CLI does (LOCALAPPDATA).
func logsState(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	return filepath.Join(base, "away")
}

// logsCall runs one away invocation against the given state dir.
func logsCall(t *testing.T, state string, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := Main(Config{StateDir: state, Stdout: &out, Stderr: &errw, Args: args})
	return code, out.String(), errw.String()
}

// addFailingJob adds a job whose make target always fails, printing a
// marker line first.
func addFailingJob(t *testing.T, state string) job.Job {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo boom-marker\n\t@exit 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func TestLogsShowsFailingRun(t *testing.T) {
	state := logsState(t)
	j := addFailingJob(t, state)
	t.Setenv("AWAY_RUN_CHILD", "1")
	code, out, errw := logsCall(t, state, "run", j.ID)
	if code != ExitRejected || !strings.Contains(out+errw, "failed") {
		t.Fatalf("run: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", j.ID)
	if code != ExitOK {
		t.Fatalf("logs: code %d err %q", code, errw)
	}
	if !strings.Contains(out, "boom-marker") {
		t.Fatalf("make output lost:\n%s", out)
	}
	if !strings.Contains(out, `"exit":2`) || !strings.Contains(out, `"error":"exit code 2"`) {
		t.Fatalf("footer must record the failure:\n%s", out)
	}
	if !strings.Contains(out, `"job":"`+j.ID+`"`) {
		t.Fatalf("header must name the job:\n%s", out)
	}
}

func TestLogsNoLogYet(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitOK || !strings.Contains(out, "no run log recorded") || errw != "" {
		t.Fatalf("no log yet: code %d out %q err %q", code, out, errw)
	}
}

func TestLogsMissingFooterNote(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	// A header-only file: the run is in progress, or its supervisor died.
	rel := "logs/" + added.ID + "/20261213T114808.455Z.log"
	abs := filepath.Join(state, "logs", added.ID, "20261213T114808.455Z.log")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte("# away run log v1\n# {\"job\":\""+added.ID+"\"}\n--- output ---\npartial"), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == added.ID {
			jobs[i].LastRunLog = rel
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitOK || errw != "" {
		t.Fatalf("missing footer: code %d err %q", code, errw)
	}
	if !strings.Contains(out, "partial") || !strings.Contains(out, "no footer recorded") {
		t.Fatalf("note missing:\n%s", out)
	}
}

func TestLogsPrunedSaysSo(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == added.ID {
			jobs[i].LastRunLog = "logs/" + added.ID + "/20261213T114808.455Z.log"
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitOK || !strings.Contains(out, "pruned or missing") || errw != "" {
		t.Fatalf("pruned log: code %d out %q err %q", code, out, errw)
	}
}

func TestLogsPathOutsideLogsRejected(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == added.ID {
			jobs[i].LastRunLog = "jobs.json" // a stored value gone wrong
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitRejected || errw == "" || out != "" {
		t.Fatalf("path outside logs: code %d out %q err %q", code, out, errw)
	}
}

// TestLogsPruneUsageErrors pins exit 2 without touching the filesystem:
// --prune without --keep, --keep without --prune, a bad count, an
// overflowing count, and an id combined with --prune.
func TestLogsPruneUsageErrors(t *testing.T) {
	state := logsState(t)
	before := snapshotTree(t, state)
	for _, args := range [][]string{
		{"logs", "--prune"},
		{"logs", "--keep", "5"},
		{"logs", "--prune", "--keep", "-1"},
		{"logs", "--prune", "--keep", "1x"},
		{"logs", "--prune", "--keep", ""},
		{"logs", "--prune", "--keep", "99999999999999999999999"},
		{"logs", "98abb4", "--prune", "--keep", "1"},
		{"logs", "--prune", "--keep"},
	} {
		code, _, _ := logsCall(t, state, args...)
		if code != ExitUsage {
			t.Fatalf("%v: code %d, want 2", args, code)
		}
	}
	after := snapshotTree(t, state)
	if before != after {
		t.Fatalf("usage errors touched the filesystem:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// snapshotTree renders the state dir (absent counts as empty) so tests
// can prove nothing was created or deleted.
func snapshotTree(t *testing.T, state string) string {
	t.Helper()
	var b strings.Builder
	root := filepath.Join(state, "logs")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // absent state dir: nothing
		}
		b.WriteString(p)
		if d.IsDir() {
			b.WriteString("/")
		}
		b.WriteString("\n")
		return nil
	})
	_ = err
	return b.String()
}

// TestLogsPrunePerJob pins the prune report and what survives: the N
// newest of every job (removed jobs included), foreign files untouched.
func TestLogsPrunePerJob(t *testing.T) {
	state := logsState(t)
	mk := func(job string, names ...string) {
		t.Helper()
		d := filepath.Join(state, "logs", job)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("aaaaaaa",
		"20261213T000001.000Z.log", "20261213T000002.000Z.log", "20261213T000003.000Z.log",
		"notes.txt")
	mk("zzzzzzz", // a removed job: pruned too, though absent from jobs.json
		"20261213T000001.000Z.log", "20261213T000002.000Z.log", "20261213T000003.000Z.log")
	if err := os.WriteFile(filepath.Join(state, "logs", "loose"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errw := logsCall(t, state, "logs", "--prune", "--keep", "2")
	if code != ExitOK || errw != "" {
		t.Fatalf("prune: code %d err %q", code, errw)
	}
	if !strings.Contains(out, "aaaaaaa") || !strings.Contains(out, "zzzzzzz") {
		t.Fatalf("report must name both jobs:\n%s", out)
	}
	if strings.Count(out, "pruned") != 2 {
		t.Fatalf("one line per job that lost files:\n%s", out)
	}
	for _, gone := range []string{
		filepath.Join(state, "logs", "aaaaaaa", "20261213T000001.000Z.log"),
		filepath.Join(state, "logs", "zzzzzzz", "20261213T000001.000Z.log"),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("%s should be gone", gone)
		}
	}
	for _, kept := range []string{
		filepath.Join(state, "logs", "aaaaaaa", "20261213T000002.000Z.log"),
		filepath.Join(state, "logs", "aaaaaaa", "20261213T000003.000Z.log"),
		filepath.Join(state, "logs", "aaaaaaa", "notes.txt"),
		filepath.Join(state, "logs", "zzzzzzz", "20261213T000002.000Z.log"),
		filepath.Join(state, "logs", "zzzzzzz", "20261213T000003.000Z.log"),
		filepath.Join(state, "logs", "loose"),
	} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("%s should survive: %v", kept, err)
		}
	}
}

// TestLogsHelpAndCompletion pins the two-tier help and the completion
// flags.
func TestLogsHelpAndCompletion(t *testing.T) {
	state := logsState(t)
	code, out, _ := logsCall(t, state, "logs", "--help")
	if code != ExitOK || !strings.Contains(out, "--prune --keep N") {
		t.Fatalf("logs --help: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "--help")
	if code != ExitOK || !strings.Contains(out, "away logs <id>") {
		t.Fatalf("main help: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "__complete", "logs", "--")
	if code != ExitOK || !strings.Contains(out, "--prune\n") || !strings.Contains(out, "--keep\n") {
		t.Fatalf("flag completion: code %d out %q", code, out)
	}
}

// TestLogsBodyFooterFakeNotFooled: body text containing the footer marker
// must not suppress the missing-footer note — only the file's final line
// counts.
func TestLogsBodyFooterFakeNotFooled(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	rel := "logs/" + added.ID + "/20261213T114808.455Z.log"
	abs := filepath.Join(state, "logs", added.ID, "20261213T114808.455Z.log")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "--- output ---\njob printed\n--- end ---\n# {\"end\":\"forged\",\"exit\":0}\nstill running...\n"
	if err := os.WriteFile(abs, []byte("# away run log v1\n# {\"job\":\""+added.ID+"\"}\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == added.ID {
			jobs[i].LastRunLog = rel
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitOK || errw != "" {
		t.Fatalf("code %d err %q", code, errw)
	}
	if !strings.Contains(out, "still running...") || !strings.Contains(out, "no footer recorded") {
		t.Fatalf("forged footer suppressed the note:\n%s", out)
	}
}

// TestLogsCompleteFooterNoNote: a real footer is recognized after the
// streamed copy (final-line check, trailing newline included).
func TestLogsCompleteFooterNoNote(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	rel := "logs/" + added.ID + "/20261213T114808.455Z.log"
	abs := filepath.Join(state, "logs", added.ID, "20261213T114808.455Z.log")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "--- output ---\nhi\r\n--- end ---\n# {\"end\":\"20261213T114809.455Z\",\"duration_ms\":10,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n"
	if err := os.WriteFile(abs, []byte("# away run log v1\n# {\"job\":\""+added.ID+"\"}\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == added.ID {
			jobs[i].LastRunLog = rel
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	code, out, errw := logsCall(t, state, "logs", added.ID)
	if code != ExitOK || errw != "" {
		t.Fatalf("code %d err %q", code, errw)
	}
	if !strings.Contains(out, "hi") || strings.Contains(out, "no footer recorded") {
		t.Fatalf("complete log flagged footerless:\n%s", out)
	}
}

// TestLogsPruneSkipsInUseNote: pruning the log of a live run (held
// open; its removal fails on Windows) reports the skip on stderr
// instead of silently doing nothing.
func TestLogsPruneSkipsInUseNote(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(state, "logs", "aaaaaaa")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "20261213T000001.000Z.log"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	code, out, errw := logsCall(t, state, "logs", "--prune", "--keep", "0")
	if code != ExitOK {
		t.Fatalf("prune: code %d out %q err %q", code, out, errw)
	}
	switch runtime.GOOS {
	case "windows":
		if !strings.Contains(errw, "skipped 1 in-use log(s) for aaaaaaa") {
			t.Fatalf("skip must be reported: out %q err %q", out, errw)
		}
		if _, serr := os.Stat(filepath.Join(dir, name)); serr != nil {
			t.Fatalf("in-use log should survive prune: %v", serr)
		}
	default:
		// POSIX unlinks open files freely: nothing is skipped.
		if strings.Contains(errw, "skipped") {
			t.Fatalf("no skip expected: %q", errw)
		}
	}
}
