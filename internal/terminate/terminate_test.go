package terminate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeEntry(t *testing.T, dir string, e Entry) string {
	t.Helper()
	if err := os.MkdirAll(ProcsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	path := EntryPath(dir, e.PID, e.Created)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStateHashNormalization(t *testing.T) {
	a := StateHash(`C:\Foo\Away`)
	b := StateHash(`c:/foo/away`)
	if a != b {
		t.Fatalf("hash differs by case/slashes: %q vs %q", a, b)
	}
	if len(a) != 16 {
		t.Fatalf("hash len = %d, want 16", len(a))
	}
	if got := EventName(`C:\Foo\Away`, 42); got != `Local\away-stop-`+a+`-42` {
		t.Fatalf("event name = %q", got)
	}
}

func TestRegisterWritesEntryAndCloseRemoves(t *testing.T) {
	dir := t.TempDir()
	reg, err := Register(dir, "tick-all")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reg.path); err != nil {
		t.Fatalf("entry missing: %v", err)
	}
	data, _ := os.ReadFile(reg.path)
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	if e.PID != os.Getpid() || e.Command != "tick-all" || e.Event != EventName(dir, e.PID) {
		t.Fatalf("entry = %+v", e)
	}
	if err := reg.SetJob("abc123"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(reg.path)
	if err := json.Unmarshal(data, &e); err != nil {
		t.Fatal(err)
	}
	if e.JobID != "abc123" {
		t.Fatalf("job after SetJob = %q", e.JobID)
	}
	reg.Close()
	if _, err := os.Stat(reg.path); !os.IsNotExist(err) {
		t.Fatalf("entry after Close: err = %v, want gone", err)
	}
	reg.Close() // idempotent
}

func TestSignalStaleRemovedUncountedAndAncestorKept(t *testing.T) {
	dir := t.TempDir()
	gonePath := writeEntry(t, dir, Entry{PID: 111111, Event: "e1", Command: "tick-all", Created: 100})
	reusedPath := writeEntry(t, dir, Entry{PID: 222222, Event: "e2", Command: "tick-all", Created: 200})
	ancPath := writeEntry(t, dir, Entry{PID: 333333, Event: "e3", Command: "tick-all", Created: 300})
	livePath := writeEntry(t, dir, Entry{PID: 444444, Event: "e4", Command: "run abc", Created: 400, JobID: "abc"})
	dead := map[int]bool{}
	var signaled []int
	res, err := Signal(dir, SignalOptions{
		SelfPID:     999999,
		Exclude:     map[int]int64{333333: 300},
		WaitTimeout: -1,
		Alive: func(pid int, created int64) AliveState {
			switch pid {
			case 222222:
				return Reused
			case 111111:
				return Gone
			default:
				return Alive
			}
		},
		SignalFunc: func(e Entry) bool {
			signaled = append(signaled, e.PID)
			dead[e.PID] = true
			return true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 1 || len(signaled) != 1 || signaled[0] != 444444 {
		t.Fatalf("res = %+v signaled = %v, want only 444444", res, signaled)
	}
	for _, p := range []string{gonePath, reusedPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("stale %s not removed (err %v)", p, err)
		}
	}
	for _, p := range []string{ancPath, livePath} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("kept %s missing: %v", p, err)
		}
	}
}

func TestSignalStopMatchesOnlyJob(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, Entry{PID: 111, Event: "e", Command: "run xyz", Created: 1, JobID: "xyz"})
	writeEntry(t, dir, Entry{PID: 222, Event: "e", Command: "tick-all", Created: 2, JobID: "abc"})
	writeEntry(t, dir, Entry{PID: 333, Event: "e", Command: "tick-all", Created: 3})
	var got []int
	res, err := Signal(dir, SignalOptions{
		SelfPID: 999, JobID: "abc", Cause: "stop", WaitTimeout: -1,
		Exclude:    map[int]int64{},
		Alive:      func(int, int64) AliveState { return Alive },
		SignalFunc: func(e Entry) bool { got = append(got, e.PID); return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 1 || len(got) != 1 || got[0] != 222 {
		t.Fatalf("stop matched %v (res %+v), want only pid 222", got, res)
	}
}

func TestSignalUnreachableNotCountedAndKept(t *testing.T) {
	dir := t.TempDir()
	path := writeEntry(t, dir, Entry{PID: 111, Event: "e", Command: "tick-all", Created: 1})
	res, err := Signal(dir, SignalOptions{
		SelfPID: 999, WaitTimeout: -1, Exclude: map[int]int64{},
		Alive:      func(int, int64) AliveState { return AliveUnknown },
		SignalFunc: func(Entry) bool { return false },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 0 {
		t.Fatalf("signaled = %d, want 0 for unreachable", res.Signaled)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unreachable entry removed: %v", err)
	}
}

// TestSignalWaitClockSeam pins the 30 s still-running path with a
// fake clock: Sleep advances Now, liveness flips deterministically.
func TestSignalWaitClockSeam(t *testing.T) {
	dir := t.TempDir()
	writeEntry(t, dir, Entry{PID: 111, Event: "e", Command: "tick-all", Created: 1})
	now := time.Unix(0, 0)
	sleeps := 0
	res, err := Signal(dir, SignalOptions{
		SelfPID: 999, Exclude: map[int]int64{},
		WaitTimeout: 30 * time.Second, PollInterval: time.Second,
		Now:   func() time.Time { return now },
		Sleep: func(d time.Duration) { now = now.Add(d); sleeps++ },
		Alive: func(int, int64) AliveState {
			if sleeps >= 3 {
				return Gone
			}
			return Alive
		},
		SignalFunc: func(Entry) bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 1 || len(res.StillRunning) != 0 {
		t.Fatalf("res = %+v, want signaled 1, still running none", res)
	}

	// Still running past the deadline: reported, bounded by the fake
	// clock at exactly the timeout.
	dir2 := t.TempDir()
	writeEntry(t, dir2, Entry{PID: 222, Event: "e", Command: "tick-all", Created: 1})
	now = time.Unix(0, 0)
	res, err = Signal(dir2, SignalOptions{
		SelfPID: 999, Exclude: map[int]int64{},
		WaitTimeout: 30 * time.Second, PollInterval: time.Second,
		Now:        func() time.Time { return now },
		Sleep:      func(d time.Duration) { now = now.Add(d) },
		Alive:      func(int, int64) AliveState { return Alive },
		SignalFunc: func(Entry) bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 1 || len(res.StillRunning) != 1 || res.StillRunning[0] != 222 {
		t.Fatalf("res = %+v, want signaled 1 still running [222]", res)
	}
	if got := now.Sub(time.Unix(0, 0)); got != 30*time.Second {
		t.Fatalf("fake clock advanced %v, want exactly the 30s wait", got)
	}
}

func TestWatchParentCancelCauseAndEventCauseFile(t *testing.T) {
	dir := t.TempDir()
	reg, err := Register(dir, "tick-all")
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	ctx, cleanup := Watch(context.Background(), reg)
	defer cleanup()
	// Simulate a `away stop` signaler: cause file, then the event /
	// SIGTERM transport. On Windows the event wakes the watcher; on
	// Unix there is no event, so send SIGTERM to self through the
	// platform signal path using our own entry.
	writeCauseFile(reg.path, "stop")
	if ok := signalEntry(reg.Entry); !ok {
		t.Skip("no self transport on this platform")
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not fire")
	}
	if got := AbortCauseString(ctx); got != "stop" {
		t.Fatalf("cause = %q, want stop (cause=%v)", got, context.Cause(ctx))
	}
	if !errors.Is(context.Cause(ctx), ErrStop) {
		t.Fatalf("cause err = %v, want ErrStop", context.Cause(ctx))
	}
}

func TestWatchParentCancelMapsToCtrlC(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	ctx, cleanup := Watch(parent, nil)
	defer cleanup()
	cancel()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not propagate parent cancel")
	}
	if got := AbortCauseString(ctx); got != "ctrl-c" {
		t.Fatalf("cause = %q, want ctrl-c", got)
	}
}

func TestSignalNothingRunning(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	res, err := Signal(dir, SignalOptions{WaitTimeout: -1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Signaled != 0 || len(res.StillRunning) != 0 || len(res.PIDs) != 0 {
		t.Fatalf("res = %+v, want zero", res)
	}
	// The "signaled: 0" stderr contract is pinned at the CLI layer
	// (internal/cli/terminate_cli_test.go: TestTerminateNothingRunning);
	// Signal itself returns data, not rendered text.
}
