package cli

import (
	"bytes"
	"strings"
	"testing"
)

// TestHelpSynonyms pins the owner request: -h, --help and the help
// subcommand print byte-identical help and exit 0. The content of
// each level is TestHelpLevels.
func TestHelpSynonyms(t *testing.T) {
	t.Parallel()
	var outs [3]string
	for i, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		var out, errw bytes.Buffer
		cfg := Config{Args: args, Stdout: &out, Stderr: &errw, StateDir: t.TempDir()}
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("Main(%v) = %d, want 0 (stderr: %s)", args, got, errw.String())
		}
		outs[i] = out.String()
		if errw.String() != "" {
			t.Fatalf("Main(%v) wrote to stderr: %q", args, errw.String())
		}
	}
	if outs[0] != outs[1] || outs[1] != outs[2] {
		t.Fatalf("help outputs differ: %q vs %q vs %q", outs[0], outs[1], outs[2])
	}
}

// TestHelpLevels (D53): every spelling of a level prints the same text,
// each level shows what it should and nothing from the next, no section
// repeats, and the bare-bones level stays on one small screen.
func TestHelpLevels(t *testing.T) {
	t.Parallel()
	levels := []struct {
		forms        [][]string
		want, absent []string
	}{
		{
			forms: [][]string{{"-h"}, {"--help"}, {"help"}, {"--hel"}},
			want: []string{"Scheduling jobs:", "Checking state:", "Controlling runs:",
				"away add", "away list", "away run", "-hh, -hhh"},
			absent: []string{"Task Scheduler:", "Resume contract:", "Shell completion:",
				"Options:", "Exit codes:", "away prune", "home folder"},
		},
		{
			forms: [][]string{{"-hh"}, {"-h", "-h"}, {"-hv"}, {"-h", "-v"},
				{"--help", "--verbose"}, {"help", "-v"}, {"help", "-h"}, {"--hel", "-v"}},
			want: []string{"Scheduling jobs:", "Checking state:", "Controlling runs:",
				"Task Scheduler:", "Resume contract:", "Options:", "away prune"},
			absent: []string{"Shell completion:", "Exit codes:", "home folder"},
		},
		{
			forms: [][]string{{"-hhh"}, {"-hvv"}, {"-h", "-vv"}, {"-h", "-v", "-v"},
				{"help", "-vv"}, {"-hhhh"}, {"-h", "-vvv"}},
			want: []string{"Scheduling jobs:", "Checking state:", "Controlling runs:",
				"Task Scheduler:", "Resume contract:", "Shell completion:", "Options:",
				"Exit codes:", "home folder"},
		},
	}
	var full string
	for i, l := range levels {
		var first string
		for j, form := range l.forms {
			code, out, errw := runMainArgs(t, form)
			if code != ExitOK || errw != "" {
				t.Fatalf("%v: exit %d, stderr %q", form, code, errw)
			}
			if j == 0 {
				first = out
			} else if out != first {
				t.Errorf("%v differs from %v:\n%s", form, l.forms[0], out)
			}
		}
		for _, w := range l.want {
			if strings.Count(first, w) < 1 || (strings.HasSuffix(w, ":") && strings.Count(first, w) > 1) {
				t.Errorf("level %d: %q missing or repeated:\n%s", i+1, w, first)
			}
		}
		for _, w := range l.absent {
			if strings.Contains(first, w) {
				t.Errorf("level %d must not show %q", i+1, w)
			}
		}
		if n := strings.Count(first, "\n"); i == 0 && n > 24 {
			t.Errorf("the bare-bones help has %d lines, want at most 24", n)
		}
		full = first
	}
	for _, sub := range subcommandOrder {
		if sub != "help" && !strings.Contains(full, "away "+sub) {
			t.Errorf("-hhh does not mention subcommand %q", sub)
		}
	}
}

// TestHelpSection (D53): a section name with a help flag prints only that
// section, one level deeper than the main help; without a help flag the
// name is still a make target.
func TestHelpSection(t *testing.T) {
	t.Parallel()
	for _, l := range []struct {
		forms [][]string
		full  bool
	}{
		{[][]string{{"schedule", "-h"}, {"schedule", "--help"}, {"help", "schedule"}, {"-h", "schedule"}, {"sched", "-h"}}, false},
		{[][]string{{"schedule", "-hh"}, {"schedule", "-h", "-v"}, {"help", "schedule", "-h"}, {"-h", "schedule", "-h"}, {"schedule", "-hhh"}}, true},
	} {
		for _, form := range l.forms {
			code, out, errw := runMainArgs(t, form)
			if code != ExitOK || errw != "" {
				t.Fatalf("%v: exit %d, stderr %q", form, code, errw)
			}
			if !strings.Contains(out, "away prune") || strings.Contains(out, "Checking state") {
				t.Errorf("%v must print the schedule section only:\n%s", form, out)
			}
			if got := strings.Contains(out, "default 30 days"); got != l.full {
				t.Errorf("%v: full documentation shown = %v, want %v", form, got, l.full)
			}
		}
	}
	for _, s := range helpSections {
		if _, out, _ := runMainArgs(t, []string{"help", s.name}); strings.Contains(out, "no more help") {
			t.Errorf("section %q is not reachable: %q", s.name, out)
		}
	}
	code, out, errw := runMainArgs(t, []string{"schedule"})
	if code != ExitUsage || !strings.Contains(errw, "unknown command") {
		t.Errorf("bare schedule must be an unknown command (no implicit add): exit %d, stdout %q, stderr %q", code, out, errw)
	}
}

// TestCommandHelpStackedFlags (D53): stacked help flags work on a
// subcommand, and -v alone stays the command's own flag.
func TestCommandHelpStackedFlags(t *testing.T) {
	t.Parallel()
	for _, form := range [][]string{{"completion", "--help"}, {"completion", "-hh"}, {"help", "completion", "-v"}} {
		code, out, _ := runMainArgs(t, form)
		if code != ExitOK || !strings.Contains(out, "Profiles are never edited") {
			t.Errorf("%v: exit %d, stdout %q", form, code, out)
		}
	}
	if _, out, _ := runMainArgs(t, []string{"list", "-v"}); strings.Contains(out, "Checking state:") {
		t.Errorf("list -v printed help: %q", out)
	}
}

// TestHelpEdgeForms pins the TASK-328 review minors (spec section 3):
// --hel prefixes count in every position, a leading -v stacks when a
// later -h asks, a second `help` word counts, and flag-like names or a
// stray `--` in a help invocation are usage errors / terminators, never
// swallowed or named as commands.
func TestHelpEdgeForms(t *testing.T) {
	t.Parallel()
	same := func(a, b []string) {
		t.Helper()
		ca, oa, ea := runMainArgs(t, a)
		cb, ob, eb := runMainArgs(t, b)
		if ca != ExitOK || cb != ExitOK || ea != "" || eb != "" || oa != ob {
			t.Errorf("%v (%d, %q) != %v (%d, %q)", a, ca, ea, b, cb, eb)
		}
	}
	// Minor 1: --hel (and --verb) work after a section, a command and
	// inside a help invocation, exactly like the full spellings.
	same([]string{"schedule", "--hel"}, []string{"schedule", "-h"})
	same([]string{"contract", "--hel"}, []string{"contract", "-h"})
	same([]string{"list", "--hel"}, []string{"list", "-h"})
	same([]string{"help", "--hel"}, []string{"help", "-h"})
	same([]string{"-h", "--hel"}, []string{"-hh"})
	same([]string{"-h", "--verb"}, []string{"-hh"})
	// Minor 2: a leading -v/--verbose stacks when a later -h asks; -v
	// alone still prints the version.
	same([]string{"-v", "-h"}, []string{"-hh"})
	same([]string{"--verbose", "-h"}, []string{"-hh"})
	same([]string{"-vv", "-h"}, []string{"-hhh"})
	if code, out, _ := runMainArgs(t, []string{"-v"}); code != ExitOK || !strings.HasPrefix(out, "away v") {
		t.Errorf("-v alone: exit %d, stdout %q; want the version line", code, out)
	}
	// Minor 3: a second `help` word counts one more level.
	same([]string{"help", "help"}, []string{"-hh"})
	same([]string{"help", "help", "schedule"}, []string{"schedule", "-hh"})
	same([]string{"-h", "help", "schedule"}, []string{"schedule", "-hh"})
	// Minor 4: unknown flags in a help invocation exit 2 naming the
	// flag and print no help; `--` terminates flag parsing.
	for _, form := range [][]string{{"-h", "--wat"}, {"-h", "-V"}, {"-h", "--ver"}} {
		code, out, errw := runMainArgs(t, form)
		offender := form[1]
		if code != ExitUsage || out != "" || !strings.Contains(errw, offender) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 naming %s", form, code, out, errw, offender)
		}
	}
	same([]string{"-h", "--", "schedule"}, []string{"-h", "schedule"})
	same([]string{"-h", "--"}, []string{"-h"})
	if code, out, errw := runMainArgs(t, []string{"list", "--", "-h"}); code != ExitUsage || strings.Contains(out, "Checking state:") || !strings.Contains(errw, `"-h"`) {
		t.Errorf("list -- -h: exit %d, stdout %q, stderr %q; want exit 2 naming the positional", code, out, errw)
	}
	// Pinned: on a subcommand the help flag wins and the command's
	// other flags are not parsed.
	same([]string{"list", "-h", "--wat"}, []string{"list", "-h"})
}

// TestVersionFlags pins -V/--version printing the `away <version>` line.
func TestVersionFlags(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-V"}, {"--version"}} {
		var out, errw bytes.Buffer
		cfg := Config{Args: args, Stdout: &out, Stderr: &errw, Version: "v9.9.9-test"}
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("Main(%v) = %d, want 0", args, got)
		}
		if out.String() != "away v9.9.9-test\n" {
			t.Fatalf("Main(%v) stdout = %q, want the version line", args, out.String())
		}
	}
}

// TestVersionFallback pins the no-ldflags fallback: an empty
// Config.Version still prints a version line.
func TestVersionFallback(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	cfg := Config{Args: []string{"--version"}, Stdout: &out}
	Main(cfg)
	if !strings.HasPrefix(out.String(), "away v") {
		t.Fatalf("fallback version line = %q", out.String())
	}
}

// TestSubcommandFlagsStillWork exercises existing flag behaviour through
// Main: cancel -i, add --timeout=1h, list --json, add VAR=value
// positionals, and the negation/`--` forms.
func TestSubcommandFlagsStillWork(t *testing.T) {
	t.Parallel()
	t.Run("cancel -i via Main (non-TTY exits 3)", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"cancel", "-i"}, StateDir: t.TempDir(),
			Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("cancel -i with no cancellable jobs = %d, want 0 (stderr: %s)", got, errw.String())
		}
		if !strings.Contains(out.String(), "no cancellable jobs") {
			t.Fatalf("stdout = %q", out.String())
		}
	})
	t.Run("add --timeout=1h parses", func(t *testing.T) {
		a, err := parseAddArgs([]string{"--timeout=1h", "all", "wet=1", "n=200"})
		if err != nil {
			t.Fatal(err)
		}
		if a.maxRun != "1h" || !a.maxRunSet || a.target != "all" ||
			a.vars["wet"] != "1" || a.vars["n"] != "200" {
			t.Fatalf("parsed %+v", a)
		}
	})
	t.Run("add --no-ui and bare-target routing", func(t *testing.T) {
		a, err := parseAddArgs([]string{"--ui", "--no-ui", "away-pic", "VAR=1"})
		if err != nil {
			t.Fatal(err)
		}
		if a.ui {
			t.Fatal("--no-ui must win")
		}
		if a.target != "away-pic" || a.vars["VAR"] != "1" {
			t.Fatalf("parsed %+v", a)
		}
	})
	t.Run("add -- terminator keeps option-like args verbatim", func(t *testing.T) {
		a, err := parseAddArgs([]string{"--", "all", "MSG=a=b", "--ui"})
		if err == nil {
			t.Fatal("a verbatim option-like positional must be a VAR error, not silently eaten")
		}
		a, err = parseAddArgs([]string{"--", "all", "MSG=a=b"})
		if err != nil {
			t.Fatal(err)
		}
		if a.target != "all" || a.ui || a.vars["MSG"] != "a=b" {
			t.Fatalf("parsed %+v", a)
		}
	})
	t.Run("list --json", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"list", "--json"}, StateDir: t.TempDir(),
			Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("list --json = %d (stderr: %s)", got, errw.String())
		}
		if !strings.Contains(out.String(), "[]") {
			t.Fatalf("stdout = %q, want JSON", out.String())
		}
	})
	t.Run("add --timeout via Main reaches admission", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"add", "--timeout", "1h", "nosuchtarget"}, StateDir: t.TempDir(),
			Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitRejected {
			t.Fatalf("add --timeout 1h = %d, want rejection (stderr: %s)", got, errw.String())
		}
	})
	t.Run("unknown option is a usage error naming it", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"list", "--wat"}, StateDir: t.TempDir(),
			Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitUsage {
			t.Fatalf("list --wat = %d, want %d", got, ExitUsage)
		}
		if !strings.Contains(errw.String(), "--wat") {
			t.Fatalf("stderr = %q, must name the offending option", errw.String())
		}
	})
	t.Run("cancel -i -t5s bundled value", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"cancel", "-i", "-t5s"}, StateDir: t.TempDir(),
			Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("cancel -i -t5s = %d (stderr: %s)", got, errw.String())
		}
	})
}
