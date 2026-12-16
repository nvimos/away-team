package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// recordingAwakener is the TASK-377 stay-awake test seam: it records every
// Hold/Release the runner makes without touching the real power API.
type recordingAwakener struct {
	mu           sync.Mutex
	holds        int
	releases     int
	holdErr      error
	heldCh       chan struct{}
	releasedCh   chan struct{}
	heldOnce     sync.Once
	releasedOnce sync.Once
}

func newRecordingAwakener() *recordingAwakener {
	return &recordingAwakener{
		heldCh:     make(chan struct{}),
		releasedCh: make(chan struct{}),
	}
}

func (a *recordingAwakener) Hold() error {
	a.mu.Lock()
	a.holds++
	err := a.holdErr
	a.mu.Unlock()
	if err == nil {
		a.heldOnce.Do(func() { close(a.heldCh) })
	}
	return err
}

func (a *recordingAwakener) Release() error {
	a.mu.Lock()
	a.releases++
	a.mu.Unlock()
	a.releasedOnce.Do(func() { close(a.releasedCh) })
	return nil
}

func (a *recordingAwakener) counts() (holds, releases int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.holds, a.releases
}

func TestStayAwakeHeldAndClearedOnNormalExit(t *testing.T) {
	bin := fakeMake(t)
	aw := newRecordingAwakener()
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_LINES=remaining work = no count=0"), stayAwake: aw}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, want 0", res.ExitCode)
	}
	holds, releases := aw.counts()
	if holds != 1 || releases != 1 {
		t.Fatalf("Hold/Release = %d/%d, want 1/1", holds, releases)
	}
}

// TestStayAwakeHeldUntilCancel proves the state is held while the run is in
// flight and cleared when the caller cancels the run.
func TestStayAwakeHeldUntilCancel(t *testing.T) {
	bin := fakeMake(t)
	aw := newRecordingAwakener()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_SLEEP=30"), stayAwake: aw}
	type outcome struct {
		res RunResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := Run(ctx, o)
		done <- outcome{res, err}
	}()
	select {
	case <-aw.heldCh:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("Hold was not called while the run was starting")
	}
	if _, releases := aw.counts(); releases != 0 {
		t.Fatalf("Release called %d times while the run is still live, want 0", releases)
	}
	cancel()
	var got outcome
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if got.err != nil {
		t.Fatalf("Run: %v", got.err)
	}
	if !got.res.Killed || got.res.KilledBy != KilledByCancel {
		t.Fatalf("Killed/KilledBy = %v/%q, want true/cancel", got.res.Killed, got.res.KilledBy)
	}
	holds, releases := aw.counts()
	if holds != 1 || releases != 1 {
		t.Fatalf("Hold/Release = %d/%d, want 1/1", holds, releases)
	}
}

func TestStayAwakeClearedOnCapKill(t *testing.T) {
	bin := fakeMake(t)
	aw := newRecordingAwakener()
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_SLEEP=30"), Cap: 200 * time.Millisecond, stayAwake: aw}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Killed || res.KilledBy != KilledByCap {
		t.Fatalf("Killed/KilledBy = %v/%q, want true/cap", res.Killed, res.KilledBy)
	}
	holds, releases := aw.counts()
	if holds != 1 || releases != 1 {
		t.Fatalf("Hold/Release = %d/%d, want 1/1", holds, releases)
	}
}

func TestStayAwakeClearedOnStartFailure(t *testing.T) {
	aw := newRecordingAwakener()
	o := Options{Dir: ".", MakeBin: filepath.Join(t.TempDir(), "no-such-make-xyz"), Target: "all", stayAwake: aw}
	if _, err := Run(context.Background(), o); err == nil {
		t.Fatal("Run: want error for a missing make binary")
	}
	holds, releases := aw.counts()
	if holds != 1 || releases != 1 {
		t.Fatalf("Hold/Release = %d/%d, want 1/1", holds, releases)
	}
}

func TestStayAwakeHoldFailureStillRuns(t *testing.T) {
	bin := fakeMake(t)
	aw := newRecordingAwakener()
	aw.holdErr = errors.New("power request refused")
	o := Options{Dir: ".", MakeBin: bin, Target: "all",
		Env: append(os.Environ(), "FAKE_LINES=remaining work = yes count=1"), stayAwake: aw}
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Remaining != "yes" {
		t.Fatalf("Remaining = %q, want yes", res.Remaining)
	}
	holds, releases := aw.counts()
	if holds != 1 || releases != 0 {
		t.Fatalf("Hold/Release = %d/%d, want 1/0 (failed hold must not release)", holds, releases)
	}
}
