// Tests for `away jobs`, the synonym of `away list` (TASK-349).
package cli

import (
	"strings"
	"testing"
)

func TestJobsAliasesList(t *testing.T) {
	t.Parallel()
	st, full, _ := seedListV(t)
	writeListVLog(t, st.Dir, full.ID)
	cfg := Config{StateDir: st.Dir}
	forms := [][]string{
		{},
		{"-v"},
		{"--json"},
		{"-t"},
		{"--id", full.ID},
		{"--logs"},
		{"failed"},
		{"--wat"},
		{"bogus"},
	}
	for _, flags := range forms {
		listArgs := append([]string{"list"}, flags...)
		jobsArgs := append([]string{"jobs"}, flags...)
		lc, lo, le := runMain(cfg, listArgs...)
		jc, jo, je := runMain(cfg, jobsArgs...)
		if lc != jc || lo.String() != jo.String() || le.String() != je.String() {
			t.Errorf("%v differs from %v:\nexit %d/%d\nstdout %q/%q\nstderr %q/%q",
				jobsArgs, listArgs, jc, lc, jo.String(), lo.String(), je.String(), le.String())
		}
	}
}

func TestJobsHelpEveryLevel(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, level := range []string{"-h", "-hh", "-hhh"} {
		code, out, errw := runMain(Config{StateDir: state}, level)
		if code != ExitOK || errw.String() != "" {
			t.Fatalf("%s: exit %d stderr %q", level, code, errw.String())
		}
		if !strings.Contains(out.String(), "away jobs") {
			t.Errorf("%s help missing away jobs:\n%s", level, out.String())
		}
	}
	_, jh, _ := runMain(Config{StateDir: state}, "jobs", "--help")
	_, lh, _ := runMain(Config{StateDir: state}, "list", "--help")
	if jh.String() == "" || jh.String() != lh.String() {
		t.Errorf("jobs --help should equal list --help:\njobs:\n%s\nlist:\n%s", jh.String(), lh.String())
	}
}

func TestJobsCompletion(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, out, _ := runMain(Config{StateDir: state}, "__complete", "")
	if code != ExitOK || !strings.Contains(out.String(), "jobs\n") {
		t.Fatalf("first-word completion missing jobs:\n%s", out.String())
	}
	_, jo, _ := runMain(Config{StateDir: state}, "__complete", "jobs", "")
	_, lo, _ := runMain(Config{StateDir: state}, "__complete", "list", "")
	if jo.String() == "" || jo.String() != lo.String() {
		t.Errorf("jobs completion should match list:\njobs: %q\nlist: %q", jo.String(), lo.String())
	}
}
