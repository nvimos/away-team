package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"away/internal/job"
)

// tailFooter is a valid closing footer record for tail tests.
func tailFooter() string {
	return "--- end ---\n# {\"end\":\"20261215T120000.000Z\",\"duration_ms\":1,\"exit\":0,\"remaining\":\"no\",\"bytes_cut\":0}\n"
}

func tailLog(body string) string {
	return "# away run log v1\n--- output ---\n" + body + tailFooter()
}

// syncBuffer is a goroutine-safe output buffer for the follow tests.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func appendFile(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTailNoArgNewestAcrossJobs(t *testing.T) {
	t.Parallel()
	state := tailState(t)
	oldName := "20261214T100000.000Z.log"
	newName := "20261215T110000.000Z.log"
	writeRunLog(t, state, "aa11", oldName, tailLog("old body\n"))
	writeRunLog(t, state, "bb22", newName, tailLog("new body\n"))
	writeRunLog(t, state, "bb22", "20261214T090000.000Z.log", tailLog("older same job\n"))

	code, out, errw := logsCall(t, state, "tail")
	if code != ExitOK {
		t.Fatalf("tail: exit %d, stderr %q", code, errw)
	}
	if want := tailLog("new body\n"); out != want {
		t.Fatalf("tail stdout = %q, want %q", out, want)
	}
	if want := logPath(t, state, "bb22", newName) + "\n"; errw != want {
		t.Fatalf("tail stderr = %q, want path line %q", errw, want)
	}
}

func TestTailIDPicksJobLatestLog(t *testing.T) {
	t.Parallel()
	state := tailState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	other := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	writeRunLog(t, state, j.ID, "20261214T100000.000Z.log", tailLog("j old\n"))
	writeRunLog(t, state, j.ID, "20261215T100000.000Z.log", tailLog("j new\n"))
	writeRunLog(t, state, other.ID, "20261215T120000.000Z.log", tailLog("other newer\n"))

	for _, arg := range []string{j.ID} {
		code, out, errw := logsCall(t, state, "tail", arg)
		if code != ExitOK {
			t.Fatalf("tail %s: exit %d, stderr %q", arg, code, errw)
		}
		if want := tailLog("j new\n"); out != want {
			t.Fatalf("tail %s stdout = %q, want %q", arg, out, want)
		}
		if want := logPath(t, state, j.ID, "20261215T100000.000Z.log") + "\n"; errw != want {
			t.Fatalf("tail %s stderr = %q, want %q", arg, errw, want)
		}
	}
}

func TestTailErrorsNoLogUnknownAndNoArgs(t *testing.T) {
	t.Parallel()
	state := tailState(t)

	// No logs anywhere, no argument.
	code, out, errw := logsCall(t, state, "tail")
	if code != ExitRejected || out != "" || !strings.Contains(errw, "no run logs found") {
		t.Fatalf("tail empty: exit %d out %q err %q", code, out, errw)
	}

	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	// Unknown id.
	code, out, errw = logsCall(t, state, "tail", "nope99")
	if code != ExitRejected || out != "" || !strings.Contains(errw, "away tail:") {
		t.Fatalf("tail unknown id: exit %d out %q err %q", code, out, errw)
	}
	// Known job with no retained log.
	code, out, errw = logsCall(t, state, "tail", j.ID)
	if code != ExitRejected || out != "" || !strings.Contains(errw, "no run log for "+j.ID) {
		t.Fatalf("tail known job no log: exit %d out %q err %q", code, out, errw)
	}
}

func TestTailDotSelector(t *testing.T) {
	state := tailState(t)
	dir := t.TempDir()
	j := addStateJob(t, state, dir, job.StateDone, "all")
	name := "20261215T100000.000Z.log"
	writeRunLog(t, state, j.ID, name, tailLog("folder job\n"))
	chdir(t, dir)

	code, out, errw := logsCall(t, state, "tail", ".")
	if code != ExitOK || out != tailLog("folder job\n") {
		t.Fatalf("tail .: exit %d out %q err %q", code, out, errw)
	}
	if want := logPath(t, state, j.ID, name) + "\n"; errw != want {
		t.Fatalf("tail . stderr = %q, want %q", errw, want)
	}

	// Several jobs in the folder: usage error listing the ids.
	j2 := addStateJob(t, state, dir, job.StateDone, "other")
	code, out, errw = logsCall(t, state, "tail", ".")
	if code != ExitUsage || out != "" {
		t.Fatalf("tail . several: exit %d out %q err %q", code, out, errw)
	}
	for _, id := range []string{j.ID, j2.ID} {
		if !strings.Contains(errw, id) {
			t.Errorf("tail . several must list %s: %q", id, errw)
		}
	}
	if !strings.Contains(errw, "usage: away tail") {
		t.Errorf("tail . several must print usage: %q", errw)
	}

	// Empty folder: no job registered, exit 1.
	chdir(t, t.TempDir())
	code, out, errw = logsCall(t, state, "tail", ".")
	if code != ExitRejected || out != "" || !strings.Contains(errw, "no job registered") {
		t.Fatalf("tail . empty: exit %d out %q err %q", code, out, errw)
	}
}

func TestTailFollowsUntilFooter(t *testing.T) {
	t.Parallel()
	state := tailState(t)
	name := "20261215T120000.000Z.log"
	writeRunLog(t, state, "job001", name, "part1\n")
	path := filepath.Join(state, "logs", "job001", name)

	var out, errw syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Main(Config{StateDir: state, Stdout: &out, Stderr: &errw, Args: []string{"tail"}})
	}()

	waitFor(t, "initial content", func() bool { return strings.Contains(out.String(), "part1\n") })
	appendFile(t, path, "part2\n")
	waitFor(t, "appended content", func() bool { return strings.Contains(out.String(), "part2\n") })
	appendFile(t, path, tailFooter())

	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("tail follow exit %d, stderr %q", code, errw.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tail did not stop after the footer was written")
	}
	if got, want := out.String(), "part1\npart2\n"+tailFooter(); got != want {
		t.Fatalf("followed output = %q, want %q", got, want)
	}
	if got, want := errw.String(), logPath(t, state, "job001", name)+"\n"; got != want {
		t.Fatalf("follow stderr = %q, want %q", got, want)
	}
}

// TestTailLocalAppDataFollow pins the acceptance case: a temp LOCALAPPDATA
// state dir and a log file that grows while tail follows it.
func TestTailLocalAppDataFollow(t *testing.T) {
	state := logsState(t) // sets LOCALAPPDATA to a temp dir; state = <temp>/away
	name := "20261215T120000.000Z.log"
	writeRunLog(t, state, "jobloc", name, "start\n")
	path := filepath.Join(state, "logs", "jobloc", name)

	var out, errw syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Main(Config{Stdout: &out, Stderr: &errw, Args: []string{"tail"}})
	}()
	waitFor(t, "initial content", func() bool { return strings.Contains(out.String(), "start\n") })
	appendFile(t, path, "grow\n")
	waitFor(t, "growing content", func() bool { return strings.Contains(out.String(), "grow\n") })
	appendFile(t, path, tailFooter())
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("tail LOCALAPPDATA exit %d, stderr %q", code, errw.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tail did not stop after footer")
	}
	if got, want := out.String(), "start\ngrow\n"+tailFooter(); got != want {
		t.Fatalf("tail LOCALAPPDATA output = %q, want %q", got, want)
	}
}

func TestTailStopsOnCancel(t *testing.T) {
	t.Parallel()
	state := tailState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")
	name := "20261215T120000.000Z.log"
	writeRunLog(t, state, j.ID, name, "running line\n")

	ctx, cancel := context.WithCancel(context.Background())
	var out, errw syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Main(Config{StateDir: state, Stdout: &out, Stderr: &errw,
			Args: []string{"tail", j.ID}, Context: ctx})
	}()
	waitFor(t, "initial content", func() bool { return strings.Contains(out.String(), "running line\n") })
	appendFile(t, filepath.Join(state, "logs", j.ID, name), "more\n")
	waitFor(t, "appended content", func() bool { return strings.Contains(out.String(), "more\n") })
	cancel()

	select {
	case code := <-done:
		if code != ExitSignal {
			t.Fatalf("tail cancelled exit = %d, want %d (stderr %q)", code, ExitSignal, errw.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tail did not stop on cancel")
	}
}

func TestTailUsageHelpAndCompletion(t *testing.T) {
	t.Parallel()
	state := tailState(t)
	j := addStateJob(t, state, t.TempDir(), job.StateDone, "all")

	for _, args := range [][]string{{"tail", "a", "b"}, {"tail", "--bogus"}} {
		code, out, errw := logsCall(t, state, args...)
		if code != ExitUsage || out != "" || !strings.Contains(errw, "usage: away tail") {
			t.Errorf("%v: exit %d out %q err %q, want usage error", args, code, out, errw)
		}
	}

	code, out, errw := logsCall(t, state, "tail", "--help")
	if code != ExitOK || !strings.Contains(out, "Follows the latest run log") ||
		!strings.Contains(out, "away tail <id>") || !strings.Contains(out, "away tail .") {
		t.Fatalf("tail --help: exit %d out %q err %q", code, out, errw)
	}

	code, out, _ = logsCall(t, state, "__complete", "tail", "")
	if code != ExitOK || !strings.Contains(out, ".\n") || !strings.Contains(out, j.ID+"\n") {
		t.Fatalf("tail completion must offer . and job ids: %q", out)
	}
}

// tailState makes a fresh state dir without touching the environment, so
// the tail tests can run in parallel.
func tailState(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "away")
}
