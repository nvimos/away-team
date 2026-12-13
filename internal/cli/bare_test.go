// Tests for the bare `away` invocation (owner, 2026-12-13).
package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBareListsCompatibleTargets(t *testing.T) {
	dir := t.TempDir()
	mk := "SHELL := bash\nn ?= 200\ninclude extra.mk\n\nbuild:\n\t@:\n\ntest: build\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.mk"), []byte("deploy:\n\t@:\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{
		"away add . build", "away add . test", "away add . deploy",
		"make targets in this folder", "vars: n=200",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// The vars column is aligned: every one-liner line carries it.
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "away add . ") && !strings.Contains(line, "vars:") {
			t.Errorf("one-liner without vars column: %q in:\n%s", line, got)
		}
	}
	// The listed commands are one-liners: one add line per target, and
	// nothing else leaked (no usage text, no store access).
	if strings.Count(got, "away add . ") != 3 {
		t.Errorf("want exactly 3 schedule one-liners in:\n%s", got)
	}
}

func TestBareBriefHelpWithoutTargets(t *testing.T) {
	// Empty dir: no Makefile at all.
	chdir(t, t.TempDir())
	code, out, errw := runMain(Config{})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{"away add <dir> <target>", "away list [-v]", "away -h"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "away add . ") {
		t.Errorf("schedule one-liners in a dir without targets:\n%s", got)
	}
}
