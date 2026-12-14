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
	perUser := touch(t, root, "Programs", "Git", "usr", "bin", "sh.exe")
	x86Git := touch(t, root, "GitX86", "Git", "usr", "bin", "sh.exe")
	// The built-in tier ends in the owner's absolute locations
	// (C:\tools\Shuttlecraft\usr\bin, A:\bin): on a machine that has
	// one, a PATH with no other sh resolves there instead of staying
	// unchanged. Compute that expectation rather than assuming.
	absBuiltin := ""
	for _, d := range []string{`C:\tools\Shuttlecraft\usr\bin`, `A:\bin`} {
		if isFile(filepath.Join(d, "sh.exe")) {
			absBuiltin = filepath.Clean(d)
			break
		}
	}
	wantNoGit := "PATH=" + wsl
	wantBare := "PATH=" + bare
	if absBuiltin != "" {
		wantNoGit = "PATH=" + absBuiltin + ";" + wsl
		wantBare = "PATH=" + absBuiltin + ";" + bare
	}
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"git cmd on PATH", []string{"Path=" + wsl + ";" + cmdDir}, "Path=" + usr + ";" + wsl + ";" + cmdDir},
		{"git mingw64 on PATH", []string{"PATH=" + mingw}, "PATH=" + usr + ";" + mingw},
		{"sh already there", []string{"PATH=" + wsl + ";" + usr}, "PATH=" + wsl + ";" + usr},
		{"git without sh", []string{"PATH=" + bare}, wantBare},
		{"default install", []string{"PATH=" + wsl, "ProgramFiles=" + root}, "PATH=" + usr + ";" + wsl},
		{"no git", []string{"PATH=" + wsl}, wantNoGit},
		// TASK-332 built-in tiers: per-user Git via %LOCALAPPDATA% and
		// %ProgramFiles(x86)% expanded from the run's own environment.
		{"per-user git builtin", []string{"PATH=" + wsl, "LOCALAPPDATA=" + root}, "PATH=" + perUser + ";" + wsl},
		{"programfiles x86 builtin", []string{"PATH=" + wsl, "ProgramFiles(x86)=" + filepath.Join(root, "GitX86")}, "PATH=" + x86Git + ";" + wsl},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.env[0]
			if got := withPOSIXShell(tc.env, nil)[0]; got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.env[0] != before {
				t.Fatal("the caller's slice was changed")
			}
		})
	}
}

// TestWithPOSIXShellConfigBeatsPATH pins review pin 3: a config-list sh
// goes first on the child's PATH even when PATH already holds an sh.
func TestWithPOSIXShellConfigBeatsPATH(t *testing.T) {
	root := t.TempDir()
	cfgBin := touch(t, root, "cfg", "sh.exe")
	pathBin := touch(t, root, "onpath", "sh.exe")
	env := []string{"PATH=" + pathBin}
	got := withPOSIXShell(env, map[string][]string{"sh": {cfgBin}})
	if want := "PATH=" + cfgBin + ";" + pathBin; got[0] != want {
		t.Fatalf("config sh: got %q, want %q", got[0], want)
	}
	// A stale config entry never shadows a working PATH sh.
	got = withPOSIXShell(env, map[string][]string{"sh": {filepath.Join(root, "gone")}})
	if want := "PATH=" + pathBin; got[0] != want {
		t.Fatalf("stale config entry: got %q, want unchanged %q", got[0], want)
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
