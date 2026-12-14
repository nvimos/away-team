//go:build windows && slow

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)

package kill

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func startSleeper(t *testing.T, seconds int) (pid int, pidfile string) {
	t.Helper()
	pidfile = filepath.Join(t.TempDir(), "sleeper.pid")
	cmd := exec.Command(sleeperExe, "-pidfile", pidfile, "-seconds", strconv.Itoa(seconds))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleeper: %v", err)
	}
	pid = waitPIDFile(t, pidfile, 10*time.Second)
	cleanupKill(t, cmd.Process.Pid, pid)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return pid, pidfile
}

// TestIdentityVerification proves the PID+creation-time gate: the same PID with
// a different creation time is refused, so the taskkill fallback cannot be
// tricked into killing a recycled PID (D22).
func TestIdentityVerification(t *testing.T) {
	pid, _ := startSleeper(t, 600)

	id, err := CaptureIdentity(pid)
	if err != nil {
		t.Fatalf("capture identity: %v", err)
	}
	if !id.Verify() {
		t.Fatalf("fresh identity %s did not verify", id)
	}

	wrong := Identity{PID: pid, Created: id.Created + 1}
	if wrong.Verify() {
		t.Fatalf("identity with a bumped creation time verified: %s", wrong)
	}
	// Refusing must leave the process alone.
	err = KillVerifiedTree(context.Background(), wrong)
	var mismatch *IdentityMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("KillVerifiedTree with a mismatch returned %v, want *IdentityMismatchError", err)
	}
	if !ProcessAlive(pid) {
		t.Fatalf("mismatch refusal nevertheless killed pid %d", pid)
	}

	// A PID paired with another live process's creation time must also fail;
	// this is the realistic PID-reuse shape.
	self, err := CaptureIdentity(os.Getpid())
	if err != nil {
		t.Fatalf("capture own identity: %v", err)
	}
	reused := Identity{PID: pid, Created: self.Created}
	if reused.Verify() {
		t.Fatalf("PID paired with a different process's creation time verified: %s", reused)
	}

	_ = exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
	waitDead(t, pid, 5*time.Second)
	if id.Verify() {
		t.Fatalf("identity %s verified after the process was killed", id)
	}
}

// TestTaskkillFallbackKillsDetachedTree exercises the logged fallback end to
// end: verify PID+creation time, then taskkill /T /F takes the parent and its
// detached child.
func TestTaskkillFallbackKillsDetachedTree(t *testing.T) {
	pids := filepath.Join(t.TempDir(), "sleeper.pid")
	cmd := exec.Command(spawnerExe, "-sleeper", sleeperExe, "-pidfile", pids, "-hold", "60s")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start spawner: %v", err)
	}
	sleeperPID := waitPIDFile(t, pids, 10*time.Second)
	spawnerPID := waitPIDFile(t, pids+".spawner", 10*time.Second)
	cleanupKill(t, cmd.Process.Pid, spawnerPID, sleeperPID)
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	id, err := CaptureIdentity(spawnerPID)
	if err != nil {
		t.Fatalf("capture spawner identity: %v", err)
	}
	if !id.Verify() || !ProcessAlive(sleeperPID) {
		t.Fatalf("preconditions: identity %s verify=%v sleeperAlive=%v", id, id.Verify(), ProcessAlive(sleeperPID))
	}
	t.Logf("fallback will kill verified root %s; detached child pid %d alive", id, sleeperPID)

	if err := KillVerifiedTree(context.Background(), id); err != nil {
		t.Fatalf("%s: %v", TaskkillCommand(id), err)
	}
	waitDead(t, spawnerPID, 5*time.Second)
	waitDead(t, sleeperPID, 5*time.Second)
}

func TestTaskkillCommand(t *testing.T) {
	got := TaskkillCommand(Identity{PID: 4321, Created: 99})
	want := "taskkill /T /F /PID 4321"
	if got != want {
		t.Fatalf("TaskkillCommand = %q, want %q", got, want)
	}
}
