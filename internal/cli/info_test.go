package cli

import (
	"bytes"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/runlogs"
)

func infoGroups() []runlogs.JobLogs {
	return []runlogs.JobLogs{
		{JobID: "aa", Files: []runlogs.File{
			{Name: "20261214T235101.642Z.log"}, {Name: "20261214T100000.000Z.log"},
			{Name: "20261213T100000.000Z.log"}, {Name: "20261212T100000.000Z.log"},
		}},
		{JobID: "bbb", Files: []runlogs.File{{Name: "20261214T120000.000Z.log"}}},
	}
}

// perJobRows keeps at most infoCount runs per job, newest first.
func TestInfoPerJobRows(t *testing.T) {
	t.Parallel()
	rows := perJobRows(infoGroups(), nil, func(runlogs.File) string { return "0" })
	if len(rows) != 4 {
		t.Fatalf("per-job rows = %d, want 3 for aa + 1 for bbb", len(rows))
	}
	if rows[0].stamp != "2026-12-14-2351" || rows[2].stamp != "2026-12-13-1000" {
		t.Errorf("aa rows should be newest first, got %s .. %s", rows[0].stamp, rows[2].stamp)
	}
}

// latestRows keeps the infoCount newest files overall, newest at the bottom.
func TestInfoLatestRows(t *testing.T) {
	t.Parallel()
	rows := latestRows(infoGroups(), nil, func(runlogs.File) string { return "0" })
	var got []string
	for _, r := range rows {
		got = append(got, r.id+" "+r.stamp)
	}
	want := "aa 2026-12-14-1000,bbb 2026-12-14-1200,aa 2026-12-14-2351"
	if strings.Join(got, ",") != want {
		t.Errorf("latest rows = %s, want %s", strings.Join(got, ","), want)
	}
}

// printInfoRows aligns columns and prints "-" for removed jobs and empty sections.
func TestInfoPrintRows(t *testing.T) {
	t.Parallel()
	jobs := map[string]job.Job{"aa": {ID: "aa", Dir: `C:\w\proj`, Target: "build"}}
	rows := latestRows(infoGroups(), jobs, func(f runlogs.File) string {
		if f.Name == "20261214T120000.000Z.log" {
			return "-"
		}
		return "12"
	})
	var out bytes.Buffer
	printInfoRows(&out, colorNone, rows)
	want := "  aa   2026-12-14-1000  12  proj  build\n" +
		"  bbb  2026-12-14-1200   -  -     -\n" +
		"  aa   2026-12-14-2351  12  proj  build\n"
	if out.String() != want {
		t.Errorf("rows:\n%s\nwant:\n%s", out.String(), want)
	}
	out.Reset()
	printInfoRows(&out, colorNone, nil)
	if out.String() != "  -\n" {
		t.Errorf("empty section = %q, want \"  -\\n\"", out.String())
	}
}

// The runner section reports an unregistered task without touching it.
func TestInfoRunnerNotRegistered(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	printInfoRunner(&out, Config{Scheduler: stubScheduler{}}, t.TempDir())
	s := out.String()
	for _, w := range []string{"not registered", "idle", "every 15m"} {
		if !strings.Contains(s, w) {
			t.Errorf("runner section missing %q:\n%s", w, s)
		}
	}
}
