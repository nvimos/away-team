// Tests for `away remove` (D40): state-flag deletion, combined flags,
// --all override, no-flag refusal, running guard, and list integration.
package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// seedRemove writes four jobs (active, rejected, cancelled, rejected) into
// a fresh store and returns the store.
func seedRemove(t *testing.T) *store.Store {
	t.Helper()
	st := &store.Store{Dir: t.TempDir()}
	for _, j := range []job.Job{
		{Dir: filepath.Join(st.Dir, "a"), Target: "all", State: job.StateActive},
		{Dir: filepath.Join(st.Dir, "b"), Target: "all", State: job.StateRejected},
		{Dir: filepath.Join(st.Dir, "c"), Target: "all", State: job.StateCancelled},
		{Dir: filepath.Join(st.Dir, "d"), Target: "build", State: job.StateRejected},
	} {
		if _, _, err := st.Add(j); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func TestRemoveByStateFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		flag    string
		state   job.State
		wantN   int
		wantSum string
	}{
		{"--rejected", job.StateRejected, 2, "removed 2 (rejected:2)"},
		{"--cancelled", job.StateCancelled, 1, "removed 1 (cancelled:1)"},
		{"--active", job.StateActive, 1, "removed 1 (active:1)"},
	} {
		st := seedRemove(t)
		code, out, errw := runMain(Config{StateDir: st.Dir}, "remove", tc.flag)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (stderr %s)", tc.flag, code, errw.String())
		}
		if !strings.Contains(out.String(), tc.wantSum) {
			t.Fatalf("%s: summary missing from %q", tc.flag, out.String())
		}
		jobs, _ := st.Load()
		for _, j := range jobs {
			if j.State == tc.state {
				t.Errorf("%s: %s record survived", tc.flag, tc.state)
			}
		}
		if got := len(jobs); got != 4-tc.wantN {
			t.Errorf("%s: %d jobs left, want %d", tc.flag, got, 4-tc.wantN)
		}
	}
}

func TestRemoveCombinedFlags(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected", "--cancelled")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "removed 3 (cancelled:1, rejected:2)") {
		t.Fatalf("combined summary: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateActive {
		t.Fatalf("survivors = %+v, want the active job", jobs)
	}
}

func TestRemoveAllOverrides(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected", "--all")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "removed 4 (") {
		t.Fatalf("--all summary: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 0 {
		t.Fatalf("--all left %d jobs", len(jobs))
	}
}

func TestRemoveNoFlagRefused(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "remove")
	if code != ExitUsage {
		t.Fatalf("no-flag exit = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(errw.String(), "--rejected") || !strings.Contains(errw.String(), "--all") {
		t.Fatalf("refusal must name the flags: %q", errw.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 4 {
		t.Fatalf("refusal deleted records: %d left", len(jobs))
	}
}

func TestRemoveRunningJobRefused(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	jobs, _ := st.Load()
	for i := range jobs {
		if jobs[i].State == job.StateActive {
			jobs[i].RunningSince = &now
			jobs[i].RunPID = 4242
		}
	}
	if err := st.Save(jobs); err != nil {
		t.Fatal(err)
	}
	// D42: only a live RunPID is refused; the aliveness probe is the
	// store's (injected here). --running with a live PID is also
	// refused — removing a live run's record is what cancel is for.
	aliveCfg := Config{StateDir: st.Dir, Alive: func(pid int, _ int64) bool { return pid == 4242 }}
	for _, argv := range [][]string{{"remove", "--active"}, {"remove", "--all"}, {"remove", "--running"}} {
		code, _, errw := runMain(aliveCfg, argv...)
		if code != ExitUsage {
			t.Fatalf("%v: exit = %d, want %d (stderr %s)", argv, code, ExitUsage, errw.String())
		}
		if !strings.Contains(errw.String(), "running") {
			t.Fatalf("%v: refusal must name the running job: %q", argv, errw.String())
		}
		// Non-running removals still work despite the live marker.
	}
	code, out, _ := runMain(aliveCfg, "remove", "--cancelled")
	if code != ExitOK || !strings.Contains(out.String(), "removed 1") {
		t.Fatalf("unrelated live marker blocked --cancelled: %d %q", code, out.String())
	}
}

// TestRemoveRunningVsScheduled (D42): --running removes active jobs
// with a dead-PID crash marker (stale after a crash), --scheduled those
// without a marker; a live-PID marker is refused (see
// TestRemoveRunningJobRefused).
func TestRemoveRunningVsScheduled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	jStale, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "stale"), Target: "all", State: job.StateActive, RunningSince: &now, RunPID: 999})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = st.Add(job.Job{Dir: filepath.Join(dir, "sched"), Target: "all", State: job.StateActive}); err != nil {
		t.Fatal(err)
	}
	// --running with a dead PID removes only the stale-marker job. The
	// probe is injected: PID 999 may well exist on a CI runner.
	dead := Config{StateDir: dir, Alive: func(int, int64) bool { return false }}
	code, out, errw := runMain(dead, "remove", "--running")
	if code != ExitOK {
		t.Fatalf("--running exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "removed 1 (active:1)") || !strings.Contains(out.String(), jStale.ID) {
		t.Fatalf("--running output: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].RunningSince != nil {
		t.Fatalf("after --running: %+v, want only the scheduled job", jobs)
	}
	// --scheduled removes the marker-less active job.
	code, out, _ = runMain(Config{StateDir: dir}, "remove", "--scheduled")
	if code != ExitOK || !strings.Contains(out.String(), "removed 1 (active:1)") {
		t.Fatalf("--scheduled: exit %d out %q", code, out.String())
	}
	if jobs, _ = st.Load(); len(jobs) != 0 {
		t.Fatalf("after --scheduled: %d jobs left", len(jobs))
	}
}

// TestRemoveActiveStillBoth (D42): --active keeps meaning both
// running and scheduled (subject to the live-run guard).
func TestRemoveActiveStillBoth(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	if _, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "stale"), Target: "all", State: job.StateActive, RunningSince: &now, RunPID: 999}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "sched"), Target: "all", State: job.StateActive}); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runMain(Config{StateDir: dir, Alive: func(int, int64) bool { return false }}, "remove", "--active")
	if code != ExitOK || !strings.Contains(out.String(), "removed 2 (active:2)") {
		t.Fatalf("--active: exit %d out %q", code, out.String())
	}
	if jobs, _ := st.Load(); len(jobs) != 0 {
		t.Fatalf("--active left %d jobs", len(jobs))
	}
}

// TestRemoveHelpMentionsSplit (D42): the remove help documents the
// running/scheduled split and the new remove flags. Since the
// per-command --help split (2026-12-13) the details live in
// `away remove --help`, not the main help.
func TestRemoveHelpMentionsSplit(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	fmt.Fprint(&out, commandHelp["remove"])
	for _, want := range []string{"--running", "--scheduled", "--id", "--stalled", "stale"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("remove help missing %q", want)
		}
	}
	var main bytes.Buffer
	printHelpLevel(&main, helpMore)
	for _, want := range []string{"away remove", "details: away remove --help"} {
		if !strings.Contains(main.String(), want) {
			t.Fatalf("main help missing %q", want)
		}
	}
}

func TestRemoveNothingMatches(t *testing.T) {
	t.Parallel()
	st := &store.Store{Dir: t.TempDir()}
	code, out, _ := runMain(Config{StateDir: st.Dir}, "remove", "--rejected")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out.String()) != "removed 0" {
		t.Fatalf("empty removal output: %q", out.String())
	}
}

func TestRemoveByID(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	target := jobs[0]
	for _, j := range jobs[1:] {
		if j.State == job.StateRejected {
			target = j
			break
		}
	}
	code, out, errw := runMain(Config{StateDir: st.Dir}, "remove", "--id", target.ID)
	if code != ExitOK {
		t.Fatalf("--id exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "removed "+target.ID) || !strings.Contains(out.String(), "removed 1") {
		t.Fatalf("--id output: %q", out.String())
	}
	left, _ := st.Load()
	if len(left) != 3 {
		t.Fatalf("--id left %d jobs, want 3", len(left))
	}
	for _, j := range left {
		if j.ID == target.ID {
			t.Fatalf("--id left target %+v", target)
		}
	}
}

func TestRemoveByIDUnknownRefused(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "remove", "--id", "zzzz")
	if code != ExitRejected {
		t.Fatalf("unknown --id exit = %d, want %d (stderr %s)", code, ExitRejected, errw.String())
	}
	if jobs, _ := st.Load(); len(jobs) != 4 {
		t.Fatalf("unknown --id deleted records: %d left", len(jobs))
	}
}

func TestRemoveIDWithStateFlagRefused(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "remove", "--id", "abc", "--all")
	if code != ExitUsage {
		t.Fatalf("--id with --all exit = %d, want %d (stderr %s)", code, ExitUsage, errw.String())
	}
	if jobs, _ := st.Load(); len(jobs) != 4 {
		t.Fatalf("combo deleted records: %d left", len(jobs))
	}
}

func TestRemoveStalledFlag(t *testing.T) {
	t.Parallel()
	st := &store.Store{Dir: t.TempDir()}
	j, _, err := st.Add(job.Job{Dir: filepath.Join(st.Dir, "stalled"), Target: "all", State: job.StateStalled})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Add(job.Job{Dir: filepath.Join(st.Dir, "active"), Target: "all", State: job.StateActive}); err != nil {
		t.Fatal(err)
	}
	code, out, errw := runMain(Config{StateDir: st.Dir}, "remove", "--stalled")
	if code != ExitOK {
		t.Fatalf("--stalled exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "removed 1 (stalled:1)") || !strings.Contains(out.String(), j.ID) {
		t.Fatalf("--stalled output: %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateActive {
		t.Fatalf("after --stalled: %+v, want only active job", jobs)
	}
}

func TestRemoveThenListDoesNotShowRemoved(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	if code, _, errw := runMain(Config{StateDir: st.Dir}, "remove", "--all"); code != ExitOK {
		t.Fatalf("remove exit = %d (stderr %s)", code, errw.String())
	}
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list")
	if code != ExitOK {
		t.Fatalf("list exit = %d", code)
	}
	if !strings.Contains(out.String(), "no jobs") {
		t.Fatalf("list after remove-all: %q", out.String())
	}
}

// TestRemoveDotRemovesFolderJobs: "." deletes every job tied to the
// current folder, across all states, leaving other folders and
// subfolders alone. Runs sequentially because it changes the working
// directory.
func TestRemoveDotRemovesFolderJobs(t *testing.T) {
	dir := t.TempDir()
	st := &store.Store{Dir: t.TempDir()}
	here := filepath.Join(dir, "here")
	sub := filepath.Join(here, "sub")
	other := filepath.Join(dir, "other")
	for _, j := range []job.Job{
		{Dir: here, Target: "all", State: job.StateActive},
		{Dir: here, Target: "build", State: job.StateRejected},
		{Dir: here, Target: "clean", State: job.StateDone},
		{Dir: sub, Target: "all", State: job.StateCancelled},
		{Dir: other, Target: "all", State: job.StateFailed},
	} {
		if err := os.MkdirAll(j.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, err := st.Add(j); err != nil {
			t.Fatal(err)
		}
	}
	chdir(t, here)

	code, out, errw := runMain(Config{StateDir: st.Dir}, "remove", ".")
	if code != ExitOK {
		t.Fatalf("remove . exit = %d (stderr %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "removed 3 (active:1, done:1, rejected:1)") {
		t.Fatalf("remove . summary: %q", out.String())
	}
	left, _ := st.Load()
	if len(left) != 2 {
		t.Fatalf("remove . left %d jobs, want 2 (subfolder + other folder): %+v", len(left), left)
	}
	for _, j := range left {
		if j.Shown() != sub && j.Shown() != other {
			t.Errorf("remove . kept a current-folder job: %+v", j)
		}
	}
	code, out, _ = runMain(Config{StateDir: st.Dir}, "remove", ".")
	if code != ExitOK || strings.TrimSpace(out.String()) != "removed 0" {
		t.Fatalf("second remove .: exit %d out %q, want removed 0", code, out.String())
	}
}

func TestRemoveDotRefusesCombosAndPaths(t *testing.T) {
	dir := t.TempDir()
	st := &store.Store{Dir: t.TempDir()}
	if _, _, err := st.Add(job.Job{Dir: dir, Target: "all", State: job.StateRejected}); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	for _, argv := range [][]string{
		{"remove", ".", "--all"},
		{"remove", ".", "--id", "x"},
		{"remove", ".", "--rejected"},
		{"remove", "./"},
		{"remove", ".", "."},
	} {
		code, _, errw := runMain(Config{StateDir: st.Dir}, argv...)
		if code != ExitUsage {
			t.Fatalf("%v: exit = %d, want %d (stderr %s)", argv, code, ExitUsage, errw.String())
		}
	}
	if jobs, _ := st.Load(); len(jobs) != 1 {
		t.Fatalf("refused remove variants deleted records: %d left", len(jobs))
	}
}

func TestRemoveDotRunningJobRefused(t *testing.T) {
	dir := t.TempDir()
	st := &store.Store{Dir: t.TempDir()}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	if _, _, err := st.Add(job.Job{Dir: dir, Target: "all", State: job.StateActive, RunningSince: &now, RunPID: 4242}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Add(job.Job{Dir: dir, Target: "other", State: job.StateRejected}); err != nil {
		t.Fatal(err)
	}
	chdir(t, dir)
	alive := Config{StateDir: st.Dir, Alive: func(pid int, _ int64) bool { return pid == 4242 }}
	code, _, errw := runMain(alive, "remove", ".")
	if code != ExitUsage {
		t.Fatalf("remove . with live run exit = %d, want %d (stderr %s)", code, ExitUsage, errw.String())
	}
	if !strings.Contains(errw.String(), "running") {
		t.Fatalf("refusal must name the running job: %q", errw.String())
	}
	if jobs, _ := st.Load(); len(jobs) != 2 {
		t.Fatalf("refused remove . deleted records: %d left", len(jobs))
	}
}
