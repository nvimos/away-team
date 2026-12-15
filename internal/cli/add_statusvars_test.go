package cli

import (
	"context"
	"strings"
	"testing"
)

// varsStatusDry makes the add-time status-line check see a dump whose
// recipe holds the status text in a make variable.
type varsStatusDry struct{}

func (varsStatusDry) Run(context.Context, string, string, ...string) (string, string, int, error) {
	dump := "# Variables\n\nMSG = remaining work = no\n\n# Files\n\nall:\n" +
		"#  recipe to execute (from 'Makefile', line 2):\n\t@echo $(MSG)\n\n# files hash-table stats:\n"
	return dump, "", 2, nil
}

func TestAddStatusLineInVariableNoWarning(t *testing.T) {
	st := admitFixture(t)
	writeMakefile(t)
	old := statusDryRunner
	statusDryRunner = varsStatusDry{}
	t.Cleanup(func() { statusDryRunner = old })
	code, _, errw := runMain(Config{StateDir: st.Dir}, "add", "all")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errw.String())
	}
	if strings.Contains(errw.String(), "no status line found") {
		t.Fatalf("false no-status-line warning for variable recipe: %q", errw.String())
	}
}
