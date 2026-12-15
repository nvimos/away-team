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
