// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestLockExclusionAndRelease(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	lk, err := s.AcquireLock("jobs")
	if err != nil {
		t.Fatal(err)
	}
	// Second handle (even same process) must be refused non-blocking.
	s2 := &Store{Dir: dir}
	_, acquired, err := s2.tryAcquireLock("jobs")
	if err != nil || acquired {
		t.Errorf("second try-acquire = acquired=%v err=%v, want refused", acquired, err)
	}
	if err := lk.Release(); err != nil {
		t.Fatal(err)
	}
	// Double release is a no-op, not an error/panic.
	if err := lk.Release(); err != nil {
		t.Errorf("second Release: %v", err)
	}
	lk2, acquired, err := s2.tryAcquireLock("jobs")
	if err != nil || !acquired {
		t.Errorf("acquire after release = %v %v", acquired, err)
	}
	_ = lk2.Release()
	if err := lk2.Touch(); err == nil {
		t.Error("Touch after Release succeeded")
	}
}

func TestLockTimeoutBusy(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	lk, err := s.AcquireLock("job-abc123")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()
	waiter := &Store{Dir: dir, LockTimeout: 60 * time.Millisecond}
	if _, err := waiter.AcquireJobLock("abc123"); !errors.Is(err, ErrLockBusy) {
		t.Errorf("held-lock acquire err = %v, want ErrLockBusy", err)
	}
}

func TestLockNameValidation(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	for _, name := range []string{"", "../evil", "a/b", "..", "a b", "a\\b"} {
		if _, err := s.AcquireLock(name); err == nil {
			t.Errorf("AcquireLock(%q) accepted", name)
		}
	}
	for _, id := range []string{"", "not-hex!", "a/b", "../x"} {
		if _, err := s.AcquireJobLock(id); err == nil {
			t.Errorf("AcquireJobLock(%q) accepted", id)
		}
	}
	lk, err := s.AcquireJobLock("abc123")
	if err != nil {
		t.Fatal(err)
	}
	_ = lk.Release()
}

func TestTouchHeartbeat(t *testing.T) {
	dir := t.TempDir()
	clk := &fakeClock{baseTime}
	s := &Store{Dir: dir, Clock: clk}
	lk, err := s.AcquireLock("ui")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()
	if lk.Meta().Heartbeat != baseTime.Unix() {
		t.Fatalf("initial heartbeat = %d, want %d", lk.Meta().Heartbeat, baseTime.Unix())
	}
	clk.now = baseTime.Add(90 * time.Second)
	if err := lk.Touch(); err != nil {
		t.Fatal(err)
	}
	if lk.Meta().Heartbeat != baseTime.Add(90*time.Second).Unix() {
		t.Errorf("touched heartbeat = %d", lk.Meta().Heartbeat)
	}
	// Persisted bytes are asserted after Release: on Windows a
	// second handle cannot read a LockFileEx-held range.
	if err := lk.Release(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.lockPathFor("ui"))
	if err != nil {
		t.Fatal(err)
	}
	meta, ok := parseMetaBytes(raw)
	if !ok || meta.Heartbeat != baseTime.Add(90*time.Second).Unix() {
		t.Errorf("persisted heartbeat meta = %+v ok=%v", meta, ok)
	}
}

func TestStaleReasonTable(t *testing.T) {
	alive := func(pid int, created int64) bool { return pid == 4242 && created == 777 }
	now := baseTime.Unix()
	cases := []struct {
		name string
		meta LockMeta
		want string
	}{
		{"no owner", LockMeta{PID: 0, Heartbeat: now}, "no-owner"},
		{"pid dead", LockMeta{PID: 9999, Heartbeat: now}, "pid-dead"},
		{"pid reused (created mismatch)", LockMeta{PID: 4242, Created: 111, Heartbeat: now}, "pid-dead"},
		{"fresh", LockMeta{PID: 4242, Created: 777, Heartbeat: now}, ""},
		{"heartbeat stale", LockMeta{PID: 4242, Created: 777, Heartbeat: now - 3600}, "heartbeat-stale"},
		{"no heartbeat recorded", LockMeta{PID: 4242, Created: 777, Heartbeat: 0}, "no-heartbeat"},
		{"pid check wins over heartbeat", LockMeta{PID: 9999, Heartbeat: now - 3600}, "pid-dead"},
	}
	for _, c := range cases {
		if got := StaleReason(c.meta, now, alive, time.Minute); got != c.want {
			t.Errorf("%s: StaleReason = %q, want %q", c.name, got, c.want)
		}
	}
	// Nil alive func: pid liveness skipped, heartbeat still applies.
	if got := StaleReason(LockMeta{PID: 5, Heartbeat: now}, now, nil, time.Minute); got != "" {
		t.Errorf("nil alive fresh = %q, want empty", got)
	}
}

func TestReapStaleDeadPID(t *testing.T) {
	dir := t.TempDir()
	lg := &fakeLogger{}
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	lk, err := s.AcquireJobLock("abc123")
	if err != nil {
		t.Fatal(err)
	}
	_ = lk.Release() // metadata remains, lock free
	dead := &Store{Dir: dir, Clock: &fakeClock{baseTime}, Logger: lg,
		Alive: func(int, int64) bool { return false }}
	reaped, err := dead.ReapStale("job-abc123")
	if err != nil || !reaped {
		t.Fatalf("ReapStale dead = %v, %v", reaped, err)
	}
	if !lg.hasEvent("lock_reaped") || !lg.hasKV("reason=pid-dead") {
		t.Errorf("reap not logged with reason: events=%v kvs=%v", lg.events, lg.kvs)
	}
	raw, _ := os.ReadFile(dead.lockPathFor("job-abc123"))
	if len(raw) != 0 {
		t.Errorf("metadata not cleared after reap: %q", raw)
	}
	reaped, err = dead.ReapStale("job-abc123")
	if err != nil || reaped {
		t.Errorf("second reap = %v, %v, want clean miss", reaped, err)
	}
}

func TestReapStaleNeverBreaksHeldLock(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	lk, err := s.AcquireLock("ui")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lk.Release() }()
	// Even claiming the pid is dead must not reap a HELD lock.
	dead := &Store{Dir: dir, Clock: &fakeClock{baseTime},
		Alive: func(int, int64) bool { return false }}
	reaped, err := dead.ReapStale("ui")
	if err != nil || reaped {
		t.Errorf("held lock reaped = %v, %v", reaped, err)
	}
	// And the holder still owns it.
	_, acquired, _ := dead.tryAcquireLock("ui")
	if acquired {
		t.Error("held lock was stolen")
	}
}

func TestReapStaleLiveButFreeIsLockFree(t *testing.T) {
	dir := t.TempDir()
	lg := &fakeLogger{}
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	lk, err := s.AcquireLock("jobs")
	if err != nil {
		t.Fatal(err)
	}
	_ = lk.Release()
	// Fresh metadata, live (real) pid, but OS lock free => previous
	// holder is gone; reap with reason lock-free.
	reaped, err := s.ReapStale("jobs")
	if err != nil || !reaped {
		t.Fatalf("ReapStale live-but-free = %v, %v", reaped, err)
	}
	_ = lg
}

func TestReapStaleMissingAndHeartbeat(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	reaped, err := s.ReapStale("nope")
	if err != nil || reaped {
		t.Errorf("missing lock reap = %v, %v", reaped, err)
	}
	// Heartbeat-stale metadata on a free lock reaps as heartbeat-stale.
	clk := &fakeClock{baseTime}
	s2 := &Store{Dir: dir, Clock: clk, HeartbeatStaleAfter: time.Minute}
	lk, err := s2.AcquireLock("ui")
	if err != nil {
		t.Fatal(err)
	}
	_ = lk.Release()
	lg := &fakeLogger{}
	stale := &Store{Dir: dir, Clock: &fakeClock{baseTime.Add(2 * time.Hour)}, Logger: lg,
		HeartbeatStaleAfter: time.Minute,
		Alive:               func(int, int64) bool { return true }}
	reaped, err = stale.ReapStale("ui")
	if err != nil || !reaped {
		t.Fatalf("heartbeat reap = %v, %v", reaped, err)
	}
	if !lg.hasKV("reason=heartbeat-stale") {
		t.Errorf("heartbeat reap reason kvs = %v", lg.kvs)
	}
}
