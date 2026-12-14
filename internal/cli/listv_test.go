// Tests for `away list -v` verbose stats (decision D43).
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// seedListV writes one job with every optional field set (target "build")
// and one bare job (target "lint") into a fresh store, returning the
// stored records (reloaded, so timestamps and ids are the real ones).
func seedListV(t *testing.T) (*store.Store, job.Job, job.Job) {
	t.Helper()
	st := &store.Store{Dir: t.TempDir()}
	run := time.Now().UTC().Add(-2 * time.Hour)
	fin := time.Now().UTC().Add(-time.Hour)
	full := job.Job{
		Dir:                 filepath.Join(st.Dir, "proj"),
		Target:              "build",
		State:               job.StateDone,
		LastRun:             &run,
		Finished:            &fin,
		LastCount:           intPtr(7),
		StallTicks:          2,
		ConsecutiveTimeouts: 1,
		KilledBy:            "cap",
		LastError:           "boom",
		Reason:              "why",
	}
	if _, _, err := st.Add(full); err != nil {
		t.Fatal(err)
	}
	bare := job.Job{Dir: filepath.Join(st.Dir, "empty"), Target: "lint", State: job.StateActive}
	if _, _, err := st.Add(bare); err != nil {
		t.Fatal(err)
	}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	var gotFull, gotBare job.Job
	for _, j := range jobs {
		switch j.Target {
		case "build":
			gotFull = j
		case "lint":
			gotBare = j
		}
	}
	return st, gotFull, gotBare
}

func intPtr(n int) *int { return &n }

func writeListVLog(t *testing.T, dir, id string) {
	t.Helper()
	content := "2026-12-13T10:00:00.000Z run_start id=" + id + " target=build\n" +
		"2026-12-13T10:10:00.000Z run_end id=" + id + " exit=0 killed_by= remaining=no\n"
	if err := os.WriteFile(filepath.Join(dir, "away.log"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListVerboseBlockContent(t *testing.T) {
	t.Parallel()
	st, full, _ := seedListV(t)
	writeListVLog(t, st.Dir, full.ID)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list", "-v")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{
		"last run:", "finished:", "created:", "age:",
		"remaining: 7", "stall ticks: 2", "cap-timeouts: 1",
		"killed by: cap", "last error: boom", "reason: why",
		"last run duration: 10m0s", "runs in away.log: 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("block missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "older runs rotate away") {
		t.Errorf("rotation caveat missing in:\n%s", got)
	}
}

// bareBlock extracts the listing section for one job id: its block of
// aligned key lines, stopping at the blank line that separates blocks.
func bareBlock(out, id string) string {
	var lines []string
	inBlock := false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.Contains(line, id):
			lines = append(lines, line)
			inBlock = true
		case inBlock && line != "":
			lines = append(lines, line)
		case inBlock:
			return strings.Join(lines, "\n")
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func TestListVerboseMissingFieldsOmitted(t *testing.T) {
	t.Parallel()
	st, _, bare := seedListV(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list", "-v")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	section := bareBlock(out.String(), bare.ID)
	if section == "" {
		t.Fatalf("bare job not listed in:\n%s", out.String())
	}
	for _, absent := range []string{
		"last run:", "finished:", "remaining:", "stall ticks",
		"consecutive cap-timeouts", "killed by:", "last error:", "reason:",
		"last run duration:", "runs in retained logs:",
	} {
		if strings.Contains(section, absent) {
			t.Errorf("absent field line %q shown for bare job:\n%s", absent, section)
		}
	}
	if !strings.Contains(section, "created:") || !strings.Contains(section, "age:") {
		t.Errorf("created/age lines missing for bare job:\n%s", section)
	}
}

func TestListVerboseJSONShape(t *testing.T) {
	t.Parallel()
	st, full, bare := seedListV(t)
	writeListVLog(t, st.Dir, full.ID)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list", "--json", "-v")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	if bytes.ContainsRune(out.Bytes(), '\x1b') {
		t.Fatalf("color escape in --json output:\n%s", out.String())
	}
	var vjobs []map[string]any
	if err := json.Unmarshal(out.Bytes(), &vjobs); err != nil {
		t.Fatalf("json: %v\n%s", err, out.String())
	}
	byID := map[string]map[string]any{}
	for _, v := range vjobs {
		byID[v["id"].(string)] = v
	}
	v := byID[full.ID]
	for _, key := range []string{
		"last_run_at", "finished_at", "created_at", "age_seconds",
		"remaining_count", "remaining_polling_rule",
		"last_run_duration_seconds", "runs_in_logs", "stall_ticks",
	} {
		if _, ok := v[key]; !ok {
			t.Errorf("json key %q missing in %v", key, v)
		}
	}
	if got := v["runs_in_logs"].(float64); got != 1 {
		t.Errorf("runs_in_logs = %v, want 1", got)
	}
	if got := v["last_run_duration_seconds"].(float64); got != 600 {
		t.Errorf("last_run_duration_seconds = %v, want 600", got)
	}
	if b, ok := byID[bare.ID]["runs_in_logs"]; ok {
		t.Errorf("bare job has runs_in_logs without logs: %v", b)
	}
}

func TestListDefaultUnchangedWithoutV(t *testing.T) {
	t.Parallel()
	st, full, bare := seedListV(t)
	writeListVLog(t, st.Dir, full.ID)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	// Byte-for-byte: rebuild the exact default listing in the aligned
	// block format (owner format, 2026-12-13; no color: stdout is not a
	// terminal).
	var want bytes.Buffer
	home, _ := os.UserHomeDir() // the temp dir may be under home
	fmt.Fprintf(&want, "scheduled:1\n       id: %s\n      dir: %s target: %s vars: %s\n\n", bare.ID,
		colorizeDir(listColorLevel(&want), bare.Dir, tildeDir(bare.Dir, home)), bare.Target, sortedVarString(bare.Vars))
	fmt.Fprintf(&want, "done:1\n       id: %s\n      dir: %s target: %s vars: %s\n   reason: %s\n\n", full.ID,
		colorizeDir(listColorLevel(&want), full.Dir, tildeDir(full.Dir, home)), full.Target, sortedVarString(full.Vars), full.Reason)
	if out.String() != want.String() {
		t.Fatalf("default listing changed:\n got %q\nwant %q", out.String(), want.String())
	}
}

func TestListVerboseWithStateFilter(t *testing.T) {
	t.Parallel()
	st, _, bare := seedListV(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list", "--verbose", "active")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "scheduled:1") || !strings.Contains(out.String(), bare.ID) {
		t.Fatalf("filtered verbose listing wrong:\n%s", out.String())
	}
	if strings.Contains(out.String(), "done:") {
		t.Errorf("state filter ignored:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "created:") {
		t.Errorf("verbose block missing under filter:\n%s", out.String())
	}
}

func TestListVerboseHelpLine(t *testing.T) {
	t.Parallel()
	_, out, _ := runMain(Config{StateDir: t.TempDir()}, "-hh")
	if !strings.Contains(out.String(), "away list [") {
		t.Errorf("help line not updated:\n%s", out.String())
	}
}
