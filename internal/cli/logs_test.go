//go:build slow

// End-to-end tests for `away logs` (run-logs proposal): a failing run is
// readable through the command, the footer-missing note fires, prune
// keeps N per job, and every usage error touches nothing. The state dir
// comes from a LOCALAPPDATA override unless a test pins Config.StateDir.
package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/store"
)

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
	for _, want := range []string{"away logs <id>", "[-N] [-v] [-r]", "away logs .", "away logs -l [<id>|.]", "away logs --prune --keep N", "showing -<k>", "--list", "-v, --verbose", "-r, --reverse", "no jobs in this folder"} {
		if !strings.Contains(out, want) {
			t.Fatalf("logs --help lacks %q:\n%s", want, out)
		}
	}
	code, out, _ = logsCall(t, state, "--help")
	if code != ExitOK || !strings.Contains(out, "away logs <id>") {
		t.Fatalf("main help: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "-hh")
	if code != ExitOK || !strings.Contains(out, "away list [.] [<state>]") || !strings.Contains(out, "--logs") {
		t.Fatalf("state-section list line lacks list/--logs: code %d out %q", code, out)
	}
	if !strings.Contains(out, "away logs <id>|.") || !strings.Contains(out, "away logs -l [<id>|.]") {
		t.Fatalf("-hh state section lacks the logs . forms: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "__complete", "logs", "--")
	if code != ExitOK || !strings.Contains(out, "--prune\n") || !strings.Contains(out, "--keep\n") || !strings.Contains(out, "--list\n") ||
		!strings.Contains(out, "--verbose\n") || !strings.Contains(out, "--reverse\n") {
		t.Fatalf("flag completion: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "__complete", "logs", "-")
	if code != ExitOK || !strings.Contains(out, "-l\n") {
		t.Fatalf("logs -l completion: code %d out %q", code, out)
	}
	code, out, _ = logsCall(t, state, "__complete", "list", "--")
	if code != ExitOK || !strings.Contains(out, "--logs\n") {
		t.Fatalf("list --logs completion: code %d out %q", code, out)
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

// TestLogsListSingleJob pins `logs -l <id>` and `logs --list <id>`:
// "<id>  <timestamp>  <bytes>  <dir-basename>  <target>" lines,
// newest-first with the collision suffix numeric (-10 newer than -2),
// same-minute files keeping their own lines in raw recency order,
// foreign files and loose files under logs/ ignored, exit 0, and the
// logs root on stderr.
func TestLogsListSingleJob(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261213T000001.000Z.log", "d")
	writeRunLog(t, state, j.ID, "20261213T114808.455Z.log", "aa")
	writeRunLog(t, state, j.ID, "20261213T114808.455Z-2.log", "bbb")
	writeRunLog(t, state, j.ID, "20261213T114808.455Z-10.log", "cccc")
	writeRunLog(t, state, j.ID, "notes.txt", "foreign")
	writeRunLog(t, state, "", "20261213T000009.000Z.log", "loose")
	base := filepath.Base(dir)
	want := wantLogGroups(state, map[string][]string{j.ID: {
		"2026-12-13-1148  4  " + base + "  all",
		"2026-12-13-1148  3  " + base + "  all",
		"2026-12-13-1148  2  " + base + "  all",
		"2026-12-13-0000  1  " + base + "  all",
	}})
	for _, args := range [][]string{
		{"logs", "-l", j.ID},
		{"logs", "--list", j.ID},
		{"logs", "-l", j.ID[:1]}, // unique prefix resolves like findJob
	} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want out %q err %q", args, code, out, errw, want, logsDirLine(state))
		}
	}
}

// TestLogsListAllGrouped pins `logs -l` with no id and the identical
// `list --logs` listing: every job directory under logs/ with one
// line per file carrying id, dir basename and target (an orphan with
// no store job gets "-" placeholders), ids sorted, foreign-only
// directories omitted, logs root on stderr.
func TestLogsListAllGrouped(t *testing.T) {
	state := logsState(t)
	dir1, dir2 := t.TempDir(), t.TempDir()
	j1 := addStateJob(t, state, dir1, job.StateDone, "all")
	j2 := addStateJob(t, state, dir2, job.StateFailed, "build")
	writeRunLog(t, state, j1.ID, "20261213T000001.000Z.log", "x")
	writeRunLog(t, state, j1.ID, "20261213T000002.000Z.log", "xx")
	writeRunLog(t, state, j2.ID, "20261213T000001.000Z.log", "xxx")
	writeRunLog(t, state, "orphan0", "20261213T000001.000Z.log", "xxxx")
	writeRunLog(t, state, "foreign0", "notes.txt", "x")
	want := wantLogGroups(state, map[string][]string{
		j1.ID:     {"2026-12-13-0000  2  " + filepath.Base(dir1) + "  all", "2026-12-13-0000  1  " + filepath.Base(dir1) + "  all"},
		j2.ID:     {"2026-12-13-0000  3  " + filepath.Base(dir2) + "  build"},
		"orphan0": {"2026-12-13-0000  4  -  -"},
	})
	for _, args := range [][]string{{"logs", "-l"}, {"logs", "--list"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want out %q err %q", args, code, out, errw, want, logsDirLine(state))
		}
	}
}

// TestLogsListEmptyAndUnknown pins the single-id exit codes: a
// known job without logs gets the no-log message at exit 0; an
// unknown id is the findJob error at exit 1.
func TestLogsListEmptyAndUnknown(t *testing.T) {
	state := logsState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	code, out, errw := logsCall(t, state, "logs", "-l", j.ID)
	want := "no run log recorded for " + j.ID + ": it has not run yet\n"
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("known job no files: code %d out %q err %q, want %q err %q", code, out, errw, want, logsDirLine(state))
	}
	unknown := "000000"
	if j.ID[0] == '0' {
		unknown = "100000"
	}
	code, out, errw = logsCall(t, state, "logs", "-l", unknown)
	if code != ExitRejected || out != "" || !strings.Contains(errw, "away logs:") || !strings.Contains(errw, unknown) {
		t.Fatalf("unknown id: code %d out %q err %q", code, out, errw)
	}
}

// TestLogsListNoLogsAtAll pins the all-form empty outcome for both
// commands: a message on stdout, the logs root on stderr, exit 0, and
// no state created.
func TestLogsListNoLogsAtAll(t *testing.T) {
	state := logsState(t)
	for _, args := range [][]string{{"logs", "-l"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != "no run logs found\n" || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want out %q err %q", args, code, out, errw, "no run logs found\n", logsDirLine(state))
		}
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("listing must not create state %s (stat err %v)", state, err)
	}
}

// selectionBody is one fabricated log file's content: a marker
// naming its second, then a real footer line so no footer note
// follows it.
func selectionBody(sec int) string {
	return fmt.Sprintf("body-%02d\n--- end ---\n# {\"end\":\"20261213T000010.000Z\",\"duration_ms\":1,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n", sec)
}

// TestLogsSelectionByRecency pins -N selection over 10 fabricated
// logs: no index and -0 show the newest, -1/-2 the next older two,
// -200 clamps to the oldest with "showing -9" — stdout and stderr
// captured separately, and on one shared stream the showing line
// provably lands after the body. Selection follows recency order,
// not last_run_log (pointed at the middle file here).
func TestLogsSelectionByRecency(t *testing.T) {
	state := logsState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	for sec := 1; sec <= 10; sec++ {
		writeRunLog(t, state, j.ID, fmt.Sprintf("20261213T0000%02d.000Z.log", sec), selectionBody(sec))
	}
	st := &store.Store{Dir: state}
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].ID == j.ID {
			jobs[i].LastRunLog = "logs/" + j.ID + "/20261213T000005.000Z.log"
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args    []string
		wantSec int
		wantErr string
	}{
		{nil, 10, ""},
		{[]string{"-0"}, 10, "away logs: showing 0\n"},
		{[]string{"-1"}, 9, "away logs: showing -1\n"},
		{[]string{"-2"}, 8, "away logs: showing -2\n"},
		{[]string{"-200"}, 1, "away logs: showing -9\n"},
	} {
		code, out, errw := logsCall(t, state, append([]string{"logs", j.ID}, tc.args...)...)
		if code != ExitOK || out != selectionBody(tc.wantSec) || errw != tc.wantErr {
			t.Fatalf("%v: code %d out %q err %q, want sec %d err %q", tc.args, code, out, errw, tc.wantSec, tc.wantErr)
		}
	}
	// One shared stream proves the showing line is written after
	// the log body, not just that the separate streams match.
	var buf bytes.Buffer
	code := Main(Config{StateDir: state, Stdout: &buf, Stderr: &buf, Args: []string{"logs", j.ID, "-200"}})
	if want := selectionBody(1) + "away logs: showing -9\n"; code != ExitOK || buf.String() != want {
		t.Fatalf("combined stream: code %d out %q, want %q", code, buf.String(), want)
	}
}

// TestLogsSelectionNoFiles pins the explicit-index empty case: the
// no-log message at exit 0 and no showing line.
func TestLogsSelectionNoFiles(t *testing.T) {
	state := logsState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	want := "no run log recorded for " + j.ID + ": it has not run yet\n"
	for _, tok := range []string{"-0", "-1", "-200"} {
		code, out, errw := logsCall(t, state, "logs", j.ID, tok)
		if code != ExitOK || out != want || errw != "" {
			t.Fatalf("%s: code %d out %q err %q, want %q and no showing line", tok, code, out, errw, want)
		}
	}
}

// TestLogsListAndIndexUsageErrors pins exit 2 for -l combined with
// --prune/--keep or an index, multiple/leading/overflowing indexes,
// and unknown flags — none of which touches the files.
func TestLogsListAndIndexUsageErrors(t *testing.T) {
	state := logsState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261213T000001.000Z.log", "x")
	for _, args := range [][]string{
		{"logs", "-l", "--prune", "--keep", "1"},
		{"logs", "-l", j.ID, "--prune", "--keep", "1"},
		{"logs", "--list", "--prune", "--keep", "1"},
		{"logs", j.ID, "-l", "-1"},
		{"logs", j.ID, "-1", "-l"},
		{"logs", j.ID, "-1", "-2"},
		{"logs", "-1", j.ID}, // a leading-dash first arg stays an error
		{"logs", "-1"},
		{"logs", "-200", j.ID},
		{"logs", j.ID, "-x"},
		{"logs", j.ID, "-1x"},
		{"logs", j.ID, "-99999999999999999999999"},
		{"logs", j.ID, "extra"},
		{"logs"},
	} {
		code, _, _ := logsCall(t, state, args...)
		if code != ExitUsage {
			t.Fatalf("%v: code %d, want 2", args, code)
		}
	}
	// Nothing was pruned or damaged by the usage errors.
	code, out, errw := logsCall(t, state, "logs", "-l", j.ID)
	want := wantLogGroups(state, map[string][]string{j.ID: {"2026-12-13-0000  1  " + filepath.Base(j.Dir) + "  all"}})
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("after usage errors: code %d out %q err %q, want out %q", code, out, errw, want)
	}
}

// TestListLogsRestrictions pins `list --logs .` (current folder,
// via jobsInDir) and `list --logs <state>` (store jobs in that
// state), alone and combined: orphans drop out under either
// restriction, unrestricted keeps them.
func TestListLogsRestrictions(t *testing.T) {
	state := logsState(t)
	dirA := t.TempDir()
	dirB := t.TempDir()
	jA := addStateJob(t, state, dirA, job.StateDone, "all")
	jB := addStateJob(t, state, dirB, job.StateFailed, "all")
	jC := addStateJob(t, state, dirB, job.StateDone, "other")
	writeRunLog(t, state, jA.ID, "20261213T000001.000Z.log", "a")
	writeRunLog(t, state, jB.ID, "20261213T000001.000Z.log", "bb")
	writeRunLog(t, state, jC.ID, "20261213T000001.000Z.log", "ccc")
	writeRunLog(t, state, "orphan0", "20261213T000001.000Z.log", "dddd")
	one := func(body, dir, target string) []string {
		return []string{"2026-12-13-0000  " + fmt.Sprint(len(body)) + "  " + filepath.Base(dir) + "  " + target}
	}
	all := wantLogGroups(state, map[string][]string{
		jA.ID: one("a", dirA, "all"), jB.ID: one("bb", dirB, "all"),
		jC.ID: one("ccc", dirB, "other"), "orphan0": {"2026-12-13-0000  4  -  -"},
	})
	code, out, errw := logsCall(t, state, "list", "--logs")
	if code != ExitOK || out != all || errw != logsDirLine(state) {
		t.Fatalf("unrestricted: code %d out %q err %q, want %q err %q", code, out, errw, all, logsDirLine(state))
	}
	code, out, errw = logsCall(t, state, "list", "--logs", "failed")
	want := wantLogGroups(state, map[string][]string{jB.ID: one("bb", dirB, "all")})
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("state restriction: code %d out %q err %q, want %q err %q", code, out, errw, want, logsDirLine(state))
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(dirB); err != nil {
		t.Fatal(err)
	}
	code, out, errw = logsCall(t, state, "list", "--logs", ".")
	want = wantLogGroups(state, map[string][]string{
		jB.ID: one("bb", dirB, "all"), jC.ID: one("ccc", dirB, "other"),
	})
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("dot restriction: code %d out %q err %q, want %q err %q", code, out, errw, want, logsDirLine(state))
	}
	code, out, errw = logsCall(t, state, "list", "--logs", ".", "failed")
	want = wantLogGroups(state, map[string][]string{jB.ID: one("bb", dirB, "all")})
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("dot+state restriction: code %d out %q err %q, want %q err %q", code, out, errw, want, logsDirLine(state))
	}
}

// TestListLogsUsageErrors pins exit 2 for --logs combined with
// --json or -v/--verbose, and for an unknown state filter.
func TestListLogsUsageErrors(t *testing.T) {
	state := logsState(t)
	for _, args := range [][]string{
		{"list", "--logs", "--json"},
		{"list", "--json", "--logs"},
		{"list", "--logs", "-v"},
		{"list", "--logs", "--verbose"},
		{"list", "--logs", "bogusstate"},
	} {
		code, _, _ := logsCall(t, state, args...)
		if code != ExitUsage {
			t.Fatalf("%v: code %d, want 2", args, code)
		}
	}
}
