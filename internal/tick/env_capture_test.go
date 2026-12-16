package tick

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"away/internal/envcap"
)

// TestUnreachableUsesStoredEnvCapture pins TASK-378's reachability edge: a
// job with an EnvRef is judged by its captured make/PATH, not the ambient
// environment; a missing make or sidecar blocks it with a clear reason.
func TestUnreachableUsesStoredEnvCapture(t *testing.T) {
	jobDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(jobDir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateDir := t.TempDir()
	makeDir := t.TempDir()
	makeName := "make"
	if runtime.GOOS == "windows" {
		makeName = "make.exe"
	}
	makePath := filepath.Join(makeDir, makeName)
	if err := os.WriteFile(makePath, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	ref, err := envcap.Save(stateDir, envcap.CaptureFrom([]string{"PATH=" + makeDir}, makePath))
	if err != nil {
		t.Fatal(err)
	}
	j := activeJob(t, "envcapreach")
	j.Dir = jobDir
	j.EnvRef = ref

	t.Setenv("PATH", t.TempDir()) // ambient PATH no longer has the make
	if reason := unreachable(j, nil, stateDir); reason != "" {
		t.Fatalf("unreachable with stored make %q = %q, want reachable", makePath, reason)
	}

	if err := os.Remove(makePath); err != nil {
		t.Fatal(err)
	}
	if reason := unreachable(j, nil, stateDir); !strings.Contains(reason, "make unreachable") {
		t.Fatalf("unreachable with missing stored make = %q, want make unreachable", reason)
	}

	j.EnvRef = "env/missing.json"
	if reason := unreachable(j, nil, stateDir); !strings.Contains(reason, "environment capture unreachable") {
		t.Fatalf("unreachable with missing capture = %q, want environment capture unreachable", reason)
	}
}
