//go:build slow

package makefile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Real-make integration: discovery must not build the default target
// (recipe counter file) and must see file + env variables. Skipped
// (not failed) when no make is on PATH.
func TestDiscoverRealMakeDoesNotBuild(t *testing.T) {
	makeExe, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make on PATH: %v", err)
	}
	dir := t.TempDir()
	writeMakefile(t, dir, strings.Join([]string{
		"FOO = bar",
		"export EXPORTED = yes",
		"",
		"all:",
		"\t@echo built > built.txt",
		"",
	}, "\n"))
	t.Setenv("JOBS", "from-env")
	disc, err := Discover(context.Background(), dir, makeExe)
	if err != nil {
		t.Fatal(err)
	}
	if disc.Source != SourceMake {
		t.Fatalf("source = %q (make err %v, exit %d, stderr %q)", disc.Source, disc.MakeErr, disc.MakeExit, disc.Stderr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "built.txt")); !os.IsNotExist(statErr) {
		t.Errorf("discovery built the default target (built.txt exists, stat err %v)", statErr)
	}
	for _, name := range []string{"FOO", "EXPORTED", "JOBS"} {
		v, ok := disc.Lookup(name)
		if !ok {
			t.Errorf("real discovery missed %s", name)
			continue
		}
		_ = v
	}
	if v, _ := disc.Lookup("JOBS"); v.Origin != OriginEnvironment {
		t.Errorf("JOBS origin = %q, want environment", v.Origin)
	}
	// Normalization from the user's seat: lowercase jobs -> JOBS.
	out, err := NormalizeVars(map[string]string{"jobs": "3", "dry": "1"}, disc)
	if err != nil || out["JOBS"] != "3" || len(out) != 1 {
		t.Errorf("NormalizeVars real = %v, %v", out, err)
	}
	// Target check by exit code against the real make.
	exists, err := CheckTarget(context.Background(), dir, makeExe, "all")
	if err != nil || !exists {
		t.Errorf("CheckTarget(all) = %v, %v", exists, err)
	}
	exists, err = CheckTarget(context.Background(), dir, makeExe, "nosuchtgt")
	if err != nil || exists {
		t.Errorf("CheckTarget(nosuchtgt) = %v, %v", exists, err)
	}
}
