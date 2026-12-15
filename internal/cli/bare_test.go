// Tests for the bare `away` invocation (owner, 2026-12-13).
package cli

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"away/internal/makefile"
)

// targetSetRunner makes target checks pass only for the named targets,
// without spawning make.
type acceptMakeRunner struct{}

func (acceptMakeRunner) Run(context.Context, string, string, ...string) (string, string, int, error) {
	return "", "", 0, nil
}

type targetSetRunner map[string]bool

func (r targetSetRunner) Run(_ context.Context, _, _ string, args ...string) (string, string, int, error) {
	if len(args) >= 2 && args[len(args)-2] == "-pn" && r[args[len(args)-1]] {
		return "", "", 0, nil
	}
	return "", "", 2, nil
}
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
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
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

// batchMakeRunner accepts any subset of its target set in one call and
// counts make invocations so the bare listing stays at one make parse.
type batchMakeRunner struct {
	calls int
	ok    map[string]bool
}

func (r *batchMakeRunner) Run(_ context.Context, _, _ string, args ...string) (string, string, int, error) {
	r.calls++
	for _, a := range args {
		if a == "-pn" {
			continue
		}
		if !r.ok[a] {
			return "", "", 2, nil
		}
	}
	return "", "", 0, nil
}

func TestBareVerifiesAllTargetsInOneMakeCall(t *testing.T) {
	dir := t.TempDir()
	mk := "build:\n\t@:\ntest: build\n\t@:\ndeploy:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	r := &batchMakeRunner{ok: map[string]bool{"build": true, "test": true, "deploy": true}}
	code, out, errw := runMain(Config{MakeRunner: r})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	if r.calls != 1 {
		t.Fatalf("make calls = %d, want 1 for 3 valid targets", r.calls)
	}
	for _, want := range []string{"away add build", "away add test", "away add deploy"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestBareBriefHelpWithoutTargets(t *testing.T) {
	// Empty dir: no Makefile at all.
	chdir(t, t.TempDir())
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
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

// TestBareNeverCreatesStore (bare-invocation review P2): a bare
// invocation is strictly read-only — even with compatible targets and
// an empty state directory, no jobs.json (or any store file) appears.
func TestBareNeverCreatesStore(t *testing.T) {
	dir := t.TempDir()
	mk := "build:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	stDir := t.TempDir()
	for _, args := range [][]string{{}, nil} {
		code, _, errw := runMain(Config{StateDir: stDir, Args: args})
		if code != ExitOK {
			t.Fatalf("bare exit = %d (stderr %s)", code, errw.String())
		}
	}
	entries, err := os.ReadDir(stDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("bare invocation created store files: %v", entries)
	}
}

// TestBareSharesAdmissionTargetCheck (bare-invocation review P2/P4):
// the bare listing and admission agree on what is compatible — every
// target the bare invocation prints passes admission's target check
// (make -pn), and a name admission rejects is never printed. The
// fixture carries the repo's own guard shape (`ifeq` +
// `$(error ... rule: ...)`, TASK-340) plus an assignment with a colon
// in its value and a target-specific-only line, so a parser that turns
// those into fake targets fails the invariant.
func TestBareSharesAdmissionTargetCheck(t *testing.T) {
	runner := targetSetRunner{"build": true}
	dir := t.TempDir()
	mk := strings.Join([]string{
		"agent ?= opencode",
		"cmd_opencode = resume",
		"ifeq ($(strip $(cmd_$(agent))),)",
		"$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)",
		"endif",
		"FOO = a:b",
		"tvar: X=1",
		"",
		"build:",
		"\t@:",
		"%.gen:",
		"\t@:",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: runner})
	if code != ExitOK {
		t.Fatalf("bare exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	targets, err := makefile.CompatibleTargets(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) == 0 {
		t.Fatalf("no compatible targets found in:\n%s", got)
	}
	for _, tgt := range targets {
		ok, err := makefile.CheckTargetWithRunner(context.Background(), dir, "", tgt, runner)
		if err != nil {
			t.Fatalf("CheckTarget(%q): %v", tgt, err)
		}
		if !ok {
			t.Errorf("bare lists %q but admission's target check rejects it", tgt)
		}
		if !strings.Contains(got, "away add "+tgt) {
			t.Errorf("bare output lacks a one-liner for %q:\n%s", tgt, got)
		}
	}
	// The pattern rule is not listed as a target, and a name no rule
	// provides is rejected by the same check admission uses.
	if strings.Contains(got, "%.gen") {
		t.Errorf("bare listed a pattern rule:\n%s", got)
	}
	if ok, err := makefile.CheckTargetWithRunner(context.Background(), dir, "", "no-such-target", runner); err != nil || ok {
		t.Errorf("CheckTarget(no-such-target) = %v, %v; want false, nil", ok, err)
	}
	// The guard line's prose tokens and the assignment/value split are
	// never printed as one-liners (TASK-340).
	for _, phantom := range []string{"agent", "has", "no", "rule", "FOO", "a", "b", "tvar"} {
		for _, line := range strings.Split(got, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 3 && fields[0] == "away" && fields[1] == "add" && fields[2] == phantom {
				t.Errorf("bare printed a phantom one-liner %q:\n%s", "away add "+phantom, got)
			}
		}
	}
	if strings.Contains(got, "?=") {
		t.Errorf("bare printed assignment syntax in the listing:\n%s", got)
	}
}

func TestBareAwayResumeCarriesTimeoutFlagTrailing(t *testing.T) {
	dir := t.TempDir()
	mk := "max-runtime ?= 45m\naway-resume:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	if !strings.Contains(got, "away add away-resume --timeout 45m") {
		t.Fatalf("one-liner lacks trailing timeout form:\n%s", got)
	}
	if strings.Contains(got, "away add --timeout 45m away-resume") {
		t.Fatalf("one-liner uses stale flag-before-target form:\n%s", got)
	}
}

func TestBareAwayResumeVarsColumnShowsContractKnobs(t *testing.T) {
	dir := t.TempDir()
	mk := "model ?= default\neffort ?= default\nmax-runtime ?= 45m\naway-resume:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	for _, want := range []string{"model=default", "effort=default", "max-runtime=45m"} {
		if !strings.Contains(got, want) {
			t.Fatalf("vars column lacks %q in:\n%s", want, got)
		}
	}
}

func TestBareTargetWithoutMaxRuntimeHasNoTimeout(t *testing.T) {
	dir := t.TempDir()
	mk := "away-resume:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	if !strings.Contains(got, "away add away-resume") {
		t.Fatalf("missing one-liner in:\n%s", got)
	}
	if strings.Contains(got, "--timeout") {
		t.Fatalf("one-liner carries --timeout without max-runtime:\n%s", got)
	}
}

func TestBareAwayResumeNonDefaultMaxRuntime(t *testing.T) {
	dir := t.TempDir()
	mk := "max-runtime ?= 90m\naway-resume:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	if !strings.Contains(got, "away add away-resume --timeout 90m") {
		t.Fatalf("one-liner lacks non-default timeout form:\n%s", got)
	}
	if !strings.Contains(got, "max-runtime=90m") {
		t.Fatalf("vars column lacks non-default max-runtime:\n%s", got)
	}
}

func TestBareAwayResumeInvalidMaxRuntimeOmitsTimeout(t *testing.T) {
	dir := t.TempDir()
	mk := "max-runtime ?= 45 m\naway-resume:\n\t@:\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o644); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	code, out, errw := runMain(Config{MakeRunner: acceptMakeRunner{}})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr %s)", code, errw.String())
	}
	got := out.String()
	if strings.Contains(got, "--timeout") {
		t.Fatalf("one-liner carries --timeout for invalid max-runtime:\n%s", got)
	}
	if !strings.Contains(got, "max-runtime=45 m") {
		t.Fatalf("vars column lacks raw max-runtime value:\n%s", got)
	}
}
