// Tests for command-position prefix matching (openspec:
// away-prefix-matching): cli wiring of the internal/args resolver.
package cli

import (
	"bytes"
	"strings"
	"testing"
)

func runMainArgs(t *testing.T, args []string) (int, string, string) {
	t.Helper()
	cfg := Config{Args: args, StateDir: t.TempDir(), Scheduler: stubScheduler{}}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	code := Main(cfg)
	return code, out.String(), errw.String()
}

func TestCommandPrefixRouting(t *testing.T) {
	t.Parallel()
	// Unique prefix routes: `away li` is list.
	code, out, errw := runMainArgs(t, []string{"li"})
	if code != ExitOK || out == "" {
		t.Fatalf("li: exit %d, stdout %q, stderr %q", code, out, errw)
	}
	// Case-insensitive: `away LIST` works (rule 4).
	code, out, _ = runMainArgs(t, []string{"LIST"})
	if code != ExitOK || out == "" {
		t.Fatalf("LIST: exit %d, stdout %q", code, out)
	}
	// `in` is info's unique prefix.
	code, out, _ = runMainArgs(t, []string{"in"})
	if code != ExitOK || !strings.Contains(out, "runner:") {
		t.Fatalf("in: exit %d, stdout %q", code, out)
	}
}

func TestCommandPrefixAmbiguousRefuses(t *testing.T) {
	t.Parallel()
	// `re` matches resume, reschedule and remove: refuse, exit 2, nothing runs.
	code, out, errw := runMainArgs(t, []string{"re"})
	if code != ExitUsage {
		t.Fatalf("re: exit %d, want %d (stderr %q)", code, ExitUsage, errw)
	}
	want := `away: ambiguous command "re", could be: resume, reschedule, remove`
	if errw != want+"\n" {
		t.Errorf("stderr = %q, want %q", errw, want)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
}

func TestVersionSynonymException(t *testing.T) {
	t.Parallel()
	// Rule 7: `away v` and `away -ver` resolve to the version synonyms;
	// they never fall through to add.
	for _, arg := range []string{"v", "-ver", "--vers"} {
		code, out, errw := runMainArgs(t, []string{arg})
		if code != ExitOK || !strings.HasPrefix(out, "away ") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", arg, code, out, errw)
		}
	}
	// The exact spellings are unchanged.
	code, out, _ := runMainArgs(t, []string{"-h"})
	if code != ExitOK || !strings.Contains(out, "Usage:") {
		t.Errorf("-h: exit %d, stdout %q", code, out)
	}
}

func TestHelpWithPrefix(t *testing.T) {
	t.Parallel()
	// `away help remove` prints remove's detailed help.
	code, out, _ := runMainArgs(t, []string{"help", "remove"})
	if code != ExitOK || !strings.Contains(out, "stale markers") {
		t.Fatalf("help remove: exit %d, stdout %q", code, out)
	}
	// A prefix resolves the same way: `away help rem`.
	code, out, _ = runMainArgs(t, []string{"help", "rem"})
	if code != ExitOK || !strings.Contains(out, "stale markers") {
		t.Fatalf("help rem: exit %d, stdout %q", code, out)
	}
	// A command without detailed help prints the section that lists it.
	code, out, _ = runMainArgs(t, []string{"help", "li"})
	if code != ExitOK || !strings.Contains(out, "Checking state:") || strings.Contains(out, "no more help") {
		t.Fatalf("help li: exit %d, stdout %q", code, out)
	}
	// Ambiguous prefix refuses with candidates, exit 2.
	code, _, errw := runMainArgs(t, []string{"help", "re"})
	if code != ExitUsage || !strings.Contains(errw, `ambiguous command "re"`) {
		t.Fatalf("help re: exit %d, stderr %q", code, errw)
	}
	// No match: the no-more-help line, exit 0.
	code, out, _ = runMainArgs(t, []string{"help", "zorp"})
	if code != ExitOK || !strings.Contains(out, `no more help for "zorp"`) {
		t.Fatalf("help zorp: exit %d, stdout %q", code, out)
	}
}

func TestFlagPrefixInSubcommand(t *testing.T) {
	t.Parallel()
	// list --j resolves to --json: the command runs and exits 0.
	code, _, errw := runMainArgs(t, []string{"list", "--j"})
	if code != ExitOK {
		t.Fatalf("list --j: exit %d (stderr %q)", code, errw)
	}
	// add --tim resolves to --timeout: parsing succeeds, the value
	// reaches admission, which rejects in the empty state dir folder.
	code, _, errw = runMainArgs(t, []string{"add", "--tim", "5m", "all"})
	if code != ExitRejected || !strings.Contains(errw, "rejected:") {
		t.Fatalf("add --tim: exit %d, stderr %q", code, errw)
	}
	// prune --dry resolves to --dry-run.
	code, _, errw = runMainArgs(t, []string{"prune", "--dry"})
	if code != ExitOK {
		t.Fatalf("prune --dry: exit %d (stderr %q)", code, errw)
	}
}
