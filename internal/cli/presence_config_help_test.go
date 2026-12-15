// Presence tests for TASK-336: every defined subcommand and current flag
// appears in help output, `away config --list`/`-l` lists all keys and
// values, and conflicting invocations exit 2. Layout/columns are not
// asserted (too brittle).
package cli

import (
	"strings"
	"testing"
)

func TestPresenceSubcommandsInHelp(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, out, errw := logsCall(t, state, "-hhh")
	if code != ExitOK {
		t.Fatalf("-hhh: exit %d stderr %q", code, errw)
	}
	for _, sub := range subcommandOrder {
		if sub == "help" || sub == "__complete" {
			continue
		}
		if !strings.Contains(out, "away "+sub) {
			t.Errorf("-hhh missing subcommand %q", sub)
		}
	}
}

func TestPresenceFlagsInHelp(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, out, errw := logsCall(t, state, "-hhh")
	if code != ExitOK {
		t.Fatalf("-hhh: exit %d stderr %q", code, errw)
	}
	combined := out
	for _, cmd := range []string{"logs", "remove", "completion", "config", "add", "prune", "list", "run", "cancel", "targets", "reschedule"} {
		c, o, _ := logsCall(t, state, cmd, "--help")
		if c == ExitOK {
			combined += "\n" + o
		}
	}
	flags := []string{
		"--timeout", "--ui", "--older-than", "--dry-run",
		"-v", "--verbose", "--json", "--logs",
		"-l", "--list", "-v", "--verbose", "-r", "--reverse", "--prune", "--keep",
		"--wait", "-i", "-t", "--vars",
		"--rejected", "--cancelled", "--active", "--running", "--scheduled", "--all",
		"-y", "--list",
	}
	for _, f := range flags {
		if !strings.Contains(combined, f) {
			t.Errorf("help missing flag %q", f)
		}
	}
}

func TestPresenceConfigList(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, form := range [][]string{{"--list"}, {"-l"}} {
		code, out, errw := configCall(t, state, form...)
		if code != ExitOK {
			t.Fatalf("config %v: exit %d stderr %q", form, code, errw)
		}
		for _, key := range configKeys {
			if !strings.Contains(out, key) {
				t.Errorf("config %v missing key %q", form, key)
			}
		}
		for _, want := range []string{"true", "false", "15"} {
			if !strings.Contains(out, want) {
				t.Errorf("config %v missing value %q", form, want)
			}
		}
	}
}

func TestPresenceConfigListConflicts(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	cases := [][]string{
		{"--list", "get", "tools.sh"},
		{"get", "tools.sh", "--list"},
		{"--list", "extra"},
		{"-l", "set", "tools.sh", "x"},
	}
	for _, args := range cases {
		code, _, _ := configCall(t, state, args...)
		if code != ExitUsage {
			t.Errorf("config %v: exit %d, want %d", args, code, ExitUsage)
		}
	}
}

func TestPresenceConfigCompletionCandidates(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	_, out, _ := logsCall(t, state, "__complete", "config", "")
	for _, want := range []string{"--list", "-l", "get", "set"} {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if line == want {
				found = true
			}
		}
		if !found {
			t.Errorf("__complete config missing %q", want)
		}
	}
	for _, key := range configKeys {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if line == key {
				found = true
			}
		}
		if !found {
			t.Errorf("__complete config missing key %q", key)
		}
	}
}
