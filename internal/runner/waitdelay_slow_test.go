//go:build slow

package runner

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRunWaitDelay proves the ErrWaitDelay path preserves the leader's
// true exit code (F6): the parent exits 3 immediately while a spawned
// child inherits the output pipe and holds it past WaitDelay. The old
// code returned ExitCode -1 from this path.
// Slow real-process test: waits on WaitDelay (~2s).
func TestRunWaitDelay(t *testing.T) {
	bin := fakeMake(t)
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(),
			"FAKE_LINES=remaining work = no count=0",
			"FAKE_SPAWN=1", "FAKE_HOLD_PIPE=1", "FAKE_CHILD_SLEEP=3",
			"FAKE_EXIT=3")}
	start := time.Now()
	res, err := Run(context.Background(), o)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Run: %v (ErrWaitDelay with a reaped leader is a completed run)", err)
	}
	if res.ExitCode != 3 {
		t.Fatalf("exit = %d, want 3 from ProcessState on the ErrWaitDelay path", res.ExitCode)
	}
	if res.Remaining != "no" || res.Count == nil || *res.Count != 0 {
		t.Fatalf("remaining/count = %q/%v, want no/0", res.Remaining, res.Count)
	}
	if res.Killed {
		t.Fatal("Killed = true, want false (nobody killed this run)")
	}
	if elapsed > 6*time.Second {
		t.Fatalf("run took %v; WaitDelay should bound the held pipe", elapsed)
	}
}
