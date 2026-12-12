//go:build slow

// Away Team harness — slow real-process tests (brief §6.1 "fast by
// construction"): these spawn real make/powershell/ping processes and sleep
// real seconds, so they run only with `go test -tags slow`.
// Author: Mistral Vibe (vibe default), 2026-12-12.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestOKVariantCountAfterWork drives the ok variant through three real runs:
// count decreases each run and flips to no at zero — the D1/D27 contract.
func TestOKVariantCountAfterWork(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ok")
	if err := Generate(root, VariantOK, 2); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		yes  bool
		cnt  int
		left int
	}{{true, 1, 1}, {false, 0, 0}, {false, 0, 0}}
	for i, w := range want {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		res := runMake(t, root, false, ctx)
		cancel()
		if res.exit != 0 {
			t.Fatalf("run %d: exit = %d (out: %q)", i, res.exit, res.out)
		}
		yes, cnt, found := statusOf(res.out)
		if !found || yes != w.yes || cnt == nil || *cnt != w.cnt {
			t.Fatalf("run %d: status = (yes=%v cnt=%v found=%v), want (yes=%v cnt=%d); out: %q",
				i, yes, cnt, found, w.yes, w.cnt, res.out)
		}
		if n := todoCount(t, root); n != w.left {
			t.Fatalf("run %d: %d todos left, want %d", i, n, w.left)
		}
	}
}

// TestSlowVariantSleepsPastCap proves the slow variant's real run exceeds a
// short cap and that the harness kill path terminates it (the same shape
// away's cap-kill must handle).
func TestSlowVariantSleepsPastCap(t *testing.T) {
	root := filepath.Join(t.TempDir(), "slow")
	if err := Generate(root, VariantSlow, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	res := runMake(t, root, false, ctx)
	if res.exit == 0 {
		t.Fatalf("slow run finished within cap (exit 0, %.1fs): out %q", time.Since(start).Seconds(), res.out)
	}
	if time.Since(start) < time.Second {
		t.Fatalf("slow run gave up too early (%.1fs) — sleep line missing?", time.Since(start).Seconds())
	}
	if yes, cnt, found := statusOf(res.out); found {
		t.Fatalf("killed run printed a status line (yes=%v cnt=%v); D1 says killed runs print none", yes, cnt)
	}
}

// TestDetachedVariantSpawnsChild proves the detached variant records a live
// child PID and that Registry.Clean kills it and removes the folder.
func TestDetachedVariantSpawnsChild(t *testing.T) {
	root := filepath.Join(t.TempDir(), "detached")
	if err := Generate(root, VariantDetached, 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res := runMake(t, root, false, ctx)
	if res.exit != 0 {
		t.Fatalf("run exit = %d (out: %q)", res.exit, res.out)
	}
	pid := readPidFile(t, filepath.Join(root, ChildPidFile))
	if !pidAlive(pid) {
		t.Fatalf("child pid %d not alive after run", pid)
	}
	var reg Registry
	reg.TempDir(root)
	reg.PidFile(filepath.Join(root, ChildPidFile))
	// Safety net: even a t.Fatalf before the explicit Clean below must not
	// leak the temp folder or the 300 s sleeper (Clean is idempotent).
	t.Cleanup(func() { _ = reg.Clean() })
	if err := reg.Clean(); err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if !waitForDead(pid, 5*time.Second) {
		t.Fatalf("child pid %d survived Clean", pid)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("temp root %s survived Clean", root)
	}
}

// TestStaleCountPatternIsStale is the §6 "shown red once" check in test form.
// The brief's §2.5 single-invocation pattern assumes a recursive reference on
// the last recipe line is expanded after the work. On this machine's GNU Make
// 4.4.1 the $(shell) result is cached per invocation, so that pattern reports
// the PRE-work count — stale by one. This is why the fixture computes real
// runs' count in a fresh sub-make (the brief's endorsed second invocation).
// If a future make fixes the cache, this test fails and the fixture can go
// back to the single-invocation form.
func TestStaleCountPatternIsStale(t *testing.T) {
	root := t.TempDir()
	if err := Generate(root, VariantOK, 2); err != nil {
		t.Fatal(err)
	}
	// Rewrite the body into the single-invocation canonical pattern.
	mk := fixtureHeader +
		"ifeq ($(DRY),1)\nall:\n\t" + statusLine + "\nelse\nall:\n\t" + workLine +
		"\n\t" + statusLine + "\nendif\n"
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res := runMake(t, root, false, ctx)
	if res.exit != 0 {
		t.Fatalf("exit = %d (out: %q)", res.exit, res.out)
	}
	_, cnt, found := statusOf(res.out)
	if !found || cnt == nil {
		t.Fatalf("no count parsed from %q", res.out)
	}
	if *cnt != 2 {
		t.Fatalf("single-invocation pattern unexpectedly reported fresh count %d — GNU make no longer caches $(shell); the fixture can drop the sub-make", *cnt)
	}
	t.Logf("single-invocation pattern reported count=%d while work/ holds 1 file: stale confirmed", *cnt)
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
