package tick

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestMain puts a fake `make` on PATH so reachability checks
// (toolpaths.Lookup) never scan the host's (possibly slow/network)
// PATH. Tests that need an empty PATH override it with t.Setenv.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ticktest-make-*")
	if err != nil {
		os.Exit(1)
	}
	makeName := "make"
	if runtime.GOOS == "windows" {
		makeName = "make.exe"
	}
	makePath := filepath.Join(dir, makeName)
	perm := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		perm = 0o755
	}
	if err := os.WriteFile(makePath, nil, perm); err != nil {
		os.RemoveAll(dir)
		os.Exit(1)
	}
	oldPath := os.Getenv("PATH")
	os.Setenv("PATH", dir)
	code := m.Run()
	os.Setenv("PATH", oldPath)
	os.RemoveAll(dir)
	os.Exit(code)
}
