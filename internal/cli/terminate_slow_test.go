//go:build slow

// TASK-317 slow real-process tests: a real away binary, a temp
// LOCALAPPDATA state dir (never the user's real one), real make runs
// that sleep, and real terminate/stop subprocesses. Run with
// `go test -tags slow ./internal/cli/`.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

var slowAway struct {
	once sync.Once
	path string
	err  error
}

func buildAwaySlow(t *testing.T) string {
	t.Helper()
	slowAway.once.Do(func() {
		dir, err := os.MkdirTemp("", "away-slow-bin")
		if err != nil {
			slowAway.err = err
			return
		}
		slowAway.path = filepath.Join(dir, "away.exe")
		out, err := exec.Command("go", "build", "-o", slowAway.path, "away/cmd/away").CombinedOutput()
		if err != nil {
			slowAway.err = err
			slowAway.path = ""
			_ = out
		}
	})
	if slowAway.err != nil {
		t.Skipf("cannot build away binary: %v", slowAway.err)
	}
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	return slowAway.path
}

// slowEnv is a temp-LOCALAPPDATA environment for away subprocesses.
func slowEnv(t *testing.T, bin string) (env []string, stateDir string) {
	t.Helper()
	localApp := filepath.Join(t.TempDir(), "localappdata")
	stateDir = filepath.Join(localApp, "away")
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(k) {
		case "LOCALAPPDATA", "AWAY_FAKE_IDLE", "AWAY_RUN_CHILD", "AWAY_RUN_CLAIM":
			continue
		}
		env = append(env, e)
	}
	env = append(env,
		"LOCALAPPDATA="+localApp,
		"AWAY_FAKE_IDLE=1",
		"AWAY_BIN="+filepath.ToSlash(bin),
	)
	return env, stateDir
}

type slowProc struct {
	cmd  *exec.Cmd
	out  *bytes.Buffer
	errb *bytes.Buffer
	done chan struct{}
	err  error
}

func startAway(t *testing.T, bin string, env []string, dir string, args ...string) *slowProc {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.Dir = dir
	p := &slowProc{cmd: cmd, out: &bytes.Buffer{}, errb: &bytes.Buffer{}, done: make(chan struct{})}
	cmd.Stdout = p.out
	cmd.Stderr = p.errb
	if err := cmd.Start(); err != nil {
		t.Fatalf("start away %v: %v", args, err)
	}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = cmd.Process.Kill()
			<-p.done
		}
	})
	return p
}

func (p *slowProc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *slowProc) wait(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case <-p.done:
		if p.err == nil {
			return 0
		}
		if ee, ok := p.err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		t.Fatalf("wait: %v", p.err)
		return -1
	case <-time.After(timeout):
		t.Fatalf("process did not exit within %v (stdout=%q stderr=%q)", timeout, p.out.String(), p.errb.String())
		return -1
	}
}

func runAwayCmd(t *testing.T, bin string, env []string, dir string, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("away %v: %v (stderr %q)", args, err, errb.String())
		}
	}
	return code, out.String(), errb.String()
}

func waitForSlow(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func slowJobFolder(t *testing.T, name, recipe string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func slowAddJob(t *testing.T, bin string, env []string, folder string) string {
	t.Helper()
	code, out, errw := runAwayCmd(t, bin, env, folder, "add", "work")
	if code != 0 {
		t.Fatalf("add exit %d (stdout %q stderr %q)", code, out, errw)
	}
	return lastLine(out)
}

func slowLoadJob(t *testing.T, stateDir, id string) job.Job {
	t.Helper()
	st := &store.Store{Dir: stateDir}
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ID == id {
			return j
		}
	}
	t.Fatalf("job %s not in store", id)
	return job.Job{}
}

type slowEntry struct {
	PID     int    `json:"pid"`
	Command string `json:"command"`
	JobID   string `json:"job"`
}

func slowEntries(stateDir string) []slowEntry {
	des, err := os.ReadDir(filepath.Join(stateDir, "procs"))
	if err != nil {
		return nil
	}
	var out []slowEntry
	for _, de := range des {
		if de.IsDir() || strings.HasSuffix(de.Name(), ".cause") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stateDir, "procs", de.Name()))
		if err != nil {
			continue
		}
		var e slowEntry
		if err := json.Unmarshal(data, &e); err == nil && e.PID != 0 {
			out = append(out, e)
		}
	}
	return out
}

func slowWaitRunning(t *testing.T, stateDir, id, folder string) {
	t.Helper()
	waitForSlow(t, 30*time.Second, "job "+id+" running with a registry entry", func() bool {
		got := slowLoadJobOrNil(stateDir, id)
		if got.RunningSince == nil {
			return false
		}
		found := false
		for _, e := range slowEntries(stateDir) {
			if e.JobID == id {
				found = true
				break
			}
		}
		if !found {
			return false
		}
		// The recipe touches started.txt right after its echo, so
		// the echo bytes are already in the pipe when we signal.
		if _, err := os.Stat(filepath.Join(folder, "started.txt")); err != nil {
			return false
		}
		return true
	})
}

func slowLoadJobOrNil(stateDir, id string) job.Job {
	st := &store.Store{Dir: stateDir}
	jobs, err := st.Load()
	if err != nil {
		return job.Job{}
	}
	for _, j := range jobs {
		if j.ID == id {
			return j
		}
	}
	return job.Job{}
}

const sleepRecipe = "work:\n\t@echo before-abort-output\n\t@touch started.txt\n\t@sleep 30\n\t@echo remaining work = yes\n"

func slowAssertAborted(t *testing.T, stateDir string, j job.Job, cause string) {
	t.Helper()
	got := slowLoadJob(t, stateDir, j.ID)
	if got.State != job.StateActive {
		t.Fatalf("job %s state = %s, want active (aborted never fails)", j.ID, got.State)
	}
	if got.KilledBy != "abort" || got.Aborts != 1 || got.LastAbortCause != cause {
		t.Fatalf("job %s = killed_by=%q aborts=%d cause=%q, want abort/1/%s",
			j.ID, got.KilledBy, got.Aborts, got.LastAbortCause, cause)
	}
	if got.RunningSince != nil {
		t.Fatalf("job %s running_since not cleared", j.ID)
	}
	// Run log: pre-abort output present, aborted body line, footer last.
	logsDir := filepath.Join(stateDir, "logs", j.ID)
	des, err := os.ReadDir(logsDir)
	if err != nil || len(des) == 0 {
		t.Fatalf("no run log for %s: %v", j.ID, err)
	}
	data, _ := os.ReadFile(filepath.Join(logsDir, des[len(des)-1].Name()))
	s := string(data)
	if !strings.Contains(s, "before-abort-output") {
		t.Fatalf("run log lost pre-abort output:\n%s", s)
	}
	if !strings.Contains(s, "aborted: "+cause+"\n--- end ---\n") {
		t.Fatalf("run log missing aborted line:\n%s", s)
	}
	if !strings.Contains(s, `"aborted":"`+cause+`"`) {
		t.Fatalf("run log footer missing aborted field:\n%s", s)
	}
}

func TestSlowTerminateAbortsRunningSupervisor(t *testing.T) {
	bin := buildAwaySlow(t)
	env, state := slowEnv(t, bin)
	folder := slowJobFolder(t, "job", sleepRecipe)
	id := slowAddJob(t, bin, env, folder)
	tick := startAway(t, bin, env, folder, "tick-all")
	slowWaitRunning(t, state, id, folder)

	code, _, errw := runAwayCmd(t, bin, env, folder, "terminate")
	if code != 0 || !hasExactLine(errw, "signaled: 1") {
		t.Fatalf("terminate exit=%d stderr=%q, want 0 / signaled: 1", code, errw)
	}
	if got := tick.wait(t, 20*time.Second); got != 143 {
		t.Fatalf("tick-all exit = %d, want 143 (named-event abort)", got)
	}
	j := slowLoadJob(t, state, id)
	slowAssertAborted(t, state, j, "terminate")
}

func TestSlowTerminateTwoProcesses(t *testing.T) {
	bin := buildAwaySlow(t)
	env, state := slowEnv(t, bin)
	folderA := slowJobFolder(t, "a", sleepRecipe)
	folderB := slowJobFolder(t, "b", sleepRecipe)
	idA := slowAddJob(t, bin, env, folderA)
	idB := slowAddJob(t, bin, env, folderB)
	// The --wait run goes first: the supervisor runs jobs serially
	// in id order and would otherwise sleep on B before reaching A.
	runB := startAway(t, bin, env, folderB, "run", idB, "--wait")
	slowWaitRunning(t, state, idB, folderB)
	tick := startAway(t, bin, env, folderA, "tick-all")
	slowWaitRunning(t, state, idA, folderA)

	code, _, errw := runAwayCmd(t, bin, env, folderA, "terminate")
	if code != 0 || !hasExactLine(errw, "signaled: 2") {
		t.Fatalf("terminate exit=%d stderr=%q, want 0 / signaled: 2", code, errw)
	}
	if got := tick.wait(t, 20*time.Second); got != 143 {
		t.Fatalf("tick-all exit = %d, want 143", got)
	}
	if got := runB.wait(t, 20*time.Second); got != 143 {
		t.Fatalf("run --wait exit = %d, want 143", got)
	}
	slowAssertAborted(t, state, slowLoadJob(t, state, idA), "terminate")
	slowAssertAborted(t, state, slowLoadJob(t, state, idB), "terminate")
}

func TestSlowStopOnlyOneJob(t *testing.T) {
	bin := buildAwaySlow(t)
	env, state := slowEnv(t, bin)
	folderA := slowJobFolder(t, "a", sleepRecipe)
	folderB := slowJobFolder(t, "b", sleepRecipe)
	idA := slowAddJob(t, bin, env, folderA)
	idB := slowAddJob(t, bin, env, folderB)
	runB := startAway(t, bin, env, folderB, "run", idB, "--wait")
	slowWaitRunning(t, state, idB, folderB)
	tick := startAway(t, bin, env, folderA, "tick-all")
	slowWaitRunning(t, state, idA, folderA)

	code, _, errw := runAwayCmd(t, bin, env, folderA, "stop", idB)
	if code != 0 || !hasExactLine(errw, "signaled: 1") {
		t.Fatalf("stop exit=%d stderr=%q, want 0 / signaled: 1", code, errw)
	}
	if got := runB.wait(t, 20*time.Second); got != 143 {
		t.Fatalf("run --wait exit = %d, want 143", got)
	}
	slowAssertAborted(t, state, slowLoadJob(t, state, idB), "stop")
	// The supervisor (running job A) was not signaled.
	if tick.exited() {
		t.Fatal("tick-all exited after stop <other job>")
	}
	if got := slowLoadJob(t, state, idA); got.RunningSince == nil {
		t.Fatalf("job A stopped by stop <B>: %+v", got)
	}
	// Cleanup: terminate takes the supervisor down.
	code, _, errw = runAwayCmd(t, bin, env, folderA, "terminate")
	if code != 0 || !hasExactLine(errw, "signaled: 1") {
		t.Fatalf("cleanup terminate exit=%d stderr=%q", code, errw)
	}
	if got := tick.wait(t, 20*time.Second); got != 143 {
		t.Fatalf("tick-all exit = %d, want 143", got)
	}
	slowAssertAborted(t, state, slowLoadJob(t, state, idA), "terminate")
}

// TestSlowTerminateFromUnderSupervisorExcludesAncestors: a recipe
// that runs `away terminate` itself (supervisor -> make -> sh ->
// away) must not signal the supervisor above it.
func TestSlowTerminateFromUnderSupervisorExcludesAncestors(t *testing.T) {
	bin := buildAwaySlow(t)
	env, state := slowEnv(t, bin)
	folder := slowJobFolder(t, "anchor",
		"work:\n\t@echo ancestor-start\n\t@sh ./term.sh\n\t@echo remaining work = yes\n")
	script := "#!/bin/sh\n\"$AWAY_BIN\" terminate >anchor-out.txt 2>&1\necho \"terminate-exit=$?\" >>anchor-out.txt\n"
	if err := os.WriteFile(filepath.Join(folder, "term.sh"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	id := slowAddJob(t, bin, env, folder)
	tick := startAway(t, bin, env, folder, "tick-all")
	outPath := filepath.Join(folder, "anchor-out.txt")
	waitForSlow(t, 45*time.Second, "descendant terminate output", func() bool {
		data, err := os.ReadFile(outPath)
		// Wait for both lines: the script writes "signaled: 0" first
		// and appends "terminate-exit=0" on the next line, so a
		// single-line wait races the assertion below.
		return err == nil && strings.Contains(string(data), "signaled: 0") &&
			strings.Contains(string(data), "terminate-exit=0")
	})
	data, _ := os.ReadFile(outPath)
	if !hasExactLine(string(data), "signaled: 0") || !strings.Contains(string(data), "terminate-exit=0") {
		t.Fatalf("descendant terminate output wrong:\n%s", data)
	}
	if got := slowLoadJob(t, state, id); got.Aborts != 0 || got.KilledBy == "abort" {
		t.Fatalf("supervisor was signaled by its descendant: %+v", got)
	}
	// Cleanup: this test process is not the supervisor's ancestor,
	// so terminate reaches it.
	_, _, _ = runAwayCmd(t, bin, env, folder, "terminate")
	_ = tick.wait(t, 20*time.Second)
	if got := slowLoadJob(t, state, id); got.Aborts > 1 {
		t.Fatalf("job aborted %d times, want at most the cleanup abort", got.Aborts)
	}
}

func hasExactLine(s, want string) bool {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimRight(l, "\r") == want {
			return true
		}
	}
	return false
}
