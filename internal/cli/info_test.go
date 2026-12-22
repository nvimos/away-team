package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runlogs"
)

// infoNow is the fixed clock for info age columns.
var infoNow = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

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
	rows := perJobRows(infoGroups(), nil, func(runlogs.File) string { return "0" }, infoNow)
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
	rows := latestRows(infoGroups(), nil, func(runlogs.File) string { return "0" }, infoNow)
	var got []string
	for _, r := range rows {
		got = append(got, r.id+" "+r.stamp)
	}
	want := "aa 2026-12-14-1000,bbb 2026-12-14-1200,aa 2026-12-14-2351"
	if strings.Join(got, ",") != want {
		t.Errorf("latest rows = %s, want %s", strings.Join(got, ","), want)
	}
}

// Totals add up a job's runs; runs and jobs without a usage are left out.
func TestInfoUsageTotals(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	foot := func(use string) string { return `# {"end":"x","exit":0` + use + "}\n" }
	writeRunLog(t, state, "aa", "20261214T100000.000Z.log", foot(`,"usage":{"in":1000,"out":20,"cost":0.25}`))
	writeRunLog(t, state, "aa", "20261214T110000.000Z.log", foot(`,"usage":{"in":500,"out":5}`))
	writeRunLog(t, state, "aa", "20261214T120000.000Z.log", foot(""))
	writeRunLog(t, state, "bb", "20261214T120000.000Z.log", foot(""))
	groups, err := runlogs.List(state)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printUsageTotals(&out, groups)
	want := `
agent use per job (kept logs):
id  runs  tokens in  tokens out  cost $
aa     2       1500          25  0.2500
`
	if out.String() != want {
		t.Errorf("got:%s\nwant:%s", out.String(), want)
	}
	out.Reset()
	printUsageTotals(&out, groups[1:])
	if out.Len() != 0 {
		t.Errorf("no usage must print nothing, got %q", out.String())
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
	}, infoNow)
	var out bytes.Buffer
	printInfoRows(&out, colorNone, false, rows)
	want := "  exit  id   start            age   dir  target  vars\n" +
		"    12  aa   2026-12-14-1000  14h  proj  build   -\n" +
		"     -  bbb  2026-12-14-1200  12h     -  -       -\n" +
		"    12  aa   2026-12-14-2351   8m  proj  build   -\n"
	if out.String() != want {
		t.Errorf("rows:\n%s\nwant:\n%s", out.String(), want)
	}
	out.Reset()
	printInfoRows(&out, colorNone, false, nil)
	if out.String() != "  -\n" {
		t.Errorf("empty section = %q, want \"  -\\n\"", out.String())
	}
}

// The merged "recent runs" table ends in right-aligned bytes then path.
func TestInfoPrintRowsWithLog(t *testing.T) {
	t.Parallel()
	groups := []runlogs.JobLogs{{JobID: "aa", Files: []runlogs.File{
		{Name: "20261214T100000.000Z.log", Path: "/x/a.log", Size: 506},
		{Name: "20261214T110000.000Z.log", Path: "/x/b.log", Size: 1450 * 1024},
	}}}
	rows := latestRows(groups, nil, func(runlogs.File) string { return "0" }, infoNow)
	var out bytes.Buffer
	printInfoRows(&out, colorNone, true, rows)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if !strings.HasPrefix(lines[0], "  exit  id  start") || !strings.Contains(lines[0], "vars  bytes  path") {
		t.Errorf("header should end vars  bytes  path:\n%s", out.String())
	}
	if !strings.Contains(lines[1], "   506  /x/a.log") || !strings.Contains(lines[2], "1450k  /x/b.log") {
		t.Errorf("bytes should be right-aligned before the path:\n%s", out.String())
	}
}

// infoBytes: plain bytes below 1024 KiB, else whole KiB with k.
func TestInfoBytes(t *testing.T) {
	t.Parallel()
	for size, want := range map[int64]string{0: "0", 506: "506", 218653: "218653",
		1024*1024 - 1: "1048575", 1024 * 1024: "1024k", 1450*1024 + 500: "1450k"} {
		if got := infoBytes(size); got != want {
			t.Errorf("infoBytes(%d) = %q, want %q", size, got, want)
		}
	}
}

const (
	taskXMLEnabled  = `<Task><Triggers><X><Enabled>false</Enabled></X></Triggers><Settings><Enabled>true</Enabled></Settings></Task>`
	taskXMLAbsent   = `<Task><Settings><Hidden>false</Hidden></Settings></Task>`
	taskXMLDisabled = `<Task><Settings><Enabled>false</Enabled></Settings></Task>`
)

// parseTaskXMLState reads <Enabled> under <Settings> only.
func TestParseTaskXMLState(t *testing.T) {
	t.Parallel()
	for xml, want := range map[string]string{
		taskXMLEnabled:                   "enabled",
		taskXMLAbsent:                    "enabled",
		taskXMLDisabled:                  "disabled",
		"<\x00T\x00a\x00s\x00k\x00>\x00": "enabled",
	} {
		if got, ok := parseTaskXMLState(xml); !ok || got != want {
			t.Errorf("parseTaskXMLState(%q) = %q,%v want %q", xml, got, ok, want)
		}
	}
	if _, ok := parseTaskXMLState("garbage"); ok {
		t.Error("output without a <Task> element must be unclear")
	}
}

// quickTaskState maps schtasks results to a state or a fallback, with the
// schtasks call replaced by a stub (alone: it swaps a package variable).
func TestQuickTaskState(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	type reply struct {
		out  string
		exit int
		err  error
	}
	cases := []struct {
		name      string
		replies   map[int]reply // by call index
		wantState string
		wantOK    bool
	}{
		{"found", map[int]reply{0: {out: taskXMLEnabled}}, "enabled", true},
		{"disabled", map[int]reply{0: {out: taskXMLDisabled}}, "disabled", true},
		{"legacy name", map[int]reply{0: {exit: 1}, 1: {out: taskXMLDisabled}}, "disabled", true},
		{"legacy plain", map[int]reply{0: {exit: 1}, 1: {exit: 1}, 2: {out: taskXMLEnabled}}, "enabled", true},
		{"not found", map[int]reply{0: {exit: 1}, 1: {exit: 1}, 2: {exit: 1}}, "not registered (run: away enable)", true},
		{"other error", map[int]reply{0: {exit: 1, out: "ERROR: Access is denied."}}, "", false},
		{"cannot run", map[int]reply{0: {err: errors.New("no schtasks")}}, "", false},
		{"unparseable", map[int]reply{0: {out: "garbage"}}, "", false},
	}
	for _, c := range cases {
		calls := 0
		var names []string
		schtasksQuery = func(name string) ([]byte, int, error) {
			names = append(names, name)
			r := c.replies[calls]
			calls++
			return []byte(r.out), r.exit, r.err
		}
		state, ok := quickTaskState()
		if state != c.wantState || ok != c.wantOK {
			t.Errorf("%s: got %q,%v want %q,%v", c.name, state, ok, c.wantState, c.wantOK)
		}
		if len(names) > 0 && names[0] != `\nvimos-away-team\alice\away-tick` {
			t.Errorf("%s: first query name = %q, want the canonical full path", c.name, names[0])
		}
	}
	schtasksQuery = realSchtasksQuery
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
