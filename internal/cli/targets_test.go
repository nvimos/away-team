// Tests for `away targets` (TASK-351).
package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetsListsCompatibleTargetsAndIncludes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Makefile", "include a.mk\n-include missing.mk\nsinclude b.mk\nVAR := a:b\n%.o: %.c\n\t@:\n\nreal:\n\t@:\n\n.PHONY: real\n")
	write("a.mk", "build:\n\t@:\n")
	write("b.mk", "deploy:\n\t@:\n")
	chdir(t, dir)
	code, out, errw := runMain(Config{StateDir: t.TempDir()}, "targets")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	want := "build\ndeploy\nreal\n"
	if out.String() != want {
		t.Fatalf("targets output = %q, want %q", out.String(), want)
	}
	// The old mode (bare `away`) must not list targets.
	code, bareOut, _ := runMain(Config{StateDir: t.TempDir(), Scheduler: stubScheduler{}})
	if code != ExitOK || strings.Contains(bareOut.String(), "deploy") || strings.Contains(bareOut.String(), "away add build") {
		t.Fatalf("bare away listed targets or failed: exit %d out %q", code, bareOut.String())
	}
	if !strings.Contains(bareOut.String(), "runs per job:") {
		t.Errorf("bare away is not info:\n%s", bareOut.String())
	}
}

func TestTargetsNoMakefileAndUsage(t *testing.T) {
	chdir(t, t.TempDir())
	code, out, errw := runMain(Config{StateDir: t.TempDir()}, "targets")
	if code == ExitOK || out.String() != "" || !strings.Contains(errw.String(), "no Makefile") {
		t.Fatalf("no Makefile: exit %d out %q err %q", code, out.String(), errw.String())
	}
	code, _, _ = runMain(Config{StateDir: t.TempDir()}, "targets", "extra")
	if code != ExitUsage {
		t.Fatalf("extra arg exit = %d, want %d", code, ExitUsage)
	}
	code, _, _ = runMain(Config{StateDir: t.TempDir()}, "targets", "--wat")
	if code != ExitUsage {
		t.Fatalf("unknown flag exit = %d, want %d", code, ExitUsage)
	}
}

func TestTargetsHelpEveryLevel(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, level := range []string{"-h", "-hh", "-hhh"} {
		code, out, errw := runMain(Config{StateDir: state}, level)
		if code != ExitOK || errw.String() != "" {
			t.Fatalf("%s: exit %d stderr %q", level, code, errw.String())
		}
		if !strings.Contains(out.String(), "away targets") {
			t.Errorf("%s missing away targets:\n%s", level, out.String())
		}
	}
	code, out, _ := runMain(Config{StateDir: state}, "targets", "--help")
	if code != ExitOK || !strings.Contains(out.String(), "Lists the make targets") {
		t.Errorf("targets --help:\n%s", out.String())
	}
	_, out, _ = runMain(Config{StateDir: state}, "__complete", "")
	if !strings.Contains(out.String(), "targets\n") {
		t.Errorf("first-word completion missing targets:\n%s", out.String())
	}
}
