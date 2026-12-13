// Tests for the bare `away` invocation (owner, 2026-12-13).
package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestBareListsCompatibleTargets(t *testing.T) {
	dir := t.TempDir()
	mk := "SHELL := bash\nn ?= 200\ninclude extra.mk\n\nbuild:\n\t@:\n\ntest: build\n\t@echo $(n)\n"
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
		"away add build", "away add test", "away add deploy",
		"make targets in this folder",
		// vars are per-target: test references $(n), build does not.
		"away add test      vars: n=200",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// The folder is implied: one-liners carry no dir argument.
	if strings.Count(got, "away add ") != 3 {
		t.Errorf("want exactly 3 schedule one-liners in:\n%s", got)
	}
	if strings.Contains(got, "away add .") {
		t.Errorf("one-liner carries a dir argument:\n%s", got)
	}
	// The vars column appears on every one-liner line.
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "away add ") && !strings.Contains(line, "vars:") {
			t.Errorf("one-liner without vars column: %q in:\n%s", line, got)
		}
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
	for _, want := range []string{"away add <target>", "away list [-v]", "away -h"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "away add . ") {
		t.Errorf("schedule one-liners in a dir without targets:\n%s", got)
	}
}

func TestBareListsScheduledHere(t *testing.T) {
	dir := t.TempDir()
	mk := "build:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	// Seed a store with one active job in this dir and one elsewhere.
	stDir := t.TempDir()
	jobs := `[{"id":"b76578","dir":` + strconv.Quote(dir) + `,"target":"away-pic","vars":{"n":"200","wet":"1"},"max_run":0,"state":"active","created":"2026-12-13T00:00:00Z"},{"id":"491995","dir":"Q:/elsewhere","target":"x","vars":{},"max_run":0,"state":"active","created":"2026-12-13T00:00:00Z"}]`
	if err := os.WriteFile(filepath.Join(stDir, "jobs.json"), []byte(`{"schema_version":1,"jobs":`+jobs+`}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw := runMain(Config{StateDir: stDir})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{
		"already scheduled in this folder",
		"away run b76578    # away-pic n=200 wet=1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "491995") {
		t.Errorf("job from another folder leaked in:\n%s", got)
	}
}
