// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)

package kill

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Identity is the PID plus the process creation time. PIDs are reused on
// Windows, so a PID alone is never permission to kill (D22). Created is the
// creation time in 100 ns FILETIME ticks, the same number taskkill cannot check
// for us; the fallback must check it itself, immediately before killing.
type Identity struct {
	PID     int
	Created uint64
}

func (id Identity) String() string {
	return fmt.Sprintf("pid=%d created=%d", id.PID, id.Created)
}

// CaptureIdentity opens pid and reads its kernel creation time.
func CaptureIdentity(pid int) (Identity, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return Identity{}, fmt.Errorf("OpenProcess(pid=%d): %w", pid, err)
	}
	defer syscall.CloseHandle(h)

	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return Identity{}, fmt.Errorf("GetProcessTimes(pid=%d): %w", pid, err)
	}
	return Identity{
		PID:     pid,
		Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime),
	}, nil
}

// Verify re-reads the process creation time and compares it with the captured
// identity, and requires the process to still be running. False means the PID
// is gone, has exited, or now belongs to a different process.
func (id Identity) Verify() bool {
	now, err := CaptureIdentity(id.PID)
	if err != nil {
		return false
	}
	if now.Created != id.Created {
		return false
	}
	alive, err := ProcessRunning(id.PID)
	return err == nil && alive
}

// IdentityMismatchError means the fallback refused to kill because the PID no
// longer resolves to the process that was verified earlier.
type IdentityMismatchError struct {
	Identity Identity
}

func (e *IdentityMismatchError) Error() string {
	return fmt.Sprintf("refusing taskkill: %s does not match the live process (PID reused or process gone)", e.Identity)
}

// ProcessRunning reports whether pid still names a live process. An OpenProcess
// failure is reported as an error; ProcessAlive is the bool-only convenience.
func ProcessRunning(pid int) (bool, error) {
	h, err := syscall.OpenProcess(synchronize|processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false, err
	}
	defer syscall.CloseHandle(h)

	ev, err := syscall.WaitForSingleObject(h, 0)
	if err != nil {
		return false, err
	}
	return ev == waitTimeout, nil
}

// ProcessAlive is the bool-only form used by the kill proofs.
func ProcessAlive(pid int) bool {
	alive, err := ProcessRunning(pid)
	return err == nil && alive
}

// TaskkillCommand is the exact fallback command, kept in one place so the
// report, the logs and the tests agree.
func TaskkillCommand(id Identity) string {
	return "taskkill /T /F /PID " + strconv.Itoa(id.PID)
}

// KillVerifiedTree is the logged fallback for a failed job assignment: verify
// PID+creation time, then let taskkill walk the parent/child tree. The verify
// and the kill are not atomic; taskkill has no creation-time argument, so the
// race is narrowed to the window between Verify and process start and must be
// documented in W2. The job object stays the primary mechanism.
func KillVerifiedTree(ctx context.Context, id Identity) error {
	if !id.Verify() {
		return &IdentityMismatchError{Identity: id}
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cctx, "taskkill", "/T", "/F", "/PID", strconv.Itoa(id.PID))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s failed: %w (output: %s)", TaskkillCommand(id), err, strings.TrimSpace(string(out)))
	}
	return nil
}
