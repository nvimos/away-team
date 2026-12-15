package cli

import (
	"bytes"
	"testing"
	"time"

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

// formatRunRows prints a header, puts exit first (bytes after age),
// right-aligns exit/bytes, age and dir, and pads with the header widths.
func TestFormatRunRowsAligned(t *testing.T) {
	t.Parallel()
	rows := []runRow{
		{id: "121746", stamp: "2026-12-15-0110", age: "16h ago", value: "0", base: "moo", target: "away-pic"},
		{id: "4b", stamp: "2026-12-15-0833", age: "9m ago", value: "12", base: "nvimos-away-team", target: "away-resume"},
	}
	cases := []struct {
		valueName string
		want      []string
	}{
		{"exit", []string{
			"exit  id      start                age  target                    dir",
			"   0  121746  2026-12-15-0110  16h ago  away-pic                  moo",
			"  12  4b      2026-12-15-0833   9m ago  away-resume  nvimos-away-team",
		}},
		{"bytes", []string{
			"id      start                age  bytes  target                    dir",
			"121746  2026-12-15-0110  16h ago      0  away-pic                  moo",
			"4b      2026-12-15-0833   9m ago     12  away-resume  nvimos-away-team",
		}},
	}
	for _, c := range cases {
		got := formatRunRows(colorNone, c.valueName, rows)
		if len(got) != len(c.want) {
			t.Fatalf("%s: %d lines, want %d: %q", c.valueName, len(got), len(c.want), got)
		}
		for i := range c.want {
			if got[i] != c.want[i] {
				t.Errorf("%s row %d:\n got %q\nwant %q", c.valueName, i, got[i], c.want[i])
			}
		}
	}
}

// Only id and target are coloured; start, age, exit and dir stay plain.
func TestFormatRunRowsColour(t *testing.T) {
	t.Parallel()
	rows := []runRow{{id: "4b", stamp: "2026-12-15-0833", age: "9m ago", value: "0", base: "proj", target: "all", dirKey: "k"}}
	got := formatRunRows(colorTruecolor, "exit", rows)
	want := "   0  " + colorizeDir(colorTruecolor, "k", "4b") + "  2026-12-15-0833  9m ago  " +
		colorizeDir(colorTruecolor, "k", "all") + "     proj"
	if got[1] != want {
		t.Errorf("coloured row:\n got %q\nwant %q", got[1], want)
	}
}

// runAge picks seconds, minutes or whole hours (also past a day).
func TestRunAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct{ name, want string }{
		{"20261215T115955.000Z.log", "5s ago"},
		{"20261215T114501.000Z.log", "14m ago"},
		{"20261215T090000.000Z.log", "3h ago"},
		{"20261213T110000.000Z.log", "49h ago"},
		{"20261215T120100.000Z.log", "0s ago"},
		{"notes.log", "-"},
	}
	for _, c := range cases {
		if got := runAge(c.name, now); got != c.want {
			t.Errorf("runAge(%s) = %q, want %q", c.name, got, c.want)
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
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	printRuns(&out, groups, jobs, func(runlogs.File) string { return "0" }, now)
	want := "exit  id  start                age  target   dir\n" +
		"   0  aa  2026-12-13-1000  38h ago  build   proj\n" +
		"   0  bb  2026-12-14-0000  24h ago  -          -\n" +
		"   0  aa  2026-12-14-2351   8m ago  build   proj\n"
	if out.String() != want {
		t.Errorf("runs output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestPrintRunsEmpty(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	printRuns(&out, nil, nil, nil, time.Time{})
	if out.String() != "no runs found\n" {
		t.Errorf("empty runs output = %q", out.String())
	}
}
