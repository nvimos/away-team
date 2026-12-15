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

// TestNoImplicitAdd (Project Director, 2026-12-15): a first argument that
// is not a subcommand is a usage error, never an add; `away make <x>` and
// `away gmake <x>` are no longer stripped.
func TestNoImplicitAdd(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{{"nosuchtarget"}, {"make", "list"}, {"gmake"}} {
		code, _, errw := runMainArgs(t, argv)
		if code != ExitUsage || !strings.Contains(errw, "unknown command") {
			t.Errorf("%v: exit %d, stderr %q; want an unknown-command usage error", argv, code, errw)
		}
	}
}

// TestBareIsInfo (Project Director, 2026-12-15): bare `away` prints the
// info overview.
func TestBareIsInfo(t *testing.T) {
	t.Parallel()
	code, out, errw := runMainArgs(t, nil)
	if code != ExitOK || !strings.Contains(out, "runs per job:") || !strings.Contains(out, "runner:") {
		t.Fatalf("bare away: exit %d, stdout %q, stderr %q; want the info overview", code, out, errw)
	}
}

// TestAddKeepsMakeAsTarget: `away add make X=1` keeps "make" as a
// positional of add.
func TestAddKeepsMakeAsTarget(t *testing.T) {
	t.Parallel()
	cfg := Config{Args: []string{"add", "make", "X=1"}, StateDir: t.TempDir()}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	if got := Main(cfg); got != ExitRejected {
		t.Fatalf("add make: exit %d, want %d", got, ExitRejected)
	}
	// (The folder check rejects first in this Makefile-less package dir,
	// so only the exit code is observable here; the point is that the
	// subcommand form routes to add.)
}

// TestPerCommandHelp (owner request, 2026-12-13): --help on any
// subcommand prints that command's detailed help when one exists, else
// the full help of the section that lists it; both exit 0.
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
		if !strings.Contains(out2.String(), "Checking state:") || strings.Contains(out2.String(), "no more help") {
			t.Errorf("list %s: stdout %q is not the state section", form, out2.String())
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
