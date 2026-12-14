//go:build windows && slow

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)

package kill

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var (
	packageDir    string
	helperDir     string
	sleeperExe    string
	spawnerExe    string
	supervisorExe string
	makeExe       string
	makeErr       error
)

func TestMain(m *testing.M) {
	code := runTestMain(m)
	os.Exit(code)
}

func runTestMain(m *testing.M) int {
	var err error
	packageDir, err = os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe kill: getwd: %v\n", err)
		return 2
	}
	helperDir, err = os.MkdirTemp("", "away-probe-kill-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe kill: temp dir: %v\n", err)
		return 2
	}
	defer os.RemoveAll(helperDir)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "build", "-o", helperDir+string(os.PathSeparator), "./cmd/...")
	build.Dir = packageDir
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "probe kill: build helpers: %v\n%s\n", err, out)
		return 2
	}
	sleeperExe = filepath.Join(helperDir, "sleeper.exe")
	spawnerExe = filepath.Join(helperDir, "spawner.exe")
	supervisorExe = filepath.Join(helperDir, "supervisor.exe")
	for _, exe := range []string{sleeperExe, spawnerExe, supervisorExe} {
		if _, err := os.Stat(exe); err != nil {
			fmt.Fprintf(os.Stderr, "probe kill: helper missing: %v\n", err)
			return 2
		}
	}

	makeExe, makeErr = exec.LookPath("make")
	return m.Run()
}

func makeEnv(pids string) []string {
	return append(os.Environ(),
		"SPAWNER="+filepath.ToSlash(spawnerExe),
		"SLEEPER="+filepath.ToSlash(sleeperExe),
		"PIDS_FILE="+filepath.ToSlash(pids),
	)
}

func waitPIDFile(t *testing.T, path string, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(path)
		if err == nil {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(b)))
			if convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("pid file %s did not appear within %s", path, timeout)
	return 0
}

func waitDead(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !ProcessAlive(pid) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("pid %d is still alive after %s", pid, timeout)
}

// cleanupKill registers a last-resort cleanup so a failed assertion never
// leaves a detached sleeper behind.
func cleanupKill(t *testing.T, pids ...int) {
	t.Helper()
	t.Cleanup(func() {
		for _, pid := range pids {
			if pid > 0 && ProcessAlive(pid) {
				_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
			}
		}
	})
}

// TestTerminateJobObjectKillsDetachedTree is proof (a) from the brief: a real
// make -f probe.mk runs in a kill-on-close job, its recipe spawns a detached
// child that outlives make and the spawner, and TerminateJobObject kills that
// child too.
func TestTerminateJobObjectKillsDetachedTree(t *testing.T) {
	if makeErr != nil {
		t.Skipf("make not on PATH: %v", makeErr)
	}
	if inJob, err := ProcessInAnyJob(os.Getpid()); err == nil {
		t.Logf("test process currently in a job: %v (nested assignment exercised if true)", inJob)
	}

	job, err := NewKillOnCloseJob()
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	t.Cleanup(func() {
		_ = job.Terminate(1)
		_ = job.Close()
	})

	pids := filepath.Join(t.TempDir(), "sleeper.pid")
	cmd, err := StartInJob(job, packageDir, makeEnv(pids), makeExe, "-f", "probe.mk")
	if err != nil {
		if IsNestedJobError(err) {
			t.Fatalf("nested-job restriction on this host, job-object proof cannot run: %v", err)
		}
		t.Fatalf("start make in job: %v", err)
	}

	sleeperPID := waitPIDFile(t, pids, 15*time.Second)
	spawnerPID := waitPIDFile(t, pids+".spawner", 15*time.Second)
	cleanupKill(t, cmd.Process.Pid, spawnerPID, sleeperPID)

	if err := cmd.Wait(); err != nil {
		t.Fatalf("make -f probe.mk failed: %v", err)
	}
	waitDead(t, spawnerPID, 5*time.Second)
	if !ProcessAlive(sleeperPID) {
		t.Fatalf("detached sleeper pid %d died before the job was terminated; the proof would be vacuous", sleeperPID)
	}
	t.Logf("before TerminateJobObject: make(pid=%d) exited, spawner(pid=%d) exited, sleeper(pid=%d) alive",
		cmd.Process.Pid, spawnerPID, sleeperPID)

	if err := job.Terminate(1); err != nil {
		t.Fatalf("TerminateJobObject: %v", err)
	}
	waitDead(t, sleeperPID, 5*time.Second)
}

// TestKillOnJobCloseAfterOwnerExit is proof (b): the process that owns the job
// handle exits without calling TerminateJobObject or Close. The kernel closes
// the last handle, and JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE kills the detached
// sleeper. This is the tick-process-dies case.
func TestKillOnJobCloseAfterOwnerExit(t *testing.T) {
	if makeErr != nil {
		t.Skipf("make not on PATH: %v", makeErr)
	}
	pids := filepath.Join(t.TempDir(), "sleeper.pid")

	var stderr bytes.Buffer
	supervisor := exec.Command(supervisorExe,
		"-make", makeExe,
		"-dir", packageDir,
		"-linger", "3s",
	)
	supervisor.Env = makeEnv(pids)
	supervisor.Stderr = &stderr
	supervisor.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := supervisor.Start(); err != nil {
		t.Fatalf("start supervisor: %v", err)
	}

	sleeperPID := waitPIDFile(t, pids, 15*time.Second)
	spawnerPID := waitPIDFile(t, pids+".spawner", 15*time.Second)
	cleanupKill(t, supervisor.Process.Pid, spawnerPID, sleeperPID)

	if !ProcessAlive(sleeperPID) {
		t.Fatalf("supervisor stderr:\n%s\ndetached sleeper %d was not alive before owner exit", stderr.String(), sleeperPID)
	}
	if !ProcessAlive(supervisor.Process.Pid) {
		t.Fatalf("supervisor exited before the observation window; stderr:\n%s", stderr.String())
	}
	t.Logf("before owner exit: supervisor(pid=%d) alive, sleeper(pid=%d) alive", supervisor.Process.Pid, sleeperPID)

	if err := supervisor.Wait(); err != nil {
		t.Fatalf("supervisor failed: %v (stderr:\n%s)", err, stderr.String())
	}
	waitDead(t, sleeperPID, 5*time.Second)
	t.Logf("owner pid %d exited without TerminateJobObject; sleeper pid %d is dead (kill-on-job-close)",
		supervisor.Process.Pid, sleeperPID)
}

// TestNestedJobAssignmentReporting exercises the real host's nested-job
// behaviour and records it. Windows 8+ normally permits nested assignment; if
// this host refuses it, AssignPID must return an AssignError that
// IsNestedJobError recognises. Either outcome is reported, never silently
// assumed.
func TestNestedJobAssignmentReporting(t *testing.T) {
	if inJob, err := ProcessInAnyJob(os.Getpid()); err == nil {
		t.Logf("test process in a job before we start: %v", inJob)
	}

	pids := filepath.Join(t.TempDir(), "sleeper.pid")
	child := exec.Command(sleeperExe, "-pidfile", pids, "-seconds", "600")
	child.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := child.Start(); err != nil {
		t.Fatalf("start sleeper: %v", err)
	}
	sleeperPID := waitPIDFile(t, pids, 10*time.Second)
	cleanupKill(t, child.Process.Pid, sleeperPID)
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})

	inJob, err := ProcessInAnyJob(sleeperPID)
	if err != nil {
		t.Fatalf("IsProcessInJob: %v", err)
	}
	t.Logf("sleeper pid %d in a job before assignment: %v", sleeperPID, inJob)

	outer, err := newJobWithFlags(0)
	if err != nil {
		t.Fatalf("create outer job: %v", err)
	}
	defer outer.Close()
	inner, err := newJobWithFlags(0)
	if err != nil {
		t.Fatalf("create inner job: %v", err)
	}
	defer inner.Close()

	if err := outer.AssignPID(sleeperPID); err != nil {
		t.Fatalf("assign to outer job: %v", err)
	}
	err = inner.AssignPID(sleeperPID)
	switch {
	case err == nil:
		t.Log("host permits nested assignment (Windows 8+ behaviour); refusal path covered by unit classification test")
	case IsNestedJobError(err):
		t.Logf("host refused nested assignment, reported as required: %v", err)
	default:
		t.Fatalf("assignment failed but was not classified as a nested-job refusal: %v", err)
	}
}
