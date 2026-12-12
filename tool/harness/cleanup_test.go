// Away Team harness — cleanup verification (brief §8: PM checks temp/process
// counts before/after a suite run; the test does the same automatically).
// Author: Mistral Vibe (vibe default), 2026-12-12.
package main

import (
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

// TestCleanupLeavesNoTempFoldersAndNoProcesses lives in slow_test.go behind
// the 'slow' build tag: it spawns real processes and waits real seconds
// (brief §6.1 "fast by construction").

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
	t.Cleanup(func() { _ = reg.Clean() })           // leak-proof even on t.Fatalf paths
	reg.PidFile(filepath.Join(root, "missing.pid")) // never created
	if err := reg.Clean(); err != nil {
		t.Fatalf("first Clean: %v", err)
	}
	if err := reg.Clean(); err != nil {
		t.Fatalf("second Clean: %v", err)
	}
}
