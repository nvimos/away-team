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

// formatRunRows pads id/stamp/dir and right-aligns value over all rows.
func TestFormatRunRowsAligned(t *testing.T) {
	t.Parallel()
	rows := []runRow{
		{id: "121746", stamp: "2026-12-15-0110", value: "0", base: "moo", target: "away-pic"},
		{id: "4b", stamp: "2026-12-15-0833", value: "12", base: "nvimos-away-team", target: "away-resume"},
	}
	got := formatRunRows(colorNone, rows)
	want := []string{
		"121746  2026-12-15-0110   0  moo               away-pic",
		"4b      2026-12-15-0833  12  nvimos-away-team  away-resume",
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d:\n got %q\nwant %q", i, got[i], want[i])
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
