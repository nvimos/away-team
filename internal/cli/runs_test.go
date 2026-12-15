package cli

import (
	"bytes"
	"testing"

	"away/internal/job"
	"away/internal/runlogs"
)

func TestFooterExit(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, text, want string }{
		{"footer", "body\n# {\"end\":\"x\",\"exit\":2}\n", "2"},
		{"no footer", "body\nstill going\n", "-"},
		{"empty", "", "-"},
		{"bad json", "# {nope\n", "-"},
	}
	for _, c := range cases {
		if got := footerExit(c.text); got != c.want {
			t.Errorf("%s: footerExit = %q, want %q", c.name, got, c.want)
		}
	}
}

// printRuns orders oldest first across jobs and prints "-" for removed jobs.
func TestPrintRunsOrderAndRemoved(t *testing.T) {
	t.Parallel()
	groups := []runlogs.JobLogs{
		{JobID: "aa", Files: []runlogs.File{{Name: "20261214T235101.642Z.log"}, {Name: "20261213T100000.000Z.log"}}},
		{JobID: "bb", Files: []runlogs.File{{Name: "20261214T000000.000Z.log"}}},
	}
	jobs := map[string]job.Job{"aa": {ID: "aa", Dir: `C:\w\proj`, Target: "build"}}
	var out bytes.Buffer
	printRuns(&out, groups, jobs, func(runlogs.File) string { return "0" })
	want := "aa  2026-12-13-1000  0  proj  build\n" +
		"bb  2026-12-14-0000  0  -  -\n" +
		"aa  2026-12-14-2351  0  proj  build\n"
	if out.String() != want {
		t.Errorf("runs output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestPrintRunsEmpty(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	printRuns(&out, nil, nil, nil)
	if out.String() != "no runs found\n" {
		t.Errorf("empty runs output = %q", out.String())
	}
}
