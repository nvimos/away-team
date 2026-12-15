package cli

import (
	"strings"
	"testing"
)

// Every multi-form usage is stacked one form per line, never joined with
// " | ", and every expected form is present (presence only, TASK-369).
func TestUsageFormsStackedAndPresent(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	cases := []struct {
		args  []string
		forms []string
	}{
		{[]string{"logs", "x", "y"}, []string{
			"usage: away logs <id>", "[-N]", "[-v]", "[-r]",
			"away logs .", "away logs -l [<id>|.]", "away logs --prune --keep N",
		}},
		{[]string{"cancel"}, []string{
			"usage: away cancel <id>", "away cancel <dir> <target>", "away cancel -i [-t <duration>]",
		}},
		{[]string{"remove"}, []string{
			"usage: away remove [--id <id>]", "away remove .",
		}},
		{[]string{"config", "--list", "x"}, []string{
			"usage: away config", "away config --list|-l", "away config get <key>",
			"away config <key> [get]", "away config set <key> <value>", "away config <key> <value> set",
		}},
	}
	for _, tc := range cases {
		code, out, errw := logsCall(t, state, tc.args...)
		if code != ExitUsage || out != "" {
			t.Fatalf("%v: code %d out %q, want usage error", tc.args, code, out)
		}
		if strings.Contains(errw, " | ") {
			t.Errorf("%v: usage joins forms with a pipe:\n%s", tc.args, errw)
		}
		for _, f := range tc.forms {
			if !strings.Contains(errw, f) {
				t.Errorf("%v: missing form %q:\n%s", tc.args, f, errw)
			}
		}
		if !strings.Contains(errw, "\n       away ") {
			t.Errorf("%v: continuation lines not aligned under away:\n%s", tc.args, errw)
		}
	}
}

// The per-command help of multi-form commands stacks its usage forms too.
func TestCommandHelpUsageStacked(t *testing.T) {
	t.Parallel()
	for _, cmd := range []string{"logs", "config", "remove"} {
		h := commandHelp[cmd]
		first := strings.SplitN(h, "\n\n", 2)[0]
		if strings.Contains(first, " | ") {
			t.Errorf("%s help usage has a pipe:\n%s", cmd, first)
		}
		if !strings.HasPrefix(first, "away "+cmd) {
			t.Errorf("%s help has no usage head:\n%s", cmd, first)
		}
	}
}
