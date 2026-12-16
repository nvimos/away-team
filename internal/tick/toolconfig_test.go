package tick

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestUnreachableMakeViaConfigTier pins TASK-333 wiring: with an
// empty PATH, a make reachable through the tier-1 config list counts
// as reachable. (A stale tier on a host whose built-in locations hold
// make — the owner's machines do — is rescued by tier 3 instead, so
// the blocked direction is pinned at the toolpaths level, not here.)
func TestUnreachableMakeViaConfigTier(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	makeName := "make"
	if runtime.GOOS == "windows" {
		makeName = "make.exe"
	}
	makePath := filepath.Join(binDir, makeName)
	perm := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		perm = 0o755 // StatExecutable wants the bit off-Windows
	}
	if err := os.WriteFile(makePath, nil, perm); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	j := activeJob(t, "cfgmk")
	j.Dir = dir

	good := map[string][]string{"make": {binDir}}
	if reason := unreachable(j, good, ""); reason != "" {
		t.Fatalf("unreachable with config make = %q, want reachable", reason)
	}
}
