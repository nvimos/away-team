package cli

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
	"away/internal/terminate"
)

func noIdentity(int) int64 { return 0 }

func psJobs(t *testing.T) (Config, map[string]job.Job) {
	t.Helper()
	at := func(m int) *time.Time { v := time.Date(2026, 12, 22, 8, m, 0, 0, time.UTC); return &v }
	jobs := []job.Job{
		{ID: "late", Dir: "/w/late", Target: "build", State: job.StateActive, RunningSince: at(5), RunPID: 200},
		{ID: "early", Dir: "/w/early", Target: "test", State: job.StateActive, RunningSince: at(1), RunPID: 100},
		{ID: "idle", Dir: "/w/idle", Target: "x", State: job.StateActive},
	}
	st := &store.Store{Dir: t.TempDir()}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	cfg := Config{StateDir: st.Dir, Alive: func(int, int64) bool { return true },
		Processes: func() ([]terminate.Process, bool) {
			return []terminate.Process{
				{PID: 100, PPID: 1, Name: "away.exe"}, {PID: 101, PPID: 100, Name: "make.exe"},
				{PID: 102, PPID: 101, Name: "ffmpeg.exe"}, {PID: 200, PPID: 1, Name: "away.exe"},
				{PID: 999, PPID: 1, Name: "other.exe"},
			}, true
		}}
	return cfg, jobsByID(jobs)
}

func TestPsListsRunningTrees(t *testing.T) {
	t.Parallel()
	cfg, _ := psJobs(t)
	code, out, errw := mainArgs(cfg, "ps")
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d, stderr %q", code, errw)
	}
	want := []string{
		"id       dir  target  pid  ppid  process",
		"early  early  test    100     1  away.exe",
		"early  early  test    101   100    make.exe",
		"early  early  test    102   101      ffmpeg.exe",
		"late    late  build   200     1  away.exe",
	}
	if got := strings.Split(strings.TrimRight(out, "\n"), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", out, strings.Join(want, "\n"))
	}
}

func TestPsKillPrintsOnlyCommands(t *testing.T) {
	t.Parallel()
	cfg, _ := psJobs(t)
	code, out, errw := mainArgs(cfg, "ps", "-k")
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d, stderr %q", code, errw)
	}
	want := ""
	for _, pid := range []int{100, 101, 102, 200} {
		want += killCommand(runtime.GOOS, pid) + "\n"
	}
	if out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if got := killCommand("windows", 7); got != "taskkill /T /F /PID 7" {
		t.Error(got)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if got := killCommand(goos, 7); got != "kill 7" {
			t.Errorf("%s: %s", goos, got)
		}
	}
}

func TestPsNothingRunningPrintsNothing(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{{"ps"}, {"ps", "-k"}} {
		code, out, errw := mainArgs(Config{StateDir: t.TempDir()}, argv...)
		if code != ExitOK || out != "" || errw != "" {
			t.Errorf("%v: exit %d, out %q, stderr %q", argv, code, out, errw)
		}
	}
	if code, _, _ := mainArgs(Config{StateDir: t.TempDir()}, "ps", "abc"); code != ExitUsage {
		t.Errorf("argument: exit %d", code)
	}
}

// away ps called from a job's own process must not offer to kill the shell
// it runs in.
func TestPsRowsLeaveOutSelfAndAncestors(t *testing.T) {
	t.Parallel()
	cfg, jobs := psJobs(t)
	procs, _ := cfg.Processes()
	procs = append(procs, terminate.Process{PID: 103, PPID: 101, Name: "away.exe"})
	var pids []int
	for _, r := range psRows(jobs, procs, true, 103, noIdentity) {
		pids = append(pids, r.pid)
	}
	if len(pids) != 2 || pids[0] != 102 || pids[1] != 200 {
		t.Errorf("pids %v, want [102 200]", pids)
	}
}

// Without a process list only the run processes show, and -k offers
// nothing: one of them could be the caller's own.
func TestPsWithoutProcessList(t *testing.T) {
	t.Parallel()
	cfg, _ := psJobs(t)
	cfg.Processes = func() ([]terminate.Process, bool) { return nil, false }
	code, out, errw := mainArgs(cfg, "ps")
	if code != ExitOK || errw == "" || strings.Count(out, "\n") != 3 || !strings.Contains(out, "100     0  -") {
		t.Errorf("ps: exit %d, out %q, stderr %q", code, out, errw)
	}
	code, out, errw = mainArgs(cfg, "ps", "-k")
	if code != ExitRejected || out != "" || errw == "" {
		t.Errorf("ps -k: exit %d, out %q, stderr %q", code, out, errw)
	}
}

// One supervisor can run several jobs: its processes show once.
func TestPsSharedRunProcessShowsOnce(t *testing.T) {
	t.Parallel()
	cfg, jobs := psJobs(t)
	late := jobs["late"]
	late.RunPID = 100
	jobs["late"] = late
	procs, _ := cfg.Processes()
	rows := psRows(jobs, procs, true, 1, noIdentity)
	if len(rows) != 3 || rows[2].id != "early" {
		t.Errorf("rows %+v", rows)
	}
}
