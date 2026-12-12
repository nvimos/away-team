// Away Team harness — cleanup registry (brief §8: "a test cleans up after
// itself — temp dirs, processes ... registered with cleanup in the same
// change"). Author: Mistral Vibe (vibe default), 2026-12-12.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// TempPrefix is the folder-name prefix every harness temp root uses, so a
// leftover count can find harness orphans in the shared temp dir.
const TempPrefix = "away-harness-"

// Registry accumulates the temp folders and PID files a harness run created
// and removes/kills them all on Clean. Zero value is ready to use.
type Registry struct {
	tempDirs []string // removed recursively, oldest first
	pidFiles []string // first line is a PID to taskkill before dir removal
}

// TempDir registers a temp folder for removal.
func (r *Registry) TempDir(dir string) { r.tempDirs = append(r.tempDirs, dir) }

// PidFile registers a file whose first line is a PID to kill on Clean.
func (r *Registry) PidFile(path string) { r.pidFiles = append(r.pidFiles, path) }

// Clean kills every registered PID (tree kill, no error if already gone),
// then removes every registered temp folder. It returns the first error but
// always attempts every entry, so a mid-list failure cannot leak the rest.
func (r *Registry) Clean() error {
	var firstErr error
	note := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for _, pf := range r.pidFiles {
		note(killPidFile(pf))
	}
	for _, d := range r.tempDirs {
		note(removeRetrying(d, 5*time.Second))
	}
	r.pidFiles, r.tempDirs = nil, nil
	return firstErr
}

// killPidFile kills the PID recorded in path's first line. A missing file or
// an already-dead PID is not an error: cleanup is idempotent.
func killPidFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	pid, perr := readPid(path)
	if perr != nil || pid <= 0 {
		return nil // empty/invalid pid file: nothing to kill
	}
	if err := killTree(pid); err != nil {
		return err
	}
	// Killed processes release their cwd asynchronously; wait briefly so
	// the caller's RemoveAll does not race a dying holder.
	waitForDead(pid, 5*time.Second)
	return nil
}

// readPid extracts the PID from a pid file's first line.
func readPid(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if line == "" && err != nil {
		return 0, nil // empty or unreadable line: nothing to kill
	}
	return strconv.Atoi(strings.TrimSpace(line))
}

// removeRetrying removes path, retrying briefly: Windows releases a killed
// process's cwd/file handles asynchronously, so the first RemoveAll can lose
// a race with a dying holder.
func removeRetrying(path string, within time.Duration) error {
	deadline := time.Now().Add(within)
	for {
		err := os.RemoveAll(path)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// killTree kills pid and its children via taskkill /T /F. An already-exited
// PID is not an error.
func killTree(pid int) error {
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	if err := cmd.Run(); err != nil {
		if pidAlive(pid) {
			return fmt.Errorf("taskkill /PID %d: %w", pid, err)
		}
	}
	return nil
}

// pidAlive reports whether a process with this PID exists right now. Windows
// reuses PIDs, so callers that need certainty should pair the PID with the
// recorded process creation time (D10/D22) — the harness kills only PIDs it
// itself recorded, so reuse is not a concern here.
func pidAlive(pid int) bool {
	cmd := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH", "/FO", "CSV")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "\""+strconv.Itoa(pid)+"\"")
}

// waitForDead polls pidAlive until the process is gone or the deadline
// passes; returns the final aliveness. taskkill /F is asynchronous in
// practice, so cleanup verification waits briefly.
func waitForDead(pid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for {
		if !pidAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}
