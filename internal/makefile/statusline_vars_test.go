package makefile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const varRulesDump = `# Variables

MSG = remaining work = no
BASE = remaining work
NESTED = $(BASE) = no
UNRELATED = hello

# Files

all:
#  recipe to execute (from 'Makefile', line 2):
	@echo $(MSG)

nested:
#  recipe to execute (from 'Makefile', line 5):
	@echo $(NESTED)

none:
#  recipe to execute (from 'Makefile', line 8):
	@echo $(UNRELATED)

# files hash-table stats:
`

func TestShowsStatusLineExpandsRecipeVars(t *testing.T) {
	t.Parallel()
	cases := []struct {
		target string
		want   bool
	}{
		{"all", true},
		{"nested", true},
		{"none", false},
		{"missing", false},
	}
	for _, tc := range cases {
		fr := &fakeRunner{handler: func(args ...string) (string, string, int, error) {
			return varRulesDump, "", 2, nil
		}}
		got, err := ShowsStatusLine(context.Background(), t.TempDir(), "make", tc.target, nil, fr)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %v err %v, want %v", tc.target, got, err, tc.want)
		}
	}
}

func TestShowsStatusLineVarsRealMakeNoRecipeRun(t *testing.T) {
	makeExe, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make on PATH: %v", err)
	}
	dir := t.TempDir()
	writeMakefile(t, dir, strings.Join([]string{
		"MSG = remaining work = no",
		"work:",
		"\t+echo plus > marker_var",
		"\t@echo $(MSG)",
		"",
	}, "\n"))
	ok, err := ShowsStatusLine(context.Background(), dir, makeExe, "work", nil, nil)
	if err != nil || !ok {
		t.Fatalf("ShowsStatusLine via variable = %v, %v, want true", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker_var")); !os.IsNotExist(err) {
		t.Fatalf("marker_var exists: add-time check ran a recipe (err %v)", err)
	}
}
