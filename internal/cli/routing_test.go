package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRoutingSubcommands(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args []string
		want int // exit code
	}{
		{"empty: brief help or target listing, exit 0", nil, ExitOK},
		{"list routed", []string{"list"}, ExitOK},
		{"status routed", []string{"status"}, ExitOK},
		{"prune dry-run routed", []string{"prune", "--dry-run"}, ExitOK},
		{"enable wired", []string{"enable"}, ExitOK},
		{"disable wired", []string{"disable"}, ExitOK},
		{"cancel usage", []string{"cancel"}, ExitUsage},
		{"resume usage", []string{"resume"}, ExitUsage},
		{"logs usage", []string{"logs"}, ExitUsage},
		{"terminate routed, nothing running", []string{"terminate"}, ExitOK},
		{"stop without id usage", []string{"stop"}, ExitUsage},
		{"terminate with id usage", []string{"terminate", "abc123"}, ExitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{Args: tc.args, StateDir: t.TempDir(), Scheduler: stubScheduler{}}
			var out, errw bytes.Buffer
			cfg.Stdout, cfg.Stderr = &out, &errw
			if got := Main(cfg); got != tc.want {
				t.Fatalf("Main(%v) = %d, want %d (stderr: %s)", tc.args, got, tc.want, errw.String())
			}
		})
	}
}

func TestStopUsageErrors(t *testing.T) {
	t.Parallel()
	// TASK-317: stop without an id and terminate with one are usage
	// errors (exit 2); the implemented stop prints its usage.
	for _, args := range [][]string{{"stop"}, {"stop", "a", "b"}, {"terminate", "abc123"}} {
		var out, errw bytes.Buffer
		cfg := Config{Args: args, Stdout: &out, Stderr: &errw, StateDir: t.TempDir()}
		if got := Main(cfg); got != ExitUsage {
			t.Fatalf("%v: exit %d, want %d (stderr: %s)", args, got, ExitUsage, errw.String())
		}
		if !strings.Contains(errw.String(), "usage:") {
			t.Fatalf("%v: stderr %q lacks a usage line", args, errw.String())
		}
		if out.String() != "" {
			t.Fatalf("%v: wrote to stdout: %q", args, out.String())
		}
	}
}

func TestParseAddArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		args      []string
		wantNil   bool
		target    string
		vars      map[string]string
		ui        bool
		maxRun    string
		maxRunSet bool
	}{
		{name: "bare target", args: []string{"all"}, target: "all"},
		{name: "target and vars", args: []string{"all", "JOBS=2", "mode=fast"}, target: "all",
			vars: map[string]string{"JOBS": "2", "mode": "fast"}},
		{name: "flags before target", args: []string{"--ui", "--timeout", "20m", "all"}, target: "all", ui: true, maxRun: "20m", maxRunSet: true},
		{name: "timeout= form", args: []string{"--timeout=0", "all"}, target: "all", maxRun: "0", maxRunSet: true},
		{name: "timeout= empty is set", args: []string{"--timeout=", "all"}, target: "all", maxRun: "", maxRunSet: true},
		{name: "timeout empty arg is set", args: []string{"--timeout", "", "all"}, target: "all", maxRun: "", maxRunSet: true},
		{name: "flag after target is recognized", args: []string{"all", "--ui"}, target: "all", ui: true},
		{name: "var without = is usage", args: []string{"all", "JOBS"}, wantNil: true},
		{name: "no target", args: []string{"--ui"}, wantNil: true},
		{name: "dangling --timeout", args: []string{"--timeout"}, wantNil: true},
		{name: "unknown flag", args: []string{"--wat", "all"}, wantNil: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := parseAddArgs(tc.args)
			if tc.wantNil {
				if a != nil {
					t.Fatalf("parseAddArgs(%v) = %+v, want nil", tc.args, a)
				}
				return
			}
			if a == nil {
				t.Fatalf("parseAddArgs(%v) = nil", tc.args)
			}
			if a.target != tc.target || a.ui != tc.ui || a.maxRun != tc.maxRun || a.maxRunSet != tc.maxRunSet {
				t.Fatalf("got %+v, want target=%q ui=%v maxRun=%q maxRunSet=%v", a, tc.target, tc.ui, tc.maxRun, tc.maxRunSet)
			}
			if len(a.vars) != len(tc.vars) {
				t.Fatalf("vars = %v, want %v", a.vars, tc.vars)
			}
			for k, v := range tc.vars {
				if a.vars[k] != v {
					t.Fatalf("vars[%q] = %q, want %q", k, a.vars[k], v)
				}
			}
		})
	}
}

// TestBareTargetIsAdd checks the section 3 rule: a first argument that is
// not a subcommand is treated as `away add` (observable through the usage
// path: a nonexistent target yields the rejection, not the subcommand set).
func TestBareTargetIsAdd(t *testing.T) {
	t.Parallel()
	cfg := Config{Args: []string{"nosuchtarget"}, StateDir: t.TempDir()}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	// Without a Makefile in the cwd, admission must reject with the folder
	// reason — proving the args reached the add path.
	if got := Main(cfg); got != ExitRejected {
		t.Fatalf("exit = %d, want %d", got, ExitRejected)
	}
	if !strings.Contains(errw.String(), "rejected:") {
		t.Fatalf("stderr = %q, want an add rejection", errw.String())
	}
}

// TestMakePrefixStripped (owner request, 2026-12-13): `away make <target>`
// and `away gmake <target>` drop the leading make program name and route
// the rest as if typed directly. Observable via the add rejection path:
// without the strip, "make" itself would be taken as the target name.
func TestMakePrefixStripped(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"make", "gmake"} {
		// Version line passes through the strip.
		cfg := Config{Args: []string{prefix, "-V"}, StateDir: t.TempDir()}
		var out, errw bytes.Buffer
		cfg.Stdout, cfg.Stderr = &out, &errw
		if got := Main(cfg); got != ExitOK || !strings.Contains(out.String(), "away") {
			t.Fatalf("%s -V: exit %d, stdout %q; want the version line", prefix, got, out.String())
		}
		// The strip reaches subcommand routing: `away make list` is the
		// list command, not an add of a target named "list".
		cfg = Config{Args: []string{prefix, "list"}, StateDir: t.TempDir(), Scheduler: stubScheduler{}}
		out, errw = bytes.Buffer{}, bytes.Buffer{}
		cfg.Stdout, cfg.Stderr = &out, &errw
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("%s list: exit %d, want %d (stderr: %s)", prefix, got, ExitOK, errw.String())
		}
		if out.String() == "" {
			t.Fatalf("%s list: empty stdout, want list output", prefix)
		}
		// Bare `away make` falls through to the bare invocation (brief
		// help here, since the temp cwd has no Makefile).
		cfg = Config{Args: []string{prefix}, StateDir: t.TempDir()}
		out, errw = bytes.Buffer{}, bytes.Buffer{}
		cfg.Stdout, cfg.Stderr = &out, &errw
		if got := Main(cfg); got != ExitOK {
			t.Fatalf("%s alone: exit %d, want %d (stderr: %s)", prefix, got, ExitOK, errw.String())
		}
	}
	// `away add make foo` must keep "make" as a positional: the subcommand
	// form is untouched by the strip.
	cfg := Config{Args: []string{"add", "make", "X=1"}, StateDir: t.TempDir()}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	if got := Main(cfg); got != ExitRejected {
		t.Fatalf("add make: exit %d, want %d", got, ExitRejected)
	}
	// (The folder check rejects first in this Makefile-less package dir,
	// so only the exit code is observable here; the point is that the
	// subcommand form routes to add, untouched by the strip.)
}

// TestPerCommandHelp (owner request, 2026-12-13): --help on any
// subcommand prints that command's detailed help when one exists, else
// the "no more help" line; both exit 0.
func TestPerCommandHelp(t *testing.T) {
	t.Parallel()
	cfg := Config{Args: []string{"remove", "--help"}, StateDir: t.TempDir()}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("remove --help: exit %d, want %d", got, ExitOK)
	}
	for _, want := range []string{"away remove [", "--running", "stale markers"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("remove --help missing %q in:\n%s", want, out.String())
		}
	}
	for _, form := range []string{"-h", "--help"} {
		cfg2 := Config{Args: []string{"list", form}, StateDir: t.TempDir()}
		var out2, errw2 bytes.Buffer
		cfg2.Stdout, cfg2.Stderr = &out2, &errw2
		if got := Main(cfg2); got != ExitOK {
			t.Fatalf("list %s: exit %d, want %d", form, got, ExitOK)
		}
		if !strings.Contains(out2.String(), `no more help for "list"`) {
			t.Errorf("list %s: stdout %q lacks the no-more-help line", form, out2.String())
		}
	}
	// The main help keeps remove to a single line pointing at the
	// per-command help.
	cfg3 := Config{Args: []string{"-hh"}, StateDir: t.TempDir()}
	var out3, errw3 bytes.Buffer
	cfg3.Stdout, cfg3.Stderr = &out3, &errw3
	Main(cfg3)
	for _, line := range strings.Split(out3.String(), "\n") {
		if strings.Contains(line, "away remove") && !strings.Contains(line, "--help)") {
			t.Errorf("remove section too long for the main help: %q", line)
		}
	}
}
