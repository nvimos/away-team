package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// seedJobs writes three jobs directly into a fresh store: an active job in
// dirA, a failed one, and a cancelled (terminal) one.
func seedJobs(t *testing.T) (*store.Store, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	for _, name := range []string{"a", "b", "c"} { // a job is added for a folder that exists
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	jA, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "a"), Target: "all", State: job.StateActive})
	if err != nil {
		t.Fatal(err)
	}
	jF, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "b"), Target: "all", State: job.StateFailed})
	if err != nil {
		t.Fatal(err)
	}
	jC, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "c"), Target: "all", State: job.StateCancelled})
	if err != nil {
		t.Fatal(err)
	}
	return st, jA.ID, jF.ID, jC.ID
}

func TestCancelByID(t *testing.T) {
	t.Parallel()
	st, idActive, _, _ := seedJobs(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "cancel", idActive)
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "cancelled "+idActive) {
		t.Fatalf("out = %q", out.String())
	}
	jobs, _ := st.Load()
	for _, j := range jobs {
		if j.ID == idActive {
			if j.State != job.StateCancelled || j.KilledBy != "cancel" || j.Finished == nil {
				t.Fatalf("cancelled record = %+v", j)
			}
		}
	}
}

func TestCancelByIDPrefix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	j, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "a"), Target: "all", State: job.StateActive})
	if err != nil {
		t.Fatal(err)
	}
	code, _, errw := runMain(Config{StateDir: st.Dir}, "cancel", j.ID[:1])
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	for _, jj := range jobs {
		if jj.ID == j.ID && jj.State != job.StateCancelled {
			t.Fatalf("prefix cancel did not land: %+v", jj)
		}
	}
}

func TestCancelUnknownID(t *testing.T) {
	t.Parallel()
	st, _, _, _ := seedJobs(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "cancel", "ffffff")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
}

func TestCancelTerminalJobIsRejected(t *testing.T) {
	t.Parallel()
	st, _, _, idC := seedJobs(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "cancel", idC)
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "already cancelled") {
		t.Fatalf("stderr = %q", errw.String())
	}
}

func TestCancelByDirTarget(t *testing.T) {
	st, idActive, _, _ := seedJobs(t)
	dir := filepath.Join(st.Dir, "..", filepath.Base(st.Dir)) // any dir; use the stored one
	jobs, _ := st.Load()
	var storedDir string
	for _, j := range jobs {
		if j.ID == idActive {
			storedDir = j.Dir
		}
	}
	_ = dir
	// Relative form resolves against the cwd; chdir to the parent so a
	// relative path lands on the job dir.
	chdir(t, filepath.Dir(storedDir))
	base := filepath.Base(storedDir)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "cancel", base, "all")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "cancelled") {
		t.Fatalf("out = %q", out.String())
	}
}

func TestCancelByDirTargetNoMatch(t *testing.T) {
	t.Parallel()
	st, _, _, _ := seedJobs(t)
	code, _, errw := runMain(Config{StateDir: st.Dir}, "cancel", st.Dir, "nosuch")
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
}

func TestCancelInteractiveNonTTY(t *testing.T) {
	t.Parallel()
	st, _, _, _ := seedJobs(t)
	cfg := Config{StateDir: st.Dir, Stdin: strings.NewReader("1\n")}
	code, _, errw := runMain(cfg, "cancel", "-i", "-t", "5s")
	if code != ExitTimeout {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitTimeout, errw.String())
	}
	if !strings.Contains(errw.String(), "not a terminal") {
		t.Fatalf("stderr = %q, want the non-TTY error", errw.String())
	}
}

// applySelection runs the -i selection application step against the seeded
// store (the interactive prompt itself is TTY-gated, so the selection
// handling is exercised through this seam).
func applySelection(t *testing.T, st *store.Store, line string, listIDs []string) (int, bytes.Buffer, bytes.Buffer) {
	t.Helper()
	var list []job.Job
	jobs, _ := st.Load()
	byID := map[string]job.Job{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	for _, id := range listIDs {
		list = append(list, byID[id])
	}
	var out, errw bytes.Buffer
	code := applyParsedSelection(st, list, line, &out, &errw)
	return code, out, errw
}

func TestCancelInteractiveSelectionApplies(t *testing.T) {
	t.Parallel()
	st, idA, idF, idC := seedJobs(t)
	// The cancelled job is not in the cancellable list; ranges over the
	// two cancellable entries, with a reversed range and separators.
	code, out, errw := applySelection(t, st, "2,1", []string{idA, idF})
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "cancelled "+idA) || !strings.Contains(out.String(), "cancelled "+idF) {
		t.Fatalf("out = %q", out.String())
	}
	jobs, _ := st.Load()
	for _, j := range jobs {
		if j.ID == idC && j.State != job.StateCancelled {
			t.Fatalf("untouched job changed: %+v", j)
		}
	}
}

func TestCancelInteractiveSelectionBad(t *testing.T) {
	t.Parallel()
	st, idA, idF, _ := seedJobs(t)
	code, _, errw := applySelection(t, st, "abc", []string{idA, idF})
	if code != ExitUsage {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
	}
	if !strings.Contains(errw.String(), "invalid selection") {
		t.Fatalf("stderr = %q", errw.String())
	}
	// Out-of-range line number.
	code, _, errw = applySelection(t, st, "99", []string{idA, idF})
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "no such line 99") {
		t.Fatalf("stderr = %q", errw.String())
	}
}

// firstCancellableID returns the id of the first job `cancel -i` would
// list (store order, cancellable states only).
func firstCancellableID(t *testing.T, st *store.Store) string {
	t.Helper()
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if cancellableStates[j.State] {
			return j.ID
		}
	}
	t.Fatal("no cancellable job seeded")
	return ""
}

// forceTTYGate makes the interactive gate pass: a pipe is not a TTY, but
// the pipe integration tests must still reach the read/parse path. The
// production gate (isTTY) is unchanged and covered by the non-TTY tests.
func forceTTYGate(t *testing.T) {
	t.Helper()
	old := stdinIsTTY
	stdinIsTTY = func(io.Reader) bool { return true }
	t.Cleanup(func() { stdinIsTTY = old })
}

func stateOf(t *testing.T, st *store.Store, id string) job.State {
	t.Helper()
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ID == id {
			return j.State
		}
	}
	t.Fatalf("job %s not in store", id)
	return ""
}

// TestCancelInteractiveThroughStdinPipe drives `cancel -i` end to end
// through Main with a real *os.File pipe as stdin and a CRLF-terminated
// selection line (what a Windows console sends on Enter).
func TestCancelInteractiveThroughStdinPipe(t *testing.T) {
	st, _, _, _ := seedJobs(t)
	wantID := firstCancellableID(t, st)
	forceTTYGate(t)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := w.WriteString("1\r\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	code, out, errw := runMain(Config{StateDir: st.Dir, Stdin: r}, "cancel", "-i", "-t", "5s")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitOK, errw.String())
	}
	if !strings.Contains(out.String(), "cancelled "+wantID) {
		t.Fatalf("out = %q, want cancellation of %s", out.String(), wantID)
	}
	if got := stateOf(t, st, wantID); got != job.StateCancelled {
		t.Fatalf("first listed job state = %s, want cancelled", got)
	}
}

// TestMainDefaultsStdinToOsStdin pins the production wiring: with no
// Stdin in Config, Main defaults it to os.Stdin (and cmd/away passes
// os.Stdin explicitly), so `away cancel -i` can read the terminal.
func TestMainDefaultsStdinToOsStdin(t *testing.T) {
	st, _, _, _ := seedJobs(t)
	wantID := firstCancellableID(t, st)
	forceTTYGate(t)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := w.WriteString("1\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()

	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })

	code, out, errw := runMain(Config{StateDir: st.Dir}, "cancel", "-i", "-t", "5s")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitOK, errw.String())
	}
	if !strings.Contains(out.String(), "cancelled "+wantID) {
		t.Fatalf("out = %q, want cancellation of %s", out.String(), wantID)
	}
	if got := stateOf(t, st, wantID); got != job.StateCancelled {
		t.Fatalf("first listed job state = %s, want cancelled", got)
	}
}

// TestCancelInteractiveMixedSelectionCancelsNothing pins F2: a
// selection mixing a valid line with an out-of-range one ("1 99") must
// cancel NOTHING — the whole selection is validated before the first
// cancellation is applied.
func TestCancelInteractiveMixedSelectionCancelsNothing(t *testing.T) {
	t.Parallel()
	st, idA, idF, _ := seedJobs(t)
	code, out, errw := applySelection(t, st, "1 99", []string{idA, idF})
	if code != ExitRejected {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if !strings.Contains(errw.String(), "no such line 99") {
		t.Fatalf("stderr = %q, want the out-of-range line", errw.String())
	}
	if strings.Contains(out.String(), "cancelled") {
		t.Fatalf("out = %q, want no cancellations", out.String())
	}
	if got := stateOf(t, st, idA); got != job.StateActive {
		t.Fatalf("valid-line job state = %s, want untouched active", got)
	}
	if got := stateOf(t, st, idF); got != job.StateFailed {
		t.Fatalf("other job state = %s, want untouched failed", got)
	}

	// A range that runs past the end likewise cancels nothing.
	code, out, errw = applySelection(t, st, "1-99", []string{idA, idF})
	if code != ExitRejected {
		t.Fatalf("range exit = %d, want %d (stderr: %s)", code, ExitRejected, errw.String())
	}
	if strings.Contains(out.String(), "cancelled") {
		t.Fatalf("range out = %q, want no cancellations", out.String())
	}
	if got := stateOf(t, st, idA); got != job.StateActive {
		t.Fatalf("after range job state = %s, want untouched active", got)
	}
}

// TestCancelInteractiveContextCancelIs130: Ctrl-C while the selection
// prompt is waiting exits 130 (not the prompt-timeout code 3) and
// cancels nothing.
func TestCancelInteractiveContextCancelIs130(t *testing.T) {
	st, idA, idF, _ := seedJobs(t)
	wantFirst := firstCancellableID(t, st)
	forceTTYGate(t)

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close() // unblocks the leaked reader goroutine at test end

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	code, _, errw := runMain(Config{StateDir: st.Dir, Stdin: r, Context: ctx}, "cancel", "-i", "-t", "10s")
	if code != ExitSignal {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitSignal, errw.String())
	}
	if !strings.Contains(errw.String(), "interrupted") {
		t.Fatalf("stderr = %q, want the interrupt message", errw.String())
	}
	if got := stateOf(t, st, wantFirst); got == job.StateCancelled {
		t.Fatalf("job %s cancelled on interrupt; want untouched", wantFirst)
	}
	_ = idA
	_ = idF
}

func TestReadLineWithTimeout(t *testing.T) {
	t.Parallel()
	// A pipe with no data: the read blocks until the timeout fires.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	start := time.Now()
	_, err = readLineWithTimeout(context.Background(), r, 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}
	if d := time.Since(start); d < 250*time.Millisecond {
		t.Fatalf("returned after %s, want >= the timeout", d)
	}
	// A closed reader surfaces the read error.
	w.Close()
	_, err = readLineWithTimeout(context.Background(), r, time.Second)
	if err == nil {
		t.Fatal("closed reader: want an error")
	}
}

func TestCancelInteractiveListsOnlyCancellable(t *testing.T) {
	t.Parallel()
	st, _, _, idC := seedJobs(t)
	var out, errw bytes.Buffer
	cfg := Config{StateDir: st.Dir, Stdout: &out, Stderr: &errw,
		Stdin: strings.NewReader("1\n"), Args: []string{"cancel", "-i", "-t", "5s"}}
	// Non-TTY stdin exits immediately (section 3.2), but the listing
	// prints first.
	if code := Main(cfg); code != ExitTimeout {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitTimeout, errw.String())
	}
	if !strings.Contains(errw.String(), "not a terminal") {
		t.Fatalf("stderr = %q, want the non-TTY error", errw.String())
	}
	if strings.Contains(out.String(), "id: "+idC) {
		t.Fatalf("terminal job %s listed as cancellable:\n%s", idC, out.String())
	}
	for _, want := range []string{"active", "failed"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("out = %q, want a %s entry", out.String(), want)
		}
	}
}

func TestResume(t *testing.T) {
	t.Parallel()
	st, _, idF, _ := seedJobs(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "resume", idF)
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	jobs, _ := st.Load()
	for _, j := range jobs {
		if j.ID == idF {
			if j.State != job.StateActive || j.Finished != nil {
				t.Fatalf("resumed record = %+v", j)
			}
		}
	}
	// Resuming an already-active job is a no-op success.
	code, out, _ = runMain(Config{StateDir: st.Dir}, "resume", idF)
	if code != ExitOK || !strings.Contains(out.String(), "already active") {
		t.Fatalf("second resume: exit %d out %q", code, out.String())
	}
}

func TestPruneAgesFromFinished(t *testing.T) {
	t.Parallel()
	st, _, _, idC := seedJobs(t)
	old := time.Now().UTC().Add(-40 * 24 * time.Hour)
	// A terminal job finished 40 days ago is pruned at the default 30d;
	// an active job of the same age is not (terminal states only).
	// Load sorts by ID (hash of a random temp dir), so locate the
	// cancelled job by ID, never by position.
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			cur[i].Created = old
			if cur[i].ID == idC {
				cur[i].State = job.StateFailed
				cur[i].Finished = &old
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Dry run first.
	code, out, errw := runMain(Config{StateDir: st.Dir}, "prune", "--dry-run")
	if code != ExitOK {
		t.Fatalf("dry run exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), "would be pruned") {
		t.Fatalf("out = %q", out.String())
	}
	jobs, _ := st.Load()
	if len(jobs) != 3 {
		t.Fatalf("dry run pruned records: %+v", jobs)
	}
	code, out, _ = runMain(Config{StateDir: st.Dir}, "prune")
	if code != ExitOK {
		t.Fatalf("prune exit = %d", code)
	}
	jobs, _ = st.Load()
	if len(jobs) != 1 || jobs[0].State != job.StateActive {
		t.Fatalf("after prune: %+v, want only the active job", jobs)
	}
}

func TestPruneNothingTodo(t *testing.T) {
	t.Parallel()
	st, _, _, _ := seedJobs(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "prune", "--older-than", "1w")
	if code != ExitOK || !strings.Contains(out.String(), "nothing to prune") {
		t.Fatalf("exit %d out %q", code, out.String())
	}
}

func TestListGroupsAndJSON(t *testing.T) {
	t.Parallel()
	st, idA, _, idC := seedJobs(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	for _, want := range []string{"scheduled:1", "failed:1", "cancelled:1", idA, idC, "target: all"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("out = %q, want %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "active:") {
		t.Fatalf("active must no longer be a group header (D42): %q", out.String())
	}
	code, out, errw = runMain(Config{StateDir: st.Dir}, "list", "--json")
	if code != ExitOK {
		t.Fatalf("json exit = %d (stderr: %s)", code, errw.String())
	}
	if !strings.Contains(out.String(), `"state": "active"`) {
		t.Fatalf("json out = %q", out.String())
	}
	// Filter.
	code, out, _ = runMain(Config{StateDir: st.Dir}, "list", "failed")
	if code != ExitOK || !strings.Contains(out.String(), "failed:1") || strings.Contains(out.String(), "scheduled:") {
		t.Fatalf("filter: exit %d out %q", code, out.String())
	}
	// Unknown state filter: usage error.
	code, _, _ = runMain(Config{StateDir: st.Dir}, "list", "bogus")
	if code != ExitUsage {
		t.Fatalf("bogus filter exit = %d, want %d", code, ExitUsage)
	}
}

// seedListSplit (D42) writes a running-marked active job (crash marker
// set) and a plain active job into a fresh store, returning the store
// and both ids (running first).
func seedListSplit(t *testing.T) (*store.Store, string, string) {
	t.Helper()
	dir := t.TempDir()
	st := &store.Store{Dir: dir}
	// A live pid with a marker at/after the process start: TASK-364's
	// dead-run detection must keep this job in the running group.
	now := time.Now().UTC()
	jR, _, err := st.Add(job.Job{
		Dir: filepath.Join(dir, "run"), Target: "all",
		State: job.StateActive, RunningSince: &now, RunPID: os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	jS, _, err := st.Add(job.Job{Dir: filepath.Join(dir, "sched"), Target: "all", State: job.StateActive})
	if err != nil {
		t.Fatal(err)
	}
	return st, jR.ID, jS.ID
}

// TestListGroupSplitsActive pins D42: State active with the
// RunningSince marker lists under running, without it under scheduled;
// `active` is never a header, only a filter matching both groups.
func TestListGroupSplitsActive(t *testing.T) {
	t.Parallel()
	st, idR, idS := seedListSplit(t)
	code, out, errw := runMain(Config{StateDir: st.Dir}, "list")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr: %s)", code, errw.String())
	}
	for _, want := range []string{"running:1", "scheduled:1", "id: " + idR, "id: " + idS} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("out = %q, want %q", out.String(), want)
		}
	}
	if strings.Contains(out.String(), "active:") {
		t.Fatalf("active must not be a display group: %q", out.String())
	}
	// Both groups empty -> neither header (skip-empty behaviour): a
	// store with no active jobs at all.
	st2 := &store.Store{Dir: t.TempDir()}
	if _, _, err := st2.Add(job.Job{Dir: filepath.Join(st2.Dir, "x"), Target: "all", State: job.StateRejected}); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runMain(Config{StateDir: st2.Dir}, "list")
	if code != ExitOK || strings.Contains(out.String(), "running:") || strings.Contains(out.String(), "scheduled:") {
		t.Fatalf("empty active groups shown: exit %d out %q", code, out.String())
	}
}

// TestListFilters pins the filter names: new (running, scheduled),
// active (both groups), and the untouched old states.
func TestListFilters(t *testing.T) {
	t.Parallel()
	st, idR, idS := seedListSplit(t)
	// running filter: only the marker-set job.
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list", "running")
	if code != ExitOK || !strings.Contains(out.String(), "running:1") || !strings.Contains(out.String(), "id: "+idR) ||
		strings.Contains(out.String(), "id: "+idS) {
		t.Fatalf("list running: exit %d out %q", code, out.String())
	}
	// scheduled filter: only the plain active job.
	code, out, _ = runMain(Config{StateDir: st.Dir}, "list", "scheduled")
	if code != ExitOK || !strings.Contains(out.String(), "scheduled:1") || !strings.Contains(out.String(), "id: "+idS) ||
		strings.Contains(out.String(), "id: "+idR) {
		t.Fatalf("list scheduled: exit %d out %q", code, out.String())
	}
	// active filter shows both groups (D42), but as no single header.
	code, out, _ = runMain(Config{StateDir: st.Dir}, "list", "active")
	if code != ExitOK || !strings.Contains(out.String(), "running:1") || !strings.Contains(out.String(), "scheduled:1") {
		t.Fatalf("list active: exit %d out %q", code, out.String())
	}
	// Old state filter names still accepted.
	code, _, _ = runMain(Config{StateDir: st.Dir}, "list", "done")
	if code != ExitRejected { // no done jobs
		t.Fatalf("list done: exit %d, want %d", code, ExitRejected)
	}
	// Unknown filter: usage error.
	if code, _, _ := runMain(Config{StateDir: st.Dir}, "list", "bogus"); code != ExitUsage {
		t.Fatalf("list bogus: exit %d, want %d", code, ExitUsage)
	}
}

func TestStatusShowsSeamsNotFakeData(t *testing.T) {
	t.Parallel()
	st, _, _, _ := seedJobs(t)
	code, out, _ := runMain(Config{StateDir: st.Dir, Scheduler: stubScheduler{}}, "status")
	if code != ExitOK {
		t.Fatal("status failed")
	}
	for _, want := range []string{"active", "failed", "cancelled", "task: not registered", "TODO (wave E"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("out = %q, want %q", out.String(), want)
		}
	}
	// The seams must not invent values: no battery percentage on the line.
	if strings.Contains(out.String(), "battery: ") && strings.Contains(out.String(), "%") {
		t.Fatalf("status invented battery data: %q", out.String())
	}
}
