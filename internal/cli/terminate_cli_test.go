// Fast CLI terminate/stop tests (TASK-317): usage errors, the
// nothing-running contract, stale-entry handling, and stop's
// unknown-id rejection. Real-process end-to-end behaviour is in
// terminate_slow_test.go (slow tag).
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
	"away/internal/terminate"
)

func mainArgs(cfg Config, args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	cfg.Args = args
	cfg.Stdout, cfg.Stderr = &out, &errw
	code := Main(cfg)
	return code, out.String(), errw.String()
}

func TestTerminateNothingRunning(t *testing.T) {
	// Shrink the exit wait so a regression cannot hang the suite on
	// the 30 s path; with nothing running no wait happens anyway.
	old := signalWaitTimeout
	signalWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { signalWaitTimeout = old })

	code, out, errw := mainArgs(Config{StateDir: t.TempDir()}, "terminate")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errw)
	}
	if errw != "signaled: 0\n" {
		t.Fatalf("stderr = %q, want exactly %q", errw, "signaled: 0\n")
	}
	if out != "" {
		t.Fatalf("stdout = %q, want empty (signaled goes to stderr)", out)
	}
}

func TestTerminateRemovesStaleEntryUncounted(t *testing.T) {
	old := signalWaitTimeout
	signalWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { signalWaitTimeout = old })

	state := t.TempDir()
	procs := filepath.Join(state, "procs")
	if err := os.MkdirAll(procs, 0o755); err != nil {
		t.Fatal(err)
	}
	// A dead pid (far above any live pid range on this host is not
	// guaranteed, so use a pid and verify it does not resolve: the
	// classification under test is removal-without-count either way
	// the platform reports it).
	entry := map[string]any{
		"pid": 999999, "event": `Local\away-stop-x-999999`,
		"command": "tick-all", "start": time.Now().UTC(), "created": 12345,
	}
	data, _ := json.Marshal(entry)
	path := filepath.Join(procs, "999999-12345")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errw := mainArgs(Config{StateDir: state}, "terminate")
	if code != ExitOK || errw != "signaled: 0\n" {
		t.Fatalf("exit=%d stderr=%q, want 0 / signaled: 0", code, errw)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale entry not removed (err=%v)", err)
	}
}

func TestStopUnknownIDRejected(t *testing.T) {
	code, _, errw := mainArgs(Config{StateDir: t.TempDir()}, "stop", "abc123")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw)
	}
}

func TestStopKnownJobNothingRunning(t *testing.T) {
	old := signalWaitTimeout
	signalWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { signalWaitTimeout = old })

	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: t.TempDir(), Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	code, out, errw := mainArgs(Config{StateDir: state}, "stop", added.ID)
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errw)
	}
	if errw != "signaled: 0\n" || out != "" {
		t.Fatalf("stderr=%q stdout=%q, want signaled: 0 on stderr only", errw, out)
	}
	// No job changes: the stop signaled nobody and the job is intact.
	got, err := findJob(st, added.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != job.StateActive || got.Aborts != 0 {
		t.Fatalf("job changed by stop: %+v", got)
	}
}

// TestIdleTickAllAbortExits143: a supervisor aborted by the named
// event with no job running at all still exits 143, not 130/0.
func TestIdleTickAllAbortExits143(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(terminate.ErrTerminate)
	code, _, errw := mainArgs(Config{StateDir: t.TempDir(), Context: ctx}, "tick-all")
	if code != ExitAborted {
		t.Fatalf("exit = %d, want %d (143) (stderr: %s)", code, ExitAborted, errw)
	}
}

// TestStopCompletionOffersJobIDs: __complete for stop (and run)
// offers job ids like cancel/resume/logs do.
func TestStopCompletionOffersJobIDs(t *testing.T) {
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: t.TempDir(), Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"stop", "run"} {
		code, out, errw := mainArgs(Config{StateDir: state}, "__complete", "--", cmd, "")
		if code != ExitOK {
			t.Fatalf("__complete %s exit = %d (%s)", cmd, code, errw)
		}
		if !strings.Contains(out, added.ID) {
			t.Fatalf("__complete %s = %q, want job id %s", cmd, out, added.ID)
		}
	}
}

func TestTerminateAndStopHelp(t *testing.T) {
	for _, args := range [][]string{{"terminate", "--help"}, {"stop", "--help"}, {"-hh"}, {"-hhh"}} {
		code, out, _ := mainArgs(Config{StateDir: t.TempDir()}, args...)
		if code != ExitOK {
			t.Fatalf("%v exit = %d, want 0", args, code)
		}
		joined := out
		if args[0] == "-hh" || args[0] == "-hhh" {
			// Stacked help levels must mention both commands.
			if !strings.Contains(joined, "away terminate") || !strings.Contains(joined, "away stop <id>") {
				t.Fatalf("%v help missing terminate/stop:\n%s", args, joined)
			}
			continue
		}
		if !strings.Contains(joined, "away "+args[0]) {
			t.Fatalf("%v help missing its usage:\n%s", args, joined)
		}
	}
	// Level-1 help stays bare bones (CLAUDE.md: at most 24 lines)
	// while mentioning both commands.
	code, out, _ := mainArgs(Config{StateDir: t.TempDir()}, "-h")
	if code != ExitOK {
		t.Fatalf("-h exit = %d", code)
	}
	if n := len(strings.Split(strings.TrimRight(out, "\n"), "\n")); n > 24 {
		t.Fatalf("level-1 help = %d lines, want <= 24", n)
	}
	if !strings.Contains(out, "away terminate") {
		t.Fatalf("level-1 help missing terminate:\n%s", out)
	}
}
