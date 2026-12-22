// Fast tests for TASK-345 log-listing columns, colours and the stderr
// logs-root line, plus the matching job-id colour in `away list`.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"away/internal/job"
)

// forceListColor overrides the list/log colour level seam for one test.
func forceListColor(t *testing.T, level colorLevel) {
	t.Helper()
	old := listColorLevel
	listColorLevel = func(io.Writer) colorLevel { return level }
	t.Cleanup(func() { listColorLevel = old })
}

func TestListJobIDColoredLikeDir(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j := addStateJob(t, state, dir, job.StateDone, "all")
	forceListColor(t, colorTruecolor)
	code, out, errw := logsCall(t, state, "list")
	if code != ExitOK || errw != "" {
		t.Fatalf("list: code %d err %q", code, errw)
	}
	home, _ := os.UserHomeDir()
	wantID := "id: " + colorizeDir(colorTruecolor, j.Dir, j.ID) + "\n"
	wantDir := "dir: " + tildeDir(j.Shown(), home) + " target: all"
	if !strings.Contains(out, wantID) {
		t.Fatalf("job id not coloured with the dir colour:\n%q\nwant %q", out, wantID)
	}
	if !strings.Contains(out, wantDir) {
		t.Fatalf("dir line colour wrong:\n%q\nwant %q", out, wantDir)
	}
}

func TestLogsListingColumnsColorAndStderr(t *testing.T) {
	state := logsState(t)
	root := t.TempDir()
	dirA := filepath.Join(root, "nvimos-away-team")
	dirB := filepath.Join(root, "moo")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	jA := addStateJob(t, state, dirA, job.StateDone, "all")
	jB := addStateJob(t, state, dirB, job.StateFailed, "deploy")
	writeRunLog(t, state, jA.ID, "20261213T000002.000Z.log", "xx")
	writeRunLog(t, state, jA.ID, "20261213T000001.000Z.log", "x")
	writeRunLog(t, state, jB.ID, "20261213T000001.000Z.log", "xxx")
	writeRunLog(t, state, "orphan0", "20261213T000001.000Z.log", "xxxx")

	forceListColor(t, colorTruecolor)
	lineByID := map[string][]logLine{
		jA.ID: {
			{id: jA.ID, stamp: "2026-12-13-0000", bytes: "1", base: "nvimos-away-team", target: "all", key: jA.Dir, path: logPath(t, state, jA.ID, "20261213T000001.000Z.log")},
			{id: jA.ID, stamp: "2026-12-13-0000", bytes: "2", base: "nvimos-away-team", target: "all", key: jA.Dir, path: logPath(t, state, jA.ID, "20261213T000002.000Z.log")},
		},
		jB.ID:     {{id: jB.ID, stamp: "2026-12-13-0000", bytes: "3", base: "moo", target: "deploy", key: jB.Dir, path: logPath(t, state, jB.ID, "20261213T000001.000Z.log")}},
		"orphan0": {{id: "orphan0", stamp: "2026-12-13-0000", bytes: "4", base: "-", target: "-", key: "orphan0", path: logPath(t, state, "orphan0", "20261213T000001.000Z.log")}},
	}
	ids := []string{jA.ID, jB.ID, "orphan0"}
	sort.Strings(ids)
	var lines []logLine
	for _, id := range ids {
		lines = append(lines, lineByID[id]...)
	}
	// One listing across jobs, oldest start first; ties keep the job order.
	sort.SliceStable(lines, func(i, j int) bool {
		return filepath.Base(lines[i].path) < filepath.Base(lines[j].path)
	})
	// Only id is coloured; start, dir and target stay plain.
	want := wantLogTable(colorTruecolor, lines)
	for _, args := range [][]string{{"logs", "-l"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want out %q err %q", args, code, out, errw, want, logsDirLine(state))
		}
	}
}

func TestLogsListingPlainNonTTY(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j := addStateJob(t, state, dir, job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261213T000001.000Z.log", "x")
	want := wantLogGroups(state, map[string][]string{j.ID: {"2026-12-13-0000  1  proj  all"}})
	for _, args := range [][]string{{"logs", "-l", j.ID}, {"logs", "-l"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q", args, code, out, errw, want, logsDirLine(state))
		}
		if strings.ContainsRune(out, '\x1b') {
			t.Fatalf("%v: non-TTY output contains color escapes: %q", args, out)
		}
	}
}

func TestLogsListEmptyStderrAndNoState(t *testing.T) {
	state := logsState(t)
	for _, args := range [][]string{{"logs", "-l"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != "no run logs found\n" || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want empty message and %q", args, code, out, errw, logsDirLine(state))
		}
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("listing must not create state %s (stat err %v)", state, err)
	}
}

func TestLogsListTimestampFormatAndSameMinute(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j := addStateJob(t, state, dir, job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261214T235101.642Z.log", "a")
	writeRunLog(t, state, j.ID, "20261214T235101.642Z-2.log", "bb")
	writeRunLog(t, state, j.ID, "20261214T235902.000Z.log", "ccc")
	want := wantLogGroups(state, map[string][]string{j.ID: {
		"2026-12-14-2351  1  proj  all",
		"2026-12-14-2351  2  proj  all",
		"2026-12-14-2359  3  proj  all",
	}})
	for _, args := range [][]string{{"logs", "-l", j.ID}, {"logs", "-l"}, {"list", "--logs"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitOK || out != want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q", args, code, out, errw, want, logsDirLine(state))
		}
		for i, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if i == 0 {
				continue
			}
			f := strings.Fields(line)
			if len(f) < 2 || strings.Contains(f[1], "T") || !strings.Contains(f[1], "-") {
				t.Fatalf("%v: start column is not the display stamp: %q", args, line)
			}
		}
	}
}

func TestLogsVerboseAndReverseOrder(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j := addStateJob(t, state, dir, job.StateDone, "all")
	body := func(sec int) string {
		return fmt.Sprintf("body-%02d%s\n--- end ---\n# {\"end\":\"20261213T000010.000Z\",\"duration_ms\":1,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n",
			sec, strings.Repeat("x", sec))
	}
	for sec := 1; sec <= 3; sec++ {
		writeRunLog(t, state, j.ID, fmt.Sprintf("20261213T00000%d.000Z.log", sec), body(sec))
	}
	oldestFirst := body(1) + body(2) + body(3)
	newestFirst := body(3) + body(2) + body(1)
	for _, tc := range []struct {
		args    []string
		wantOut string
		wantErr string
	}{
		{[]string{"logs", j.ID, "-v"}, oldestFirst, ""},
		{[]string{"logs", j.ID, "--verbose"}, oldestFirst, ""},
		{[]string{"logs", j.ID, "-v", "-r"}, newestFirst, ""},
		{[]string{"logs", j.ID, "--verbose", "--reverse"}, newestFirst, ""},
		{[]string{"logs", "-l", j.ID, "-v"}, oldestFirst, logsDirLine(state)},
		{[]string{"logs", "-l", j.ID, "-v", "-r"}, newestFirst, logsDirLine(state)},
		{[]string{"logs", "-l", "-v"}, oldestFirst, logsDirLine(state)},
		{[]string{"logs", "-l", "-v", "-r"}, newestFirst, logsDirLine(state)},
	} {
		code, out, errw := logsCall(t, state, tc.args...)
		if code != ExitOK || out != tc.wantOut || errw != tc.wantErr {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q", tc.args, code, out, errw, tc.wantOut, tc.wantErr)
		}
	}
	// -N single-log selection is unchanged alongside -v/-r.
	code, out, errw := logsCall(t, state, "logs", j.ID, "-1")
	if code != ExitOK || out != body(2) || errw != "away logs: showing -1\n" {
		t.Fatalf("logs -1: code %d out %q err %q", code, out, errw)
	}
	// Plain -l listing reversed: default oldest-first, -r newest-first.
	row := func(sec int) logLine {
		return logLine{id: j.ID, stamp: "2026-12-13-0000", bytes: fmt.Sprint(len(body(sec))), base: "proj", target: "all", path: logPath(t, state, j.ID, fmt.Sprintf("20261213T00000%d.000Z.log", sec))}
	}
	// The header stays on top; -r reverses only the data rows.
	plain := wantLogTable(colorNone, []logLine{row(1), row(2), row(3)})
	reversed := wantLogTable(colorNone, []logLine{row(3), row(2), row(1)})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"logs", "-l"}, plain},
		{[]string{"logs", "-l", "-r"}, reversed},
		{[]string{"logs", "-l", j.ID, "-r"}, reversed},
	} {
		code, out, errw := logsCall(t, state, tc.args...)
		if code != ExitOK || out != tc.want || errw != logsDirLine(state) {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q", tc.args, code, out, errw, tc.want, logsDirLine(state))
		}
	}
}

func TestLogsVerboseDotStreamsAllMatchedChronologically(t *testing.T) {
	state := logsState(t)
	dirA, dirB := t.TempDir(), t.TempDir()
	jA1 := addStateJob(t, state, dirA, job.StateDone, "all")
	jA2 := addStateJob(t, state, dirA, job.StateFailed, "other")
	jB := addStateJob(t, state, dirB, job.StateDone, "all")
	body := func(tag string) string {
		return tag + "\n--- end ---\n# {\"end\":\"20261213T000010.000Z\",\"duration_ms\":1,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n"
	}
	writeRunLog(t, state, jA1.ID, "20261213T000001.000Z.log", body("A1-1"))
	writeRunLog(t, state, jA2.ID, "20261213T000002.000Z.log", body("A2-2"))
	writeRunLog(t, state, jA1.ID, "20261213T000003.000Z.log", body("A1-3"))
	writeRunLog(t, state, jB.ID, "20261213T000004.000Z.log", body("B-4"))
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(dirA); err != nil {
		t.Fatal(err)
	}
	oldest := body("A1-1") + body("A2-2") + body("A1-3")
	newest := body("A1-3") + body("A2-2") + body("A1-1")
	for _, tc := range []struct {
		args    []string
		wantOut string
		wantErr string
	}{
		{[]string{"logs", ".", "-v"}, oldest, ""},
		{[]string{"logs", ".", "-v", "-r"}, newest, ""},
		{[]string{"logs", "-l", ".", "-v"}, oldest, logsDirLine(state)},
		{[]string{"logs", "-l", ".", "-v", "-r"}, newest, logsDirLine(state)},
	} {
		code, out, errw := logsCall(t, state, tc.args...)
		if code != ExitOK || out != tc.wantOut || errw != tc.wantErr {
			t.Fatalf("%v: code %d out %q err %q, want %q err %q", tc.args, code, out, errw, tc.wantOut, tc.wantErr)
		}
	}
	// Unrestricted -l -v includes the other folder's job too.
	code, out, errw := logsCall(t, state, "logs", "-l", "-v")
	want := body("A1-1") + body("A2-2") + body("A1-3") + body("B-4")
	if code != ExitOK || out != want || errw != logsDirLine(state) {
		t.Fatalf("logs -l -v all: code %d out %q err %q", code, out, errw)
	}
}

func TestLogsVerboseReverseUsageErrorsAndEmpty(t *testing.T) {
	state := logsState(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j := addStateJob(t, state, dir, job.StateDone, "all")
	body := "x\n--- end ---\n# {\"end\":\"20261213T000010.000Z\",\"duration_ms\":1,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n"
	writeRunLog(t, state, j.ID, "20261213T000001.000Z.log", body)
	for _, args := range [][]string{
		{"logs", j.ID, "-1", "-v"},
		{"logs", j.ID, "-1", "-r"},
		{"logs", j.ID, "-r"},
		{"logs", j.ID, "-v", "--prune", "--keep", "1"},
		{"logs", "-l", "-r", "--prune", "--keep", "1"},
		{"logs", "-r", "--prune", "--keep", "1"},
	} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitUsage || out != "" || !strings.Contains(errw, "away logs:") {
			t.Fatalf("%v: code %d out %q err %q, want usage error", args, code, out, errw)
		}
	}
	empty := addStateJob(t, state, t.TempDir(), job.StateDone, "empty")
	code, out, errw := logsCall(t, state, "logs", empty.ID, "-v")
	wantNoLog := "no run log recorded for " + empty.ID + ": it has not run yet\n"
	if code != ExitOK || out != wantNoLog || errw != "" {
		t.Fatalf("logs empty -v: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", "-l", empty.ID, "-v")
	if code != ExitOK || out != wantNoLog || errw != logsDirLine(state) {
		t.Fatalf("logs -l empty -v: code %d out %q err %q", code, out, errw)
	}
	code, out, errw = logsCall(t, state, "logs", "-l", "-v")
	if code != ExitOK || out != body || errw != logsDirLine(state) {
		t.Fatalf("logs -l -v with one file: code %d out %q err %q", code, out, errw)
	}
}
