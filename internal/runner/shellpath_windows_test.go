package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func touch(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(p)
}

func TestWithPOSIXShell(t *testing.T) {
	root := t.TempDir()
	cmdDir := touch(t, root, "Git", "cmd", "git.exe")
	mingw := touch(t, root, "Git", "mingw64", "bin", "git.exe")
	usr := touch(t, root, "Git", "usr", "bin", "sh.exe")
	wsl := touch(t, root, "WindowsApps", "bash.exe")
	bare := touch(t, root, "other", "cmd", "git.exe")
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"git cmd on PATH", []string{"Path=" + wsl + ";" + cmdDir}, "Path=" + usr + ";" + wsl + ";" + cmdDir},
		{"git mingw64 on PATH", []string{"PATH=" + mingw}, "PATH=" + usr + ";" + mingw},
		{"sh already there", []string{"PATH=" + wsl + ";" + usr}, "PATH=" + wsl + ";" + usr},
		{"git without sh", []string{"PATH=" + bare}, "PATH=" + bare},
		{"default install", []string{"PATH=" + wsl, "ProgramFiles=" + root}, "PATH=" + usr + ";" + wsl},
		{"no git", []string{"PATH=" + wsl}, "PATH=" + wsl},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.env[0]
			if got := withPOSIXShell(tc.env)[0]; got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.env[0] != before {
				t.Fatal("the caller's slice was changed")
			}
		})
	}
}

// TestRunWithSchedulerPath runs real make with a PATH like Task
// Scheduler's: Git's cmd folder, no sh.
func TestRunWithSchedulerPath(t *testing.T) {
	mk, err := exec.LookPath("make")
	if err != nil {
		t.Skip("make not installed")
	}
	gitCmd := filepath.Join(os.Getenv("ProgramFiles"), "Git", "cmd")
	if !isFile(filepath.Join(gitCmd, "git.exe")) {
		t.Skip("Git for Windows not in the default folder")
	}
	dir := t.TempDir()
	mf := "SHELL := bash\n.SHELLFLAGS := -eu -o pipefail -c\nall:\n\t@test -f Makefile && echo \"shell-ok $$(cat Makefile | grep -c SHELL)\"\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mf), 0o644); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, e := range os.Environ() {
		if name, _, _ := strings.Cut(e, "="); !strings.EqualFold(name, "PATH") {
			env = append(env, e)
		}
	}
	env = append(env, "PATH="+filepath.Join(os.Getenv("SystemRoot"), "System32")+";"+gitCmd)
	res, err := Run(context.Background(), Options{Dir: dir, Target: "all", MakeBin: mk, Env: env, Cap: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != 0 || !strings.Contains(strings.Join(res.Tail, "\n"), "shell-ok") {
		t.Fatalf("exit %d, tail %q", res.ExitCode, res.Tail)
	}
}
