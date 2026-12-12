// Away Team harness — cleanup verification (brief §8: PM checks temp/process
// counts before/after a suite run; the test does the same automatically).
// Author: Mistral Vibe (vibe default), 2026-12-12.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// leftoverTempDirs counts harness-prefixed folders in the shared temp dir.
func leftoverTempDirs(t *testing.T) int {
	t.Helper()
	base := os.TempDir()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("read %s: %v", base, err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), TempPrefix) {
			n++
		}
	}
	return n
}

// spawnSleeper starts a real long-lived process, records its PID, and returns
// the PID. It dies only via killTree. Absolute System32 path: a bare "ping"
// can resolve to an MSYS ping on this machine's PATH, whose fork emulation
// spawns extra PING.EXE processes the recorded PID does not cover.
func spawnSleeper(t *testing.T, reg *Registry, dir string) int {
	t.Helper()
	ping := filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")
	cmd := exec.Command(ping, "-n", "61", "127.0.0.1")
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		t.Fatalf("spawn sleeper: %v", err)
	}
	pid := cmd.Process.Pid
	pidFile := filepath.Join(dir, "sleeper.pid")
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil {
		_ = cmd.Process.Kill()
		t.Fatal(err)
	}
	reg.PidFile(pidFile)
	return pid
}

// TestCleanupLeavesNoTempFoldersAndNoProcesses counts harness leftovers
// before and after a full fixture + Clean lifecycle: the counts must match,
// and the started process must be dead.
func TestCleanupLeavesNoTempFoldersAndNoProcesses(t *testing.T) {
	before := leftoverTempDirs(t)

	root := filepath.Join(os.TempDir(), fmt.Sprintf("%s%d-test", TempPrefix, time.Now().UnixNano()))
	if err := Generate(root, VariantDetached, 1); err != nil {
		t.Fatal(err)
	}
	var reg Registry
	reg.TempDir(root)
	t.Cleanup(func() { _ = reg.Clean() }) // leak-proof even on t.Fatalf paths

	// Real run: consumes a todo and spawns the fixture's detached child.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := runMake(t, root, false, ctx)
	if res.exit != 0 {
		t.Fatalf("fixture run exit = %d (out: %q)", res.exit, res.out)
	}

	// The fixture's own detached child plus an extra sleeper: both must die.
	sleeper := 0
	if os.Getenv("HARNESS_NO_SLEEPER") == "" {
		sleeper = spawnSleeper(t, &reg, root)
	}
	childPid := readPidFile(t, filepath.Join(root, ChildPidFile))
	reg.PidFile(filepath.Join(root, ChildPidFile))
	if !pidAlive(childPid) || (sleeper != 0 && !pidAlive(sleeper)) {
		t.Fatalf("preconditions: child pid %d alive=%v, sleeper pid %d alive=%v",
			childPid, pidAlive(childPid), sleeper, sleeper != 0 && pidAlive(sleeper))
	}

	if err := reg.Clean(); err != nil {
		countPings := func() int {
			out, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq PING.EXE", "/NH", "/FO", "CSV").Output()
			return strings.Count(string(out), "PING.EXE")
		}
		t.Logf("ping count after failed Clean: %d (child pid %d alive=%v)",
			countPings(), childPid, pidAlive(childPid))
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if e := os.Remove(root); e == nil {
				t.Logf("root finally removable after %s", time.Since(time.Now().Add(-time.Second)).Round(time.Second))
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatalf("Clean: %v", err)
	}

	if !waitForDead(childPid, 5*time.Second) {
		t.Fatalf("fixture child pid %d survived Clean", childPid)
	}
	if sleeper != 0 && !waitForDead(sleeper, 5*time.Second) {
		t.Fatalf("sleeper pid %d survived Clean", sleeper)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("temp root %s survived Clean", root)
	}
	if after := leftoverTempDirs(t); after != before {
		t.Fatalf("harness temp folders: before=%d after=%d — cleanup leaked", before, after)
	}
}

// TestCleanIsIdempotent proves a second Clean on the same (emptied) registry
// and on a registry pointing at already-removed paths is a no-op, not an error.
func TestCleanIsIdempotent(t *testing.T) {
	var reg Registry
	if err := reg.Clean(); err != nil {
		t.Fatalf("empty Clean: %v", err)
	}
	root := filepath.Join(os.TempDir(), fmt.Sprintf("%s%d-idem", TempPrefix, time.Now().UnixNano()))
	if err := Generate(root, VariantOK, 0); err != nil {
		t.Fatal(err)
	}
	reg.TempDir(root)
	t.Cleanup(func() { _ = reg.Clean() }) // leak-proof even on t.Fatalf paths
	reg.PidFile(filepath.Join(root, "missing.pid")) // never created
	if err := reg.Clean(); err != nil {
		t.Fatalf("first Clean: %v", err)
	}
	if err := reg.Clean(); err != nil {
		t.Fatalf("second Clean: %v", err)
	}
}
