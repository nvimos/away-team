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
	wantDir := "dir: " + colorizeDir(colorTruecolor, j.Dir, tildeDir(j.Dir, home)) + " target: all"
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
	lineByID := map[string][]string{
		jA.ID: {
			colorizeDir(colorTruecolor, dirA, jA.ID) + "  " +
				colorizeDir(colorTruecolor, dirA, "20261213T000002.000Z.log") + "  2  " +
				colorizeDir(colorTruecolor, dirA, "nvimos-away-team") + "  all",
			colorizeDir(colorTruecolor, dirA, jA.ID) + "  " +
				colorizeDir(colorTruecolor, dirA, "20261213T000001.000Z.log") + "  1  " +
				colorizeDir(colorTruecolor, dirA, "nvimos-away-team") + "  all",
		},
		jB.ID: {
			colorizeDir(colorTruecolor, dirB, jB.ID) + "  " +
				colorizeDir(colorTruecolor, dirB, "20261213T000001.000Z.log") + "  3  " +
				colorizeDir(colorTruecolor, dirB, "moo") + "  deploy",
		},
		"orphan0": {
			colorizeDir(colorTruecolor, "orphan0", "orphan0") + "  " +
				colorizeDir(colorTruecolor, "orphan0", "20261213T000001.000Z.log") + "  4  " +
				colorizeDir(colorTruecolor, "orphan0", "-") + "  -",
		},
	}
	ids := []string{jA.ID, jB.ID, "orphan0"}
	sort.Strings(ids)
	var b strings.Builder
	for _, id := range ids {
		for _, line := range lineByID[id] {
			b.WriteString(line + "\n")
		}
	}
	want := b.String()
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
	want := fmt.Sprintf("%s  20261213T000001.000Z.log  1  proj  all\n", j.ID)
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
