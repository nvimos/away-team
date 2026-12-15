// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package makefile

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls   [][]string
	handler func(args ...string) (string, string, int, error)
}

func (f *fakeRunner) Run(_ context.Context, _, _ string, args ...string) (string, string, int, error) {
	f.calls = append(f.calls, append([]string{}, args...))
	return f.handler(args...)
}

const sampleDump = `# GNU Make 4.4.1

# Make data base, printed on Sat Dec 12 2026

# Variables

# default
CC = cc
# environment
JOBS = from-env
# makefile (from 'Makefile', line 2)
FOO = bar
# 'override' directive (from 'Makefile', line 6)
OVER = forced
# makefile
MAKEFLAGS = pq
# automatic
@F = $(notdir $@)
# default
.DEFAULT_GOAL := all
# command line
CMDLINE = yes
# makefile (from 'sub/defs.mk', line 9)
FROMINCLUDE = incval

# variable set hash-table stats:
# Load=1/1024=0%

# Pattern-specific Variable Values

# No pattern-specific variable values.
`

func TestParseDump(t *testing.T) {
	vars, err := ParseDump(sampleDump)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]VarInfo{}
	for _, v := range vars {
		byName[v.Name] = v
	}
	checks := map[string]struct {
		origin, source, value string
	}{
		"CC":            {OriginDefault, "default", "cc"},
		"JOBS":          {OriginEnvironment, "environment", "from-env"},
		"FOO":           {OriginFile, "Makefile:2", "bar"},
		"OVER":          {OriginOverride, "Makefile:6", "forced"},
		"MAKEFLAGS":     {OriginInternal, "makefile", "pq"},
		"@F":            {OriginAutomatic, "automatic", "$(notdir $@)"},
		".DEFAULT_GOAL": {OriginDefault, "default", "all"},
		"CMDLINE":       {OriginCommandLine, "command line", "yes"},
		"FROMINCLUDE":   {OriginFile, "sub/defs.mk:9", "incval"},
	}
	for name, want := range checks {
		v, ok := byName[name]
		if !ok {
			t.Errorf("missing %s", name)
			continue
		}
		if v.Origin != want.origin || v.Source != want.source || v.Value != want.value {
			t.Errorf("%s = %+v, want origin=%q source=%q value=%q", name, v, want.origin, want.source, want.value)
		}
	}
	if _, err := ParseDump("no dump here\n"); err == nil {
		t.Error("ParseDump without Variables section succeeded")
	}
	// Matchable: file/env/cmdline/override only, no dot/internal.
	d := Discovery{Vars: vars}
	got := map[string]bool{}
	for _, v := range d.MatchableVars() {
		got[v.Name] = true
	}
	want := map[string]bool{"JOBS": true, "FOO": true, "OVER": true, "CMDLINE": true, "FROMINCLUDE": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("matchable = %v, want %v", got, want)
	}
}

func writeMakefile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverArgsAndExitCodes(t *testing.T) {
	dir := t.TempDir()
	writeMakefile(t, dir, "FOO = fromfile\nREGEXONLY = x\n")
	cases := []struct {
		name       string
		code       int
		rerr       error
		stdout     string
		wantSource string
	}{
		{"exit0 dump", 0, nil, sampleDump, SourceMake},
		{"exit1 dump (-q needs rebuild)", 1, nil, sampleDump, SourceMake},
		{"exit2 falls back", 2, nil, sampleDump, SourceRegex},
		{"exit3 falls back", 3, nil, sampleDump, SourceRegex},
		{"spawn error falls back", -1, errors.New("exec: no such file"), "", SourceRegex},
		{"exit0 garbage dump falls back", 0, nil, "garbage\n", SourceRegex},
	}
	for _, c := range cases {
		fr := &fakeRunner{handler: func(args ...string) (string, string, int, error) {
			return c.stdout, "some stderr", c.code, c.rerr
		}}
		disc, err := DiscoverWithRunner(context.Background(), dir, "make", fr)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if disc.Source != c.wantSource {
			t.Errorf("%s: source = %q, want %q", c.name, disc.Source, c.wantSource)
		}
		if len(fr.calls) != 1 || !reflect.DeepEqual(fr.calls[0], []string{"-pq"}) {
			t.Errorf("%s: make args = %v, want exactly [-pq] (never bare -p)", c.name, fr.calls)
		}
		if c.wantSource == SourceRegex {
			if disc.MakeErr == nil {
				t.Errorf("%s: regex fallback without MakeErr recorded", c.name)
			}
			if _, ok := disc.Lookup("REGEXONLY"); !ok {
				t.Errorf("%s: fallback missed REGEXONLY", c.name)
			}
		} else {
			// Fallback must NOT run on the make path (D21): REGEXONLY
			// exists only in the file, not in the fake dump.
			if _, ok := disc.Lookup("REGEXONLY"); ok {
				t.Errorf("%s: make path must not merge regex candidates", c.name)
			}
			if _, ok := disc.Lookup("FOO"); !ok {
				t.Errorf("%s: make path missed FOO", c.name)
			}
		}
	}
}

func TestDiscoverBothFail(t *testing.T) {
	dir := t.TempDir() // no Makefile at all
	fr := &fakeRunner{handler: func(args ...string) (string, string, int, error) {
		return "", "No makefile found", 2, nil
	}}
	if _, err := DiscoverWithRunner(context.Background(), dir, "make", fr); err == nil {
		t.Error("Discover with make exit 2 and no Makefile succeeded")
	}
}

// rulesDump is a `make -pqRr` dump with a "# Files" section.
const rulesDump = `# Variables

FOO = bar

# Files

# Not a target:
ghost:
#  Implicit rule search has not been done.

all: build | order
#  recipe to execute (from 'Makefile', line 2):
	+touch marker
	@echo hi

sub:
#  recipe to execute (from 'Makefile', line 5):
	@$(MAKE) -s remaining script=x

remaining:
#  recipe to execute (from 'Makefile', line 7):
	@echo "Remaining Work: $(script)"

build:
#  No recipe.

# files hash-table stats:
# Load=5/1024=0%
`

func TestCheckTargetReadsRuleDatabase(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, target, stdout string
		rerr                 error
		want, wantErr        bool
	}{
		{"recipe rule", "all", rulesDump, nil, true, false},
		{"rule without recipe", "build", rulesDump, nil, true, false},
		{"not a target", "ghost", rulesDump, nil, false, false},
		{"unknown name", "nope", rulesDump, nil, false, false},
		{"no database is an error", "all", "", nil, false, true},
		{"spawn failure errors", "all", "", errors.New("no exec"), false, true},
	}
	for _, c := range cases {
		fr := &fakeRunner{handler: func(args ...string) (string, string, int, error) {
			want := []string{"-pqRr", probeTarget, "away_check=" + c.target}
			if !reflect.DeepEqual(args, want) {
				t.Errorf("args = %v, want %v", args, want)
			}
			return c.stdout, "boom", 2, c.rerr
		}}
		got, err := CheckTargetWithRunner(context.Background(), t.TempDir(), "make", c.target, fr)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%s: got (%v, %v), want (%v, err=%v)", c.name, got, err, c.want, c.wantErr)
		}
	}
	for _, bad := range []string{"", "-x", "a b"} {
		if _, err := CheckTargetWithRunner(context.Background(), t.TempDir(), "make", bad, &fakeRunner{}); err == nil {
			t.Errorf("CheckTarget bad target %q accepted", bad)
		}
	}
}

func TestScanFiles(t *testing.T) {
	dir := t.TempDir()
	writeMakefile(t, dir, strings.Join([]string{
		"# comment FOO = nope",
		"FOO = bar # trailing",
		"BAZ := qux",
		"export EXPORTED = yes",
		"override OVER = forced",
		"APPEND += tail",
		"COND ?= maybe",
		"SHELLASSIGN != echo hi",
		"define MULTILINE",
		"body",
		"endef",
		"export BAREEXPORTED",
		"all:",
		"\trecipe FAKED = nope",
		"include other.mk",
		"",
	}, "\n"))
	// Included file must NOT be scanned (documented limitation).
	if err := os.WriteFile(filepath.Join(dir, "other.mk"), []byte("INCLUDED = v\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	disc, err := ScanFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if disc.Source != SourceRegex {
		t.Errorf("source = %q", disc.Source)
	}
	for _, name := range []string{"FOO", "BAZ", "EXPORTED", "OVER", "APPEND", "COND", "SHELLASSIGN", "MULTILINE", "BAREEXPORTED"} {
		if _, ok := disc.Lookup(name); !ok {
			t.Errorf("ScanFiles missed %s (vars=%v)", name, disc.SortedNames())
		}
	}
	for _, name := range []string{"FAKED", "INCLUDED", "body", "all"} {
		if _, ok := disc.Lookup(name); ok {
			t.Errorf("ScanFiles wrongly included %s", name)
		}
	}
	// No Makefile -> error.
	if _, err := ScanFiles(t.TempDir()); err == nil {
		t.Error("ScanFiles in empty dir succeeded")
	}
}

func discoveryFixture() Discovery {
	return Discovery{Vars: []VarInfo{
		{Name: "FOO", Origin: OriginFile, Source: "Makefile:1"},
		{Name: "JOBS", Origin: OriginEnvironment, Source: "environment"},
		{Name: "OVER", Origin: OriginOverride, Source: "Makefile:2"},
	}}
}

func TestNormalizeVars(t *testing.T) {
	d := discoveryFixture()
	out, err := NormalizeVars(map[string]string{"foo": "1", "jobs": "2", "Over": "3"}, d)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"FOO": "1", "JOBS": "2", "OVER": "3"}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("NormalizeVars = %v, want %v", out, want)
	}
	// DRY stripped in any case, even when not defined, never an error.
	out, err = NormalizeVars(map[string]string{"DRY": "1", "dry": "1", "Dry": "1", "FOO": "x"}, d)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, map[string]string{"FOO": "x"}) {
		t.Errorf("DRY strip = %v", out)
	}
	// DRY-only -> empty, no error.
	out, err = NormalizeVars(map[string]string{"dry": "1"}, d)
	if err != nil || len(out) != 0 {
		t.Errorf("DRY-only = %v, %v", out, err)
	}
	// Unknown rejected with the discovered list.
	_, err = NormalizeVars(map[string]string{"NOPE": "1"}, d)
	var unk *UnknownVarError
	if !errors.As(err, &unk) {
		t.Fatalf("unknown error type = %T (%v)", err, err)
	}
	for _, name := range []string{"FOO", "JOBS", "OVER"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("unknown error missing defined %s: %v", name, err)
		}
	}
	// Empty/whitespace/'=' names rejected.
	for bad := range map[string]string{"": "1", "A B": "1", "A=B": "1"} {
		if _, err := NormalizeVars(map[string]string{bad: "1"}, d); err == nil {
			t.Errorf("NormalizeVars accepted bad name %v", bad)
		}
	}
	// Two spellings mapping to one target rejected.
	if _, err := NormalizeVars(map[string]string{"FOO": "1", "foo": "2"}, d); err == nil {
		t.Error("duplicate-spelling mapping accepted")
	}
}

func TestNormalizeVarsTwins(t *testing.T) {
	d := Discovery{Vars: []VarInfo{
		{Name: "FOO", Origin: OriginFile},
		{Name: "foo", Origin: OriginFile},
	}}
	// Exact case wins over the twin.
	out, err := NormalizeVars(map[string]string{"foo": "v"}, d)
	if err != nil || out["foo"] != "v" || len(out) != 1 {
		t.Errorf("exact twin = %v, %v", out, err)
	}
	// No exact case (Foo matches neither exactly) -> ambiguous.
	var amb *AmbiguousVarError
	if _, err := NormalizeVars(map[string]string{"Foo": "v"}, d); !errors.As(err, &amb) {
		t.Errorf("Foo twin err = %T %v, want AmbiguousVarError", err, err)
	}
}

func TestCompatibleTargetsFollowsIncludes(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("Makefile", "SHELL := bash\ninclude other.mk\n\nall: build\n\t@echo hi\n\n.PHONY: all\n%.o: %.c\n\t@cc\n\n.c.o:\n\t@cc\nbuild:\n\t@go build\nVAR := a:b\n")
	writeFile("other.mk", "include sub/ third.mk\n\ntest: build\n\t@go test\n.deep:\n\t@:\n")
	writeFile("third.mk", "deploy:\n\t@:\n")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(filepath.Join("sub", "nested.mk"), "nested:\n\t@:\n")
	got, err := CompatibleTargets(dir)
	if err != nil {
		t.Fatalf("CompatibleTargets: %v", err)
	}
	want := []string{"all", "build", "deploy", "test"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCompatibleTargetsHandlesCyclesAndMissingIncludes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Makefile", "include a.mk b.mk\n\nreal:\n\t@:\n")
	write("a.mk", "include Makefile\n\nfrom-a:\n\t@:\n")
	// b.mk does not exist: -include semantics, listing must not fail.
	got, err := CompatibleTargets(dir)
	if err != nil {
		t.Fatalf("CompatibleTargets: %v", err)
	}
	want := []string{"from-a", "real"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestCompatibleTargetsNoMakefile(t *testing.T) {
	if _, err := CompatibleTargets(t.TempDir()); err == nil {
		t.Fatal("want error without a Makefile")
	}
}

// TestRuleTargetsIgnoresNonRuleLines (TASK-340): only plain rule
// lines yield targets. The blocker came from one `$(error ... rule:
// ...)` guard line whose prose the old parser split at its colon into
// the phantom targets `agent`, `has`, `no`, `rule`.
func TestRuleTargetsIgnoresNonRuleLines(t *testing.T) {
	cases := []struct {
		line string
		want []string
	}{
		// Make function-call lines: prose with a colon is never a rule.
		{"$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)", nil},
		{"$(info a:b)", nil},
		{"$(warning x: y)", nil},
		{"$(eval X:=1)", nil},
		// Directives and conditionals.
		{"ifeq ($(strip $(cmd_$(agent))),)", nil},
		{"ifeq (a:b,c:d)", nil},
		{"ifneq (,$(filter x:y,$(V)))", nil},
		{"else", nil},
		{"endif", nil},
		{"define REC", nil},
		{"endef", nil},
		{"include sub.mk", nil},
		{"-include maybe.mk", nil},
		{"sinclude other.mk", nil},
		{"export FOO", nil},
		{"override FOO = a:b", nil},
		{"undefine FOO", nil},
		{"vpath %.c src", nil},
		// Assignments with a colon in the value.
		{"FOO = a:b", nil},
		{"BAR ?= c:d", nil},
		{"BAZ := e:f", nil},
		{"QUX ::= g:h", nil},
		{"APP += i:j", nil},
		{"SH != echo x:y", nil},
		// Target-specific variable assignment: no rule for tvar.
		{"tvar: X=1", nil},
		{"tvar2: export X=1", nil},
		// Comments and empty lines.
		{"# fake: rule", nil},
		{"", nil},
		// Recipe lines.
		{"\tfake:", nil},
		// Real rules, including shapes the old parser dropped.
		{"build: deps", []string{"build"}},
		{"a b: dep", []string{"a", "b"}},
		{"tgt:: dep", []string{"tgt"}},
		{"tgt2::", []string{"tgt2"}},
		{"sub/dir: dep", []string{"sub/dir"}},
		{"%.o: %.c", nil},
		{".PHONY: build", nil},
		{"$(VAR): dep", nil},
	}
	for _, c := range cases {
		got := ruleTargets(c.line)
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("ruleTargets(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}

// TestCompatibleTargetsSkipsMakeFunctionsAndDefine (TASK-340): the
// repo's own guard shape (`ifeq` + `$(error ... rule: ...)`), plain
// assignments with colons in values, a target-specific-only line and a
// define body with a rule-shaped line inside must yield none of their
// tokens as targets, while double-colon and path-like rules — real
// targets make accepts — are listed.
func TestCompatibleTargetsSkipsMakeFunctionsAndDefine(t *testing.T) {
	dir := t.TempDir()
	writeMakefile(t, dir, strings.Join([]string{
		"agent ?= opencode",
		"cmd_opencode = resume",
		"ifeq ($(strip $(cmd_$(agent))),)",
		"$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)",
		"endif",
		"FOO = a:b",
		"BAR ?= c:d",
		"$(info x:y)",
		"tvar: X=1",
		"define REC",
		"fake:",
		"\t@:",
		"endef",
		"",
		"real:",
		"\t@:",
		"away-resume:",
		"\t@:",
		"away-remaining:",
		"\t@:",
		"dbl::",
		"\t@:",
		"sub/dir:",
		"\t@:",
	}, "\n"))
	got, err := CompatibleTargets(dir)
	if err != nil {
		t.Fatalf("CompatibleTargets: %v", err)
	}
	want := []string{"away-remaining", "away-resume", "dbl", "real", "sub/dir"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, phantom := range []string{"agent", "has", "no", "rule", "FOO", "BAR", "tvar", "fake"} {
		for _, got := range got {
			if got == phantom {
				t.Errorf("CompatibleTargets listed phantom %q", phantom)
			}
		}
	}
}

// TestTargetKnobsBracedRefHasNoEmptyName (review S5/minor): a `${N}`
// reference must not insert an empty knob name.
func TestTargetKnobsBracedRefHasNoEmptyName(t *testing.T) {
	dir := t.TempDir()
	writeMakefile(t, dir, "N ?= 200\nbuild:\n\t@echo ${N}\n")
	got := TargetKnobs(dir, "build")
	if strings.Join(got, ",") != "N" {
		t.Fatalf("TargetKnobs = %v, want [N]", got)
	}
}

// TestTargetKnobsFollowsIncludesAndMakefileNames (review minors): the
// knobs scan walks the same files as CompatibleTargets — the whole
// Makefile set (GNUmakefile first) plus included files — and sees
// hyphenated knob names like the contract's max-runtime.
func TestTargetKnobsFollowsIncludesAndMakefileNames(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("GNUmakefile", "n ?= 7\ninclude extra.mk\n\nlocal:\n\t@echo $(n)\n")
	write("Makefile", "decoy:\n\t@:\n")
	write("extra.mk", "max-runtime ?= 45m\ndeploy:\n\t@echo $(max-runtime) $(n)\n")
	if got := TargetKnobs(dir, "deploy"); strings.Join(got, ",") != "max-runtime,n" {
		t.Errorf("TargetKnobs(deploy) = %v, want [max-runtime n]", got)
	}
	// A target from another Makefile-set file is found too.
	if got := TargetKnobs(dir, "local"); strings.Join(got, ",") != "n" {
		t.Errorf("TargetKnobs(local) = %v, want [n]", got)
	}
}

// TestTargetUsesWetDry covers the wet/dry detection contract: direct
// refs, indirection through a variable definition (the Q:/moo WET_FLAG
// pattern where wet=1 forces dry=0), prerequisite rules, and
// cycle-safety.
func TestTargetUsesWetDry(t *testing.T) {
	dir := t.TempDir()
	writeMakefile(t, dir, `dry ?= 1
ifeq ($(wet),1)
override dry := 0
endif
WET_FLAG = $(if $(filter 1,$(dry)),,--wet)
LOOP = $(LOOP)

away-pic:
	@echo $(WET_FLAG)

direct-wet:
	@if [ "$(wet)" = "1" ]; then echo run; fi

clean: clean-venv
	@echo done

clean-venv:
	@if [ "$(dry)" = "1" ]; then echo would; fi

cycle-a: cycle-b
	@echo $(LOOP)

cycle-b: cycle-a
	@echo hi

thumbs:
	@echo hi
`)
	cases := []struct {
		target string
		want   bool
	}{
		{"away-pic", true},
		{"direct-wet", true},
		{"clean", true},
		{"clean-venv", true},
		{"thumbs", false},
		{"missing", false},
		{"cycle-a", false},
	}
	for _, tc := range cases {
		if got := TargetUsesWetDry(dir, tc.target); got != tc.want {
			t.Errorf("TargetUsesWetDry(%q) = %v, want %v", tc.target, got, tc.want)
		}
	}
}

func TestShowsStatusLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, target string
		want         bool
	}{
		{"recursive make reaches the status line", "sub", true},
		{"direct line", "remaining", true},
		{"no line", "all", false},
		{"unknown target", "nope", false},
	}
	for _, tc := range cases {
		fr := &fakeRunner{handler: func(args ...string) (string, string, int, error) {
			if args[0] != "-pqRr" || args[1] != probeTarget || args[2] != "x=1" {
				t.Errorf("args = %v, want -pqRr %s x=1", args, probeTarget)
			}
			return rulesDump, "", 2, nil
		}}
		got, err := ShowsStatusLine(context.Background(), t.TempDir(), "make", tc.target, []string{"x=1"}, fr)
		if err != nil || got != tc.want {
			t.Fatalf("%s: got %v err %v, want %v", tc.name, got, err, tc.want)
		}
	}
}

// A `+` recipe line and a $(MAKE) line run even under make -n and -q;
// the add-time checks must not run them (real make, skipped without it).
func TestAddChecksDoNotRunPlusRecipes(t *testing.T) {
	makeExe, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make on PATH: %v", err)
	}
	dir := t.TempDir()
	writeMakefile(t, dir, strings.Join([]string{
		"all:",
		"\t+echo plus > marker_plus",
		"\t@echo remaining work: yes",
		"sub:",
		"\t@$(MAKE) -s remaining script=x > marker_sub",
		"remaining:",
		"\t@echo remaining work: $(script)",
		"",
	}, "\n"))
	ctx := context.Background()
	if ok, err := CheckTarget(ctx, dir, makeExe, "all"); err != nil || !ok {
		t.Fatalf("CheckTarget all = %v, %v, want true", ok, err)
	}
	if ok, err := CheckTarget(ctx, dir, makeExe, "missing"); err != nil || ok {
		t.Fatalf("CheckTarget missing = %v, %v, want false", ok, err)
	}
	for _, target := range []string{"all", "sub"} {
		if ok, err := ShowsStatusLine(ctx, dir, makeExe, target, nil, nil); err != nil || !ok {
			t.Fatalf("ShowsStatusLine %s = %v, %v, want true", target, ok, err)
		}
	}
	for _, m := range []string{"marker_plus", "marker_sub"} {
		if _, err := os.Stat(filepath.Join(dir, m)); !os.IsNotExist(err) {
			t.Errorf("%s exists: an add-time check ran a recipe (stat err %v)", m, err)
		}
	}
}
