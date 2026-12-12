package cli

import (
	"bytes"
	"strings"
	"testing"
)

// TestHelpSynonyms pins the owner request: -h, --help and the help
// subcommand print byte-identical help and exit 0. Content checks are
// structural only — every subcommand must appear, section headers must
// exist — so minor wording changes do not break the test.
func TestHelpSynonyms(t *testing.T) {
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
	for _, sub := range []string{"add", "list", "status", "cancel", "resume",
		"prune", "logs", "enable", "disable", "tick-all", "stop"} {
		if !strings.Contains(outs[0], " "+sub) {
			t.Fatalf("help text does not mention subcommand %q", sub)
		}
	}
	for _, section := range []string{"Scheduling jobs:", "Checking state:",
		"Controlling runs:", "Task Scheduler:", "General:", "Options:", "Exit codes:"} {
		if !strings.Contains(outs[0], section) {
			t.Fatalf("help text lacks section %q:\n%s", section, outs[0])
		}
	}
	for _, opt := range []string{"-h", "--help", "-V", "--version"} {
		if !strings.Contains(outs[0], opt) {
			t.Fatalf("help text lacks option %q", opt)
		}
	}
}

// TestVersionFlags pins -V/--version printing the `away <version>` line.
func TestVersionFlags(t *testing.T) {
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
	var out bytes.Buffer
	cfg := Config{Args: []string{"--version"}, Stdout: &out}
	Main(cfg)
	if !strings.HasPrefix(out.String(), "away v") {
		t.Fatalf("fallback version line = %q", out.String())
	}
}

// TestSubcommandFlagsStillWork exercises existing flag behaviour through
// Main: cancel -i, add --max-run=1h, list --json, add VAR=value
// positionals, and the negation/`--` forms.
func TestSubcommandFlagsStillWork(t *testing.T) {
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
	t.Run("add --max-run=1h parses", func(t *testing.T) {
		a, err := parseAddArgs([]string{"--max-run=1h", "all", "wet=1", "n=200"})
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
	t.Run("add --max-run via Main reaches admission", func(t *testing.T) {
		var out, errw bytes.Buffer
		cfg := Config{
			Args: []string{"add", "--max-run", "1h", "nosuchtarget"}, StateDir: t.TempDir(),
			Stdout: &out, Stderr: &errw,
		}
		if got := Main(cfg); got != ExitRejected {
			t.Fatalf("add --max-run 1h = %d, want rejection (stderr: %s)", got, errw.String())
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
