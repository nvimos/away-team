//go:build slow

package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRunCompletionVsKillRace hammers the completion-vs-kill boundary:
// cap deadlines and caller cancels land at, before and after natural
// exit while a delayed fake killer is in flight. Run under -race this
// exercises the channel-only result path; in any mode it asserts the
// result is always consistent (Killed iff KilledBy set, cap|cancel) and
// that no kill fires after Run has returned.
func TestRunCompletionVsKillRace(t *testing.T) {
	bin := fakeMake(t)
	fake := &recordingKiller{delay: 15 * time.Millisecond}
	swapKiller(t, fake)

	sleeps := []string{"0.04", "0.07", "0.10", "0.13"}
	for i := 0; i < 16; i++ {
		fake.calls.Store(0)
		o := Options{Dir: ".", MakeBin: bin, Target: "all",
			Env: append(os.Environ(), "FAKE_SLEEP="+sleeps[i%len(sleeps)])}
		ctx := context.Background()
		var cancel context.CancelFunc
		switch i % 3 {
		case 0: // cap around the exit boundary
			o.Cap = time.Duration(40+(i%4)*25) * time.Millisecond
		case 1: // caller cancel around the exit boundary
			ctx, cancel = context.WithCancel(context.Background())
			time.AfterFunc(time.Duration(30+(i%4)*20)*time.Millisecond, cancel)
			defer cancel()
		case 2: // cap comfortably before exit
			o.Cap = 35 * time.Millisecond
		}
		res, err := Run(ctx, o)
		if cancel != nil {
			cancel()
		}
		if err != nil {
			t.Fatalf("iter %d: Run: %v", i, err)
		}
		if res.Killed != (res.KilledBy != "") {
			t.Fatalf("iter %d: Killed=%v KilledBy=%q inconsistent", i, res.Killed, res.KilledBy)
		}
		if res.Killed && res.KilledBy != KilledByCap && res.KilledBy != KilledByCancel {
			t.Fatalf("iter %d: KilledBy=%q, want cap|cancel", i, res.KilledBy)
		}
		calls := fake.calls.Load()
		time.Sleep(60 * time.Millisecond)
		if n := fake.calls.Load(); n != calls {
			t.Fatalf("iter %d: killer fired after Run returned (%d -> %d calls)", i, calls, n)
		}
	}
} // TestRunKillFailureNotFabricated is the F4 regression test: when the
// killer fails, Run must not invent killed_by=cap from the expired
// deadline. It surfaces ErrKillFailed, leaves Killed false, and still
// returns promptly because the watcher direct-kills the leader to
// unblock Wait.
func TestRunKillFailureNotFabricated(t *testing.T) {
	bin := fakeMake(t)
	fake := &recordingKiller{err: errors.New("boom")}
	swapKiller(t, fake)

	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_SLEEP=30"),
		Cap: 300 * time.Millisecond}
	start := time.Now()
	res, err := Run(context.Background(), o)
	elapsed := time.Since(start)
	if !errors.Is(err, ErrKillFailed) {
		t.Fatalf("err = %v, want ErrKillFailed", err)
	}
	if res.Killed || res.KilledBy != "" {
		t.Fatalf("Killed/KilledBy = %v/%q, want false/empty (never fabricated)", res.Killed, res.KilledBy)
	}
	if res.ExitCode == 0 {
		t.Fatal("exit = 0, want nonzero for the directly-killed leader")
	}
	if elapsed > 10*time.Second {
		t.Fatalf("run took %v; failed kill must not hang Wait", elapsed)
	}
}

// TestRunCapKillsSpawnedChildHeartbeat is the real-process tree-death
// check moved out of the default suite (slow tag): the child heartbeat
// ticks every 50 ms while it lives, and after a cap kill the file must
// stop growing.
func TestRunCapKillsSpawnedChildHeartbeat(t *testing.T) {
	bin := fakeMake(t)
	hb := filepath.Join(t.TempDir(), "hb.txt")
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_SLEEP=30", "FAKE_SPAWN=1", "FAKE_HEARTBEAT="+hb),
		Cap: 600 * time.Millisecond}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Killed || res.KilledBy != KilledByCap {
		t.Fatalf("Killed/KilledBy = %v/%q, want true/cap", res.Killed, res.KilledBy)
	}
	childSize := func() int64 {
		fi, err := os.Stat(hb)
		if err != nil {
			t.Fatalf("heartbeat file: %v (child never ticked?)", err)
		}
		return fi.Size()
	}
	time.Sleep(400 * time.Millisecond)
	before := childSize()
	if before == 0 {
		t.Fatal("heartbeat empty: spawned child never ran")
	}
	time.Sleep(700 * time.Millisecond)
	if after := childSize(); after != before {
		t.Fatalf("grandchild survived the cap kill: heartbeat grew %d -> %d bytes", before, after)
	}
}
