//go:build slow

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"away/internal/job"
	"away/internal/runlock"
	"away/internal/store"
)

func TestRunByID(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo remaining work = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(args ...string) (int, string) {
		var b bytes.Buffer
		code := Main(Config{StateDir: state, Stdout: &b, Stderr: &b, Args: args})
		return code, b.String()
	}
	t.Setenv("AWAY_RUN_CHILD", "1") // these assertions want the blocking path
	if code, out := call("run", added.ID); code != ExitOK || !strings.Contains(out, "ran "+added.ID+" done") {
		t.Fatalf("code %d, output %q", code, out)
	}
	if code, out := call("run", added.ID); code != ExitRejected || !strings.Contains(out, "not started") {
		t.Fatalf("done job: code %d, output %q", code, out)
	}
	if code, _ := call("run"); code != ExitUsage {
		t.Fatalf("missing id: code %d", code)
	}
}

// TestRunBackgroundsByDefault (owner, 2026-12-13): plain `away run <id>`
// spawns a detached child and returns immediately; --wait blocks.
func TestRunBackgroundsByDefault(t *testing.T) {
	// Pin the child marker empty: a leaked AWAY_RUN_CHILD in the
	// environment (e.g. from manual child testing) would silently send
	// this test down the foreground path.
	t.Setenv("AWAY_RUN_CHILD", "")
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo remaining work = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	var spawnedID string
	var out bytes.Buffer
	code := Main(Config{
		StateDir: state, Stdout: &out, Stderr: &out, Args: []string{"run", added.ID},
		BackgroundRun: func(id string) (int, error) { spawnedID = id; return 4242, nil },
	})
	if code != ExitOK {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
	if spawnedID != added.ID {
		t.Fatalf("spawned id %q, want %q", spawnedID, added.ID)
	}
	for _, want := range []string{"started in background", "pid 4242"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
}

// TestRunBackgroundConcurrentExactlyOne: two concurrent background
// runs of one folder start exactly one child. The loser refuses
// synchronously (busy) instead of printing "started" and letting its
// detached child fail invisibly — the probe-then-release TOCTOU
// (review.d44d51.muse-ember-1.1-free.md blocker 2, S1). A later
// sequential call also refuses while the winner's claim is fresh:
// the fake spawner never plays the child that clears it.
func TestRunBackgroundConcurrentExactlyOne(t *testing.T) {
	t.Setenv("AWAY_RUN_CHILD", "")
	dir := t.TempDir()
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	var spawns atomic.Int32
	spawn := func(string) (int, error) {
		spawns.Add(1)
		return 4242, nil
	}
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out bytes.Buffer
			codes[i] = Main(Config{
				StateDir: state, Stdout: &out, Stderr: &out,
				Args: []string{"run", added.ID}, BackgroundRun: spawn,
			})
		}(i)
	}
	wg.Wait()
	ok, rejected := 0, 0
	for _, c := range codes {
		switch c {
		case ExitOK:
			ok++
		case ExitRejected:
			rejected++
		}
	}
	if ok != 1 || rejected != 1 || spawns.Load() != 1 {
		t.Fatalf("codes %v (ok %d rejected %d), spawns %d; want exactly one start", codes, ok, rejected, spawns.Load())
	}
	var out bytes.Buffer
	if code := Main(Config{
		StateDir: state, Stdout: &out, Stderr: &out,
		Args: []string{"run", added.ID}, BackgroundRun: spawn,
	}); code != ExitRejected || spawns.Load() != 1 || !strings.Contains(out.String(), "busy") {
		t.Fatalf("claimed folder: code %d, spawns %d, output %q; want busy refusal", code, spawns.Load(), out.String())
	}
}

// TestRunBackgroundChildClearsClaim: the detached child (simulated:
// the same foreground path with AWAY_RUN_CLAIM set, as the re-exec
// passes it) acquires the folder lock, clears its parent's claim and
// runs the job, instead of losing the probe-then-release race.
func TestRunBackgroundChildClearsClaim(t *testing.T) {
	t.Setenv("AWAY_RUN_CHILD", "")
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo remaining work = no\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	var token string
	var out bytes.Buffer
	code := Main(Config{
		StateDir: state, Stdout: &out, Stderr: &out, Args: []string{"run", added.ID},
		BackgroundRun: func(string) (int, error) {
			if cl, _ := runlock.Load(state, runlock.Name(dir)); cl != nil {
				token = cl.Token
			}
			return 4242, nil
		},
	})
	if code != ExitOK || token == "" {
		t.Fatalf("background: code %d token %q output %q", code, token, out.String())
	}
	claimPath := runlock.Path(state, runlock.Name(dir))
	if _, err := os.Stat(claimPath); err != nil {
		t.Fatalf("claim after spawn: %v", err)
	}
	t.Setenv("AWAY_RUN_CHILD", "1")
	t.Setenv("AWAY_RUN_CLAIM", token)
	out.Reset()
	code = Main(Config{StateDir: state, Stdout: &out, Stderr: &out, Args: []string{"run", added.ID, "--wait"}})
	if code != ExitOK || !strings.Contains(out.String(), "ran "+added.ID+" done") {
		t.Fatalf("child: code %d, output %q", code, out.String())
	}
	if _, err := os.Stat(claimPath); !os.IsNotExist(err) {
		t.Fatalf("claim after child run: err %v, want gone", err)
	}
}

// TestRunBackgroundRefusesNonPickable: the background path refuses a
// non-runnable job synchronously (exit != 0, no spawn) instead of
// reporting success while the detached child dies silently
// (review.d44d51.muse-ember-1.1-free.md blocker 1).
func TestRunBackgroundRefusesNonPickable(t *testing.T) {
	t.Setenv("AWAY_RUN_CHILD", "")
	dir := t.TempDir()
	state := t.TempDir()
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == added.ID {
				cur[i].State = job.StateDone
			}
		}
		return cur, nil
	}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	spawned := false
	code := Main(Config{
		StateDir: state, Stdout: &out, Stderr: &out, Args: []string{"run", added.ID},
		BackgroundRun: func(string) (int, error) { spawned = true; return 1, nil },
	})
	if code != ExitRejected || spawned {
		t.Fatalf("code %d, spawned %v, output %q", code, spawned, out.String())
	}
	if !strings.Contains(out.String(), "not started") || !strings.Contains(out.String(), string(job.StateDone)) {
		t.Fatalf("missing refusal detail in %q", out.String())
	}
}
