package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/runner"
)

// stubStatusDry makes the status-line check see a rule database whose
// target `all` has the one recipe line out.
type stubStatusDry struct{ out string }

func (s stubStatusDry) Run(context.Context, string, string, ...string) (string, string, int, error) {
	dump := "# Files\n\nall:\n#  recipe to execute (from 'Makefile', line 2):\n\t" +
		strings.TrimSpace(s.out) + "\n\n# files hash-table stats:\n"
	return dump, "", 2, nil
}

func useStatusDry(t *testing.T, out string) {
	t.Helper()
	old := statusDryRunner
	statusDryRunner = stubStatusDry{out: out}
	t.Cleanup(func() { statusDryRunner = old })
}

func TestParseAddArgsChecker(t *testing.T) {
	t.Parallel()
	a, err := parseAddArgs([]string{"--checker", "chk", "work", "x=1"})
	if err != nil || a.checker != "chk" || a.target != "work" || a.vars["x"] != "1" {
		t.Fatalf("parsed %+v err %v, want checker chk target work x=1", a, err)
	}
	if _, err := parseAddArgs([]string{"--checker", "", "work"}); err == nil {
		t.Fatal("empty checker accepted")
	}
}

func TestAddStoresCheckerAndWarnsWithoutStatusLine(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	useStatusDry(t, "echo hi\n")
	stubRemaining(t, func(_ context.Context, o runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Remaining: "unknown"}, nil
	})
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "--checker", "all", "all")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if !strings.Contains(errw.String(), "warning: no status line found") ||
		!strings.Contains(errw.String(), `its checker "all"`) {
		t.Fatalf("stderr lacks the status-line warning naming both targets: %q", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].Checker != "all" || jobs[0].State != "active" {
		t.Fatalf("store = %+v, want one active job with checker all", jobs)
	}
	data, err := os.ReadFile(filepath.Join(st.Dir, "away.log"))
	if err != nil || !strings.Contains(string(data), "add_no_status_line") {
		t.Fatalf("away.log lacks add_no_status_line (err %v): %q", err, data)
	}
}

func TestAddNoWarningWhenDryRunShowsLineOrCheckerAnswers(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	useStatusDry(t, "echo \"remaining work = no\"\n")
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK || strings.Contains(errw.String(), "status line") {
		t.Fatalf("recipe shows the line: exit %d stderr %q", code, errw.String())
	}
	useStatusDry(t, "echo hi\n")
	stubRemaining(t, func(_ context.Context, o runner.Options) (runner.RunResult, error) {
		return runner.RunResult{Remaining: "yes"}, nil
	})
	code, _, errw = runMain(Config{StateDir: st.Dir}, "add", "--checker", "all", "all", "v=1")
	if code != ExitOK || strings.Contains(errw.String(), "status line") {
		t.Fatalf("checker answered: exit %d stderr %q", code, errw.String())
	}
}
