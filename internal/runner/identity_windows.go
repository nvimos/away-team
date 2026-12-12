//go:build windows

package runner

import (
	"fmt"
	"syscall"
)

// procIdentity is a process's PID plus its kernel creation time
// (FILETIME ticks). PIDs are reused, so a bare PID is never permission
// to kill (D22): the identity is captured at Start and re-verified
// immediately before the fallback kill fires. Pattern copied from
// tool/spike/kill's Identity, kept internal to this package; the spike's
// Job Object primary remains a later lane (see killer_windows.go).
type procIdentity struct {
	PID     int
	Created uint64
}

// Process access rights (processthreadsapi.h).
const (
	processQueryLimitedInformation = 0x1000
	processSynchronize             = 0x00100000
)

const waitTimeout = 0x00000102

// captureProcIdentity opens pid and reads its kernel creation time.
func captureProcIdentity(pid int) (procIdentity, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return procIdentity{}, fmt.Errorf("runner: OpenProcess(pid=%d): %w", pid, err)
	}
	defer syscall.CloseHandle(h)

	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return procIdentity{}, fmt.Errorf("runner: GetProcessTimes(pid=%d): %w", pid, err)
	}
	return procIdentity{
		PID:     pid,
		Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime),
	}, nil
}

// verifyProcIdentity re-reads the creation time and requires the same
// process to still be running. It returns errProcessGone when the PID
// no longer resolves to a live process and errIdentityMismatch when it
// now names a different process (PID reuse).
func verifyProcIdentity(id procIdentity) error {
	cur, err := captureProcIdentity(id.PID)
	if err != nil {
		return fmt.Errorf("%w: %v", errProcessGone, err)
	}
	if cur.Created != id.Created {
		return errIdentityMismatch
	}
	if !processRunning(id.PID) {
		return errProcessGone
	}
	return nil
}

// processRunning reports whether pid still names a live process.
func processRunning(pid int) bool {
	h, err := syscall.OpenProcess(processSynchronize|processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)

	ev, err := syscall.WaitForSingleObject(h, 0)
	return err == nil && ev == waitTimeout
}
