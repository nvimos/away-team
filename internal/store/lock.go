// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"away/internal/job"
)

// ErrLockBusy is returned when a lock cannot be acquired within
// LockTimeout.
var ErrLockBusy = errors.New("store: lock busy")

// LockMeta is the ownership metadata written inside a lock file.
// It is advisory only: the OS lock (LockFileEx; flock off-Windows)
// held on the file handle is the actual mutual exclusion, and it is
// released automatically when the holder's process dies. Metadata
// feeds the stale rule and diagnostics, never the lock's validity.
type LockMeta struct {
	Version   int    `json:"v"`
	Kind      string `json:"kind"` // lock name, e.g. "jobs", "job-<id>", "ui"
	PID       int    `json:"pid"`
	Created   int64  `json:"created"`        // process creation FILETIME ticks (Windows); 0 = unknown
	Heartbeat int64  `json:"heartbeat_unix"` // unix seconds, refreshed by Touch
}

// FileLock is a held cross-process file lock.
type FileLock struct {
	s        *Store
	name     string
	path     string
	f        *os.File
	mu       sync.Mutex
	meta     LockMeta
	released bool
}

// Meta returns a copy of this lock's ownership metadata.
func (l *FileLock) Meta() LockMeta {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.meta
}

// Touch refreshes the heartbeat (long-lived holders such as per-job
// run locks call periodically). It rewrites metadata on the held
// handle; the OS lock stays held throughout.
func (l *FileLock) Touch() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return fmt.Errorf("store: lock %q already released", l.name)
	}
	l.meta.Heartbeat = l.s.now().Unix()
	return writeMeta(l.f, l.meta)
}

// Release unlocks and closes the lock file. Idempotent. The .lock
// file itself remains (harmless per D11/D16).
func (l *FileLock) Release() error {
	l.mu.Lock()
	if l.released {
		l.mu.Unlock()
		return nil
	}
	l.released = true
	f := l.f
	name := l.name
	l.mu.Unlock()
	if f == nil {
		return nil
	}
	uerr := unlockPlat(f)
	cerr := f.Close()
	// The pid sidecar is the readable record of the holder: the lock
	// file itself cannot be read while the byte range is held, but the
	// holder PID must be reportable (away run / tick-all busy messages).
	_ = os.Remove(l.path + ".pid")
	_ = name
	if uerr != nil {
		return uerr
	}
	return cerr
}

func validateLockName(name string) error {
	if name == "" || len(name) > 64 {
		return fmt.Errorf("store: invalid lock name %q", name)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("store: invalid lock name %q", name)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.'
		if !ok {
			return fmt.Errorf("store: invalid lock name %q", name)
		}
	}
	return nil
}

// StaleReason classifies lock metadata under the one stale rule
// (brief D10/D11): returns "" when fresh, else a short reason:
// "no-owner" (no usable pid), "pid-dead" (owner process gone or pid
// reused — creation mismatch), "heartbeat-stale" (owner alive but
// silent too long), "no-heartbeat" (heartbeat never recorded).
// Heartbeat reasons are decisive only when the OS lock proves free
// (see ReapStale): a live holder that forgot to Touch must never
// have its exclusion broken.
func StaleReason(meta LockMeta, nowUnix int64, alive func(pid int, created int64) bool, staleAfter time.Duration) string {
	if meta.PID <= 0 {
		return "no-owner"
	}
	if alive != nil && !alive(meta.PID, meta.Created) {
		return "pid-dead"
	}
	if meta.Heartbeat == 0 {
		return "no-heartbeat"
	}
	if staleAfter > 0 && nowUnix-meta.Heartbeat > int64(staleAfter/time.Second) {
		return "heartbeat-stale"
	}
	return ""
}

// acquireLock blocks (polling) until the named lock is ours or
// LockTimeout expires (ErrLockBusy). names: "jobs", "ui", "job-<id>".
func (s *Store) acquireLock(name string) (*FileLock, error) {
	if err := validateLockName(name); err != nil {
		return nil, err
	}
	if err := s.checkDir(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create state dir: %w", err)
	}
	deadline := time.Now().Add(s.lockTimeout())
	for {
		lk, acquired, err := s.tryAcquireLock(name)
		if err != nil {
			return nil, err
		}
		if acquired {
			return lk, nil
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("%w: lock %q", ErrLockBusy, name)
		}
		// Real (unfakeable) poll sleep: contention is inherently
		// real-time even under a fake clock.
		time.Sleep(10 * time.Millisecond)
	}
}

// tryAcquireLock makes one non-blocking attempt.
func (s *Store) tryAcquireLock(name string) (*FileLock, bool, error) {
	if err := validateLockName(name); err != nil {
		return nil, false, err
	}
	path := s.lockPathFor(name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, fmt.Errorf("store: open lock %q: %w", name, err)
	}
	locked, err := tryLockPlat(f)
	if err != nil {
		_ = f.Close()
		return nil, false, fmt.Errorf("store: lock %q: %w", name, err)
	}
	if !locked {
		_ = f.Close()
		return nil, false, nil
	}
	prior, hadPrior := readMetaFrom(f)
	meta := LockMeta{
		Version:   1,
		Kind:      name,
		PID:       s.pid(),
		Created:   selfCreatedTicks(),
		Heartbeat: s.now().Unix(),
	}
	if hadPrior {
		if reason := StaleReason(prior, s.now().Unix(), s.aliveFn, s.heartbeatStaleAfter()); reason != "" {
			s.log("lock_reaped", prior.Kind, job.KV{Key: "lock", Value: name}, job.KV{Key: "old_pid", Value: fmt.Sprint(prior.PID)}, job.KV{Key: "reason", Value: reason})
		}
	}
	if err := writeMeta(f, meta); err != nil {
		_ = unlockPlat(f)
		_ = f.Close()
		return nil, false, fmt.Errorf("store: write lock metadata %q: %w", name, err)
	}
	// Readable holder record (see Release): plain pid next to the lock.
	_ = os.WriteFile(path+".pid", []byte(fmt.Sprint(meta.PID)), 0o644)
	return &FileLock{s: s, name: name, path: path, f: f, meta: meta}, true, nil
}

// AcquireLock acquires the named lock ("jobs", "ui", "job-<id>"),
// holding it for the caller's critical section. Short sections only.
func (s *Store) AcquireLock(name string) (*FileLock, error) {
	return s.acquireLock(name)
}

// AcquireJobLock acquires the per-job run lock for id.
func (s *Store) AcquireJobLock(id string) (*FileLock, error) {
	if err := validateJobID(id); err != nil {
		return nil, err
	}
	return s.acquireLock("job-" + id)
}

// TryAcquireJobLock is the non-blocking AcquireJobLock.
func (s *Store) TryAcquireJobLock(id string) (*FileLock, bool, error) {
	if err := validateJobID(id); err != nil {
		return nil, false, err
	}
	return s.tryAcquireLock("job-" + id)
}

func validateJobID(id string) error {
	if id == "" || len(id) > 64 {
		return fmt.Errorf("store: invalid job id %q", id)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		alnum := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !alnum {
			return fmt.Errorf("store: invalid job id %q", id)
		}
	}
	return nil
}

// ReapStale clears stale metadata from a FREE lock and logs the reap.
// It never breaks a held lock: if the OS lock cannot be taken, the
// holder is alive (whatever its heartbeat says) and nothing happens.
// Returns true when stale metadata was found on a free lock and
// cleared. A free lock with fresh-looking metadata is still reaped
// (reason "lock-free": the OS lock proves the previous holder is
// gone — e.g. it released normally or crashed between heartbeats).
func (s *Store) ReapStale(name string) (bool, error) {
	if err := validateLockName(name); err != nil {
		return false, err
	}
	if err := s.checkDir(); err != nil {
		return false, err
	}
	path := s.lockPathFor(name)
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("store: stat lock %q: %w", name, err)
	}
	// Try-lock FIRST and read metadata through the held handle: on
	// Windows a second handle cannot even read a LockFileEx-held
	// range, and a held lock must read as "not stale" regardless.
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		return false, fmt.Errorf("store: open lock %q: %w", name, err)
	}
	locked, err := tryLockPlat(f)
	if err != nil {
		_ = f.Close()
		return false, fmt.Errorf("store: lock %q: %w", name, err)
	}
	if !locked {
		_ = f.Close()
		return false, nil // holder alive and holding: never reap
	}
	meta, hadMeta := readMetaFrom(f)
	reason := "lock-free"
	if hadMeta {
		if r := StaleReason(meta, s.now().Unix(), s.aliveFn, s.heartbeatStaleAfter()); r != "" {
			reason = r
		}
	} else {
		// Empty file = clean/free, nothing to reap. Non-empty but
		// unparseable metadata on a free lock is reaped as lock-free.
		if _, serr := f.Seek(0, io.SeekStart); serr == nil {
			raw, _ := io.ReadAll(f)
			if len(strings.TrimSpace(string(raw))) == 0 {
				_ = unlockPlat(f)
				_ = f.Close()
				return false, nil
			}
		}
	}
	// Clear metadata while holding the lock, then release.
	_ = f.Truncate(0)
	_ = f.Sync()
	s.log("lock_reaped", name, job.KV{Key: "lock", Value: name},
		job.KV{Key: "old_pid", Value: fmt.Sprint(meta.PID)}, job.KV{Key: "reason", Value: reason})
	uerr := unlockPlat(f)
	_ = f.Close()
	return true, uerr
}

func writeMeta(f *os.File, meta LockMeta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	_ = f.Sync()
	return nil
}

func readMetaFrom(f *os.File) (LockMeta, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return LockMeta{}, false
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return LockMeta{}, false
	}
	return parseMetaBytes(data)
}

func parseMetaBytes(data []byte) (LockMeta, bool) {
	if len(strings.TrimSpace(string(data))) == 0 {
		return LockMeta{}, false
	}
	var m LockMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return LockMeta{}, false
	}
	return m, true
}
