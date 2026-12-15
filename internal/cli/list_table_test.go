package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"away/internal/job"
)

// TestPrintJobTable checks header, column order, padding, vars "-" and
// display-group ordering, with colour off.
func TestPrintJobTable(t *testing.T) {
	t.Parallel()
	now := time.Now()
	jobs := []job.Job{
		{ID: "b2", Dir: `C:\w\long-folder`, Target: "t", State: job.StateDone},
		{ID: "a1", Dir: `C:\w\x`, Target: "build", State: job.StateActive, Vars: map[string]string{"k": "v"}},
		{ID: "c3", Dir: `C:\w\y`, Target: "run", State: job.StateActive, RunningSince: &now},
	}
	var out bytes.Buffer
	if code := printJobTable(&out, jobs, "", false, "", colorNone); code != ExitOK {
		t.Fatalf("exit code %d, want %d", code, ExitOK)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4:\n%s", len(lines), out.String())
	}
	if !strings.HasPrefix(lines[0], "state      id  dir") {
		t.Errorf("header %q should start with padded state and id columns", lines[0])
	}
	for i, st := range []string{"running", "scheduled", "done"} {
		if !strings.HasPrefix(lines[i+1], st) {
			t.Errorf("row %d = %q, want state %s first (display-group order)", i+1, lines[i+1], st)
		}
	}
	if !strings.HasSuffix(lines[3], "  -") {
		t.Errorf("row %q should end with vars '-' for a job without vars", lines[3])
	}
	col := strings.Index(lines[0], "target")
	for _, l := range lines[1:] {
		if l[col-2:col] != "  " || l[col] == ' ' {
			t.Errorf("row %q: target column should start at %d after two spaces", l, col)
		}
	}
}

// TestPrintJobTableColourOnlyID: only the id cell carries escapes; dir,
// target and the rest stay plain, and padding sits outside the colour.
func TestPrintJobTableColourOnlyID(t *testing.T) {
	t.Parallel()
	jobs := []job.Job{{ID: "a1", Dir: `C:\w\proj`, Target: "build", State: job.StateDone}}
	var out bytes.Buffer
	if code := printJobTable(&out, jobs, "", false, `C:\w\proj`, colorTruecolor); code != ExitOK {
		t.Fatalf("exit code %d, want %d", code, ExitOK)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2:\n%s", len(lines), out.String())
	}
	if strings.ContainsRune(lines[0], '\x1b') {
		t.Errorf("header must not contain escapes: %q", lines[0])
	}
	want := colorizeDir(colorTruecolor, jobs[0].Dir, "a1")
	if !strings.Contains(lines[1], want) {
		t.Errorf("id cell not coloured with dir colour: %q", lines[1])
	}
	// Exactly one coloured cell: the id.
	if got := strings.Count(lines[1], "\x1b[38;2;"); got != 1 {
		t.Errorf("got %d coloured cells, want only the id: %q", got, lines[1])
	}
	plain := strings.NewReplacer(want, "a1").Replace(lines[1])
	if strings.ContainsRune(plain, '\x1b') {
		t.Errorf("non-id cells must be plain: %q", lines[1])
	}
}

// TestPrintJobTableFilterNoMatch: a state filter with no match exits 1.
func TestPrintJobTableFilterNoMatch(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	jobs := []job.Job{{ID: "a1", Dir: `C:\w`, Target: "t", State: job.StateDone}}
	if code := printJobTable(&out, jobs, "failed", false, "", colorNone); code != ExitRejected {
		t.Errorf("exit code %d, want %d", code, ExitRejected)
	}
}

// TestListTableUsageErrors: --table with --json, -v or --logs is exit 2.
func TestListTableUsageErrors(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, extra := range []string{"--json", "-v", "--logs"} {
		code, _, errw := logsCall(t, state, "list", "-t", extra)
		if code != ExitUsage || !strings.Contains(errw, "--table cannot be combined with") {
			t.Errorf("list -t %s: code %d err %q, want usage error", extra, code, errw)
		}
	}
}
