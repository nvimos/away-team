//go:build slow

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
)

// TestLogsDotSingleJob pins `logs .` with exactly one job in the
// current folder: byte-for-byte the id form, stdout and stderr
// separate (newest body, -1, and a clamped -200 with its showing
// line).
func TestLogsDotSingleJob(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	for sec := 1; sec <= 3; sec++ {
		writeRunLog(t, state, j.ID, fmt.Sprintf("20261213T00000%d.000Z.log", sec), selectionBody(sec))
	}
	chdir(t, dir)

	codeDot, outDot, errDot := logsCall(t, state, "logs", ".")
	codeID, outID, errID := logsCall(t, state, "logs", j.ID)
	if codeDot != ExitOK || codeID != ExitOK || outDot != outID || errDot != errID {
		t.Fatalf("logs . vs logs %s: codes %d/%d out %q/%q err %q/%q", j.ID, codeDot, codeID, outDot, outID, errDot, errID)
	}
	if outDot != selectionBody(3) || errDot != "" {
		t.Fatalf("logs .: out %q err %q, want newest body and no stderr", outDot, errDot)
	}
	for _, tc := range []struct {
		tok     string
		wantSec int
		wantErr string
	}{
		{"-1", 2, "away logs: showing -1\n"},
		{"-200", 1, "away logs: showing -2\n"}, // clamped to the oldest of 3
	} {
		codeDot, outDot, errDot = logsCall(t, state, "logs", ".", tc.tok)
		codeID, outID, errID = logsCall(t, state, "logs", j.ID, tc.tok)
		if codeDot != ExitOK || outDot != outID || errDot != errID || outDot != selectionBody(tc.wantSec) || errDot != tc.wantErr {
			t.Fatalf("%s: dot code %d out %q err %q; id out %q err %q; want sec %d err %q",
				tc.tok, codeDot, outDot, errDot, outID, errID, tc.wantSec, tc.wantErr)
		}
	}
}

// TestLogsDotSingleJobNoLog: a never-run single folder job shows the
// existing no-log line (exit 0, no showing line even with -1).
func TestLogsDotSingleJobNoLog(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	chdir(t, dir)
	want := "no run log recorded for " + j.ID + ": it has not run yet\n"
	for _, args := range [][]string{{"logs", "."}, {"logs", ".", "-1"}, {"logs", j.ID}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != "" {
			t.Fatalf("%v: code %d out %q err %q, want %q", args, code, out, errw, want)
		}
	}
}

// TestLogsDotSeveralJobs pins `logs .` in a folder with two jobs
// (and a third job in another folder): stdout byte-for-byte
// `list --logs .`, exactly one stderr hint naming 2 jobs, `logs -l .`
// with the same stdout and no hint, and `logs . -1` a usage error.
func TestLogsDotSeveralJobs(t *testing.T) {
	state := logsState(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	jA1 := addStateJob(t, state, dirA, job.StateDone, "all")
	jA2 := addStateJob(t, state, dirA, job.StateFailed, "other")
	jB := addStateJob(t, state, dirB, job.StateDone, "all")
	writeRunLog(t, state, jA1.ID, "20261213T000001.000Z.log", "a")
	writeRunLog(t, state, jA2.ID, "20261213T000001.000Z.log", "bb")
	writeRunLog(t, state, jB.ID, "20261213T000001.000Z.log", "ccc")
	writeRunLog(t, state, "orphan0", "20261213T000001.000Z.log", "dddd")
	chdir(t, dirA)

	want := wantLogGroups(state, map[string][]string{
		jA1.ID: {"2026-12-13-0000  1  " + filepath.Base(dirA) + "  all"},
		jA2.ID: {"2026-12-13-0000  2  " + filepath.Base(dirA) + "  other"},
	})
	code, listOut, listErr := logsCall(t, state, "list", "--logs", ".")
	if code != ExitOK || listOut != want || listErr != logsDirLine(state) {
		t.Fatalf("list --logs .: code %d out %q err %q, want %q err %q", code, listOut, listErr, want, logsDirLine(state))
	}
	code, out, errw := logsCall(t, state, "logs", ".")
	if code != ExitOK || out != want || errw != logsDirLine(state)+"away logs: 2 jobs in this folder; name one to read a log\n" {
		t.Fatalf("logs .: code %d out %q err %q, want %q plus logs dir and the 2-job hint", code, out, errw, want)
	}
	if strings.Contains(out, jB.ID) || strings.Contains(out, "orphan0") {
		t.Fatalf("logs . must stay in folder A:\n%s", out)
	}
	code, out, errw = logsCall(t, state, "logs", "-l", ".")
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("logs -l .: code %d out %q err %q, want %q and logs dir on stderr", code, out, errw, want)
	}
	wantUsageErr := "away logs: several jobs in this folder; name one to read a log\n" +
		"usage: away logs <id>         [-N]  [-v]  [-r]\n" +
		"       away logs .            [-N]  [-v]  [-r]\n" +
		"       away logs -l [<id>|.]        [-v]  [-r]\n" +
		"       away logs --prune --keep N\n"
	code, out, errw = logsCall(t, state, "logs", ".", "-1")
	if code != ExitUsage || out != "" || errw != wantUsageErr {
		t.Fatalf("logs . -1: code %d out %q err %q, want 2, no stdout, %q", code, out, errw, wantUsageErr)
	}
}

// TestLogsListDotEqualsListLogsDot pins `logs -l .` ==
// `list --logs .` byte-for-byte, including a folder job with no
// files (omitted) and the empty case.
func TestLogsListDotEqualsListLogsDot(t *testing.T) {
	state := logsState(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	jA1 := addStateJob(t, state, dirA, job.StateDone, "all")
	jA2 := addStateJob(t, state, dirA, job.StateDone, "other") // no files: omitted
	jB := addStateJob(t, state, dirB, job.StateDone, "all")
	writeRunLog(t, state, jA1.ID, "20261213T000001.000Z.log", "x")
	writeRunLog(t, state, jB.ID, "20261213T000001.000Z.log", "yy")
	chdir(t, dirA)

	want := wantLogGroups(state, map[string][]string{jA1.ID: {"2026-12-13-0000  1  " + filepath.Base(dirA) + "  all"}})
	for _, args := range [][]string{{"logs", "-l", "."}, {"logs", ".", "-l"}, {"list", "--logs", "."}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) || strings.Contains(out, jA2.ID) {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q without the fileless job", args, code, out, errw, want, logsDirLine(state))
		}
	}
	// Empty case: a folder with no jobs at all lists nothing.
	chdir(t, t.TempDir())
	for _, args := range [][]string{{"logs", "-l", "."}, {"list", "--logs", "."}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != "no run logs found\n" || errw != logsDirLine(state) {
			t.Fatalf("%v empty: code %d out %q err %q, want logs dir %q", args, code, out, errw, logsDirLine(state))
		}
	}
}

// TestLogsDotEmptyFolder pins the zero-jobs body form, the usage
// guards around ".", and that ./, .. and state words stay job-id
// lookups while <id> and unrestricted -l are unchanged.
func TestLogsDotEmptyFolder(t *testing.T) {
	state := logsState(t)
	dirB := t.TempDir()
	jB := addStateJob(t, state, dirB, job.StateDone, "all")
	writeRunLog(t, state, jB.ID, "20261213T000007.000Z.log", selectionBody(7))
	chdir(t, t.TempDir()) // no jobs in this folder

	code, out, errw := logsCall(t, state, "logs", ".")
	if code != ExitOK || out != "no jobs in this folder\n" || errw != "" {
		t.Fatalf("logs .: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", ".", "-1")
	if code != ExitOK || out != "no jobs in this folder\n" || errw != "" {
		t.Fatalf("logs . -1 empty: code %d out %q err %q", code, out, errw)
	}
	for _, args := range [][]string{
		{"logs", ".", "--prune", "--keep", "1"},
		{"logs", ".", "extra"},
		{"logs", "-l", ".", "-1"},
		{"logs", ".", "-l", "-1"},
	} {
		code, out, _ = logsCall(t, state, args...)
		if code != ExitUsage || out != "" {
			t.Fatalf("%v: code %d out %q, want 2 and no stdout", args, code, out)
		}
	}
	for _, args := range [][]string{
		{"logs", "./"},
		{"logs", ".."},
		{"logs", "done"},
	} {
		code, out, errw = logsCall(t, state, args...)
		if code != ExitRejected || out != "" || !strings.Contains(errw, "away logs:") {
			t.Fatalf("%v: code %d out %q err %q, want a job-id lookup error at 1", args, code, out, errw)
		}
	}
	// Unchanged forms still work from the empty folder.
	code, out, errw = logsCall(t, state, "logs", jB.ID)
	if code != ExitOK || out != selectionBody(7) || errw != "" {
		t.Fatalf("logs <id>: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", "-l")
	want := wantLogGroups(state, map[string][]string{jB.ID: {
		"2026-12-13-0000  " + fmt.Sprint(len(selectionBody(7))) + "  " + filepath.Base(dirB) + "  all",
	}})
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("logs -l: code %d out %q err %q, want %q err %q", code, out, errw, want, logsDirLine(state))
	}
}

// TestLogsDotMissingFooterEqualsID: the single-job dot form goes
// through the same streaming path as the id form, missing-footer
// note included.
func TestLogsDotMissingFooterEqualsID(t *testing.T) {
	state := logsState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261213T114808.455Z.log", "# away run log v1\npartial-no-footer")
	chdir(t, dir)
	codeDot, outDot, errDot := logsCall(t, state, "logs", ".")
	codeID, outID, errID := logsCall(t, state, "logs", j.ID)
	if codeDot != ExitOK || outDot != outID || errDot != errID || !strings.Contains(outDot, "no footer recorded") {
		t.Fatalf("dot %d/%q/%q vs id %d/%q/%q, want equal output with the footer note",
			codeDot, outDot, errDot, codeID, outID, errID)
	}
}

// TestLogsDotNoSubfolders: a job in a subfolder of the current
// folder is not a folder job (the jobsInDir exact-folder rule).
func TestLogsDotNoSubfolders(t *testing.T) {
	state := logsState(t)
	parent := t.TempDir()
	sub := parent + string(os.PathSeparator) + "sub"
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	jSub := addStateJob(t, state, sub, job.StateDone, "all")
	writeRunLog(t, state, jSub.ID, "20261213T000001.000Z.log", selectionBody(1))
	chdir(t, parent)
	code, out, errw := logsCall(t, state, "logs", ".")
	if code != ExitOK || out != "no jobs in this folder\n" || errw != "" {
		t.Fatalf("logs . from parent: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", "-l", ".")
	if code != ExitOK || out != "no run logs found\n" || errw != logsDirLine(state) {
		t.Fatalf("logs -l . from parent: code %d out %q err %q, want logs dir %q", code, out, errw, logsDirLine(state))
	}
}

// TestLogsDotEmptyCreatesNoState: with no store at all, `logs .`
// answers from an empty load and creates nothing.
func TestLogsDotEmptyCreatesNoState(t *testing.T) {
	state := logsState(t)
	chdir(t, t.TempDir())
	code, out, errw := logsCall(t, state, "logs", ".")
	if code != ExitOK || out != "no jobs in this folder\n" || errw != "" {
		t.Fatalf("logs .: code %d out %q err %q", code, out, errw)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("empty folder must not create state %s (stat err %v)", state, err)
	}
}
