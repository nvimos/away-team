//go:build unix

package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// procIdentity is a process's PID plus, where the platform exposes it,
// a creation-time token. On linux the token is field 22 (starttime) of
// /proc/<pid>/stat, read at Start and re-verified before firing (D22).
// Elsewhere (darwin has no /proc) the token is empty and verification
// degrades to live process-group checks: the group named by the PID
// must still exist and, if the leader is alive, still lead that group.
// The residual window there is PID reuse into a same-numbered group
// between capture and kill — documented, and closed on linux.
type procIdentity struct {
	PID       int
	StartTime string
}

// treeKiller kills an entire process tree rooted at a verified identity.
// Keeping it behind an interface (D30) lets tests inject a fake on any OS.
type treeKiller interface {
	Kill(procIdentity) error
}

// pgidKiller kills the process group started with Setpgid (see
// setSysProcAttr), the closest non-Windows analogue of `taskkill /T /F`,
// but only after verifying the captured identity.
type pgidKiller struct{}

func (pgidKiller) Kill(id procIdentity) error {
	if id.PID <= 0 {
		return errIdentityMismatch
	}
	if err := verifyProcIdentity(id); err != nil {
		return err
	}
	if err := syscall.Kill(-id.PID, syscall.SIGKILL); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return errProcessGone
		}
		return fmt.Errorf("runner: kill process group %d: %w", id.PID, err)
	}
	return nil
}

// verifyProcIdentity implements the unix side of the D22 gate: linux
// creation-time comparison (a zombie leader counts as gone — it exited
// and is only awaiting Wait's reap), then group existence, then a
// still-live leader must still own the group.
func verifyProcIdentity(id procIdentity) error {
	if id.StartTime != "" {
		start, state, err := readProcStat(id.PID)
		if err != nil {
			return fmt.Errorf("%w: %v", errProcessGone, err)
		}
		if start != id.StartTime {
			return errIdentityMismatch
		}
		if state == 'Z' || state == 'X' {
			return errProcessGone
		}
	}
	if err := syscall.Kill(-id.PID, 0); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return errProcessGone
		}
		return fmt.Errorf("runner: probe process group %d: %w", id.PID, err)
	}
	// A still-live leader must still own the group captured at Start;
	// a recycled PID in someone else's group is a mismatch, not a target.
	if err := syscall.Kill(id.PID, 0); err == nil {
		if pgid, err := syscall.Getpgid(id.PID); err == nil && pgid != id.PID {
			return errIdentityMismatch
		}
	}
	return nil
}

// captureProcIdentity reads the leader's start token (linux) or records
// just the PID (other unix). A linux read failure means the process is
// already gone.
func captureProcIdentity(pid int) (procIdentity, error) {
	id := procIdentity{PID: pid}
	if runtime.GOOS == "linux" {
		start, _, err := readProcStat(pid)
		if err != nil {
			return procIdentity{}, err
		}
		id.StartTime = start
	}
	return id, nil
}

// readProcStat returns field 22 (starttime) and field 3 (state) of
// /proc/<pid>/stat. comm (field 2) is parenthesised and may contain
// spaces or parens, so parsing resumes after the last ')'.
func readProcStat(pid int) (startTime string, state byte, err error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", 0, err
	}
	s := string(data)
	closeParen := strings.LastIndexByte(s, ')')
	if closeParen < 0 {
		return "", 0, fmt.Errorf("runner: malformed /proc/%d/stat", pid)
	}
	// Remainder tokens start at field 3 (state): index 0 is state and
	// field 22 (starttime) is index 19.
	fields := strings.Fields(s[closeParen+1:])
	if len(fields) < 20 {
		return "", 0, fmt.Errorf("runner: malformed /proc/%d/stat", pid)
	}
	return fields[19], fields[0][0], nil
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = pgidKiller{}

// Job Object state is Windows-only; Unix kills the process group.
type jobState struct{}

func prepareJobObject(*exec.Cmd) jobState { return jobState{} }
func finishJobStart(*jobState, int) bool  { return false }
func closeJobObject(jobState)             {}
func closeJobOnDirectKill(*jobState)      {}
func jobAssigned(jobState) bool           { return false }
func primaryKillerReady(jobState) bool    { return true }
func killerForRun(jobState) treeKiller    { return defaultKiller }

// setSysProcAttr puts the child in its own process group so a tree kill can
// reach grandchildren.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
