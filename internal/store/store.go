// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Package store persists jobs in jobs.json (brief D9/D11):
//
//   - Wrapper {schema_version, jobs}; schema mismatch is refused
//     explicitly, never guessed and never quarantine-restored.
//   - Atomic writes: temp file in the same directory, fsync, rename
//     (Windows MoveFileEx with REPLACE_EXISTING|WRITE_THROUGH), with
//     5 retries 500 ms apart (defaults; seams below for tests).
//   - Last-good jobs.json.bak refreshed after every successful save.
//   - Parse failure: the bad file is quarantined as
//     jobs.json.bad-<timestamp>, the .bak is restored (atomically)
//     and the event is logged loudly. Load therefore never bricks
//     every command on a corrupt store. If .bak is missing/bad too,
//     Load errors and the quarantined bytes are preserved.
//   - Cross-process mutual exclusion via LockFileEx on jobs.lock,
//     held only around load->mutate->save (WithLock/Update/Add) —
//     never across a probe or a run. Plain Load is lock-free (atomic
//     rename means readers see a complete old or new file; the
//     corrupt path exceptionally takes the lock before quarantining).
//     Leftover .lock files are harmless: the OS lock dies with its
//     holder; see lock.go for the stale-metadata reap rule.
//
// Test seams (fakes per brief §6.1): Clock, Logger (frozen job.Logger),
// Alive, Rename, Sleep, HashHex. Zero values give production defaults.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"away/internal/job"
	"away/internal/pathutil"
)

// SchemaVersion is the current jobs.json wrapper version.
const SchemaVersion = 1

// renameRetries is the number of retries after the first failed
// rename attempt (so at most renameRetries+1 attempts, with
// RetryDelay between attempts).
const renameRetries = 5

// maxRejectedRecords caps persisted rejected jobs (brief §3):
// the newest 100 by Created are kept.
const maxRejectedRecords = 100

// Clock abstracts time for tests.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Store is a jobs.json store rooted at Dir.
type Store struct {
	Dir     string
	Logger  job.Logger // optional; nil = silent
	Clock   Clock      // optional; nil = real time
	Alive   func(pid int, created int64) bool
	Rename  func(oldPath, newPath string) error
	Sleep   func(d time.Duration)
	HashHex func(string) string

	// Tunables (zero = default). Tests set RetryDelay small and
	// inject Sleep so the suite never really waits.
	RetryDelay          time.Duration // default 500ms
	LockTimeout         time.Duration // default 30s
	HeartbeatStaleAfter time.Duration // default 5m
	PID                 int           // lock metadata owner pid; 0 = os.Getpid()
}

func (s *Store) clock() Clock {
	if s.Clock != nil {
		return s.Clock
	}
	return realClock{}
}

func (s *Store) now() time.Time { return s.clock().Now() }

func (s *Store) retryDelay() time.Duration {
	if s.RetryDelay > 0 {
		return s.RetryDelay
	}
	return 500 * time.Millisecond
}

func (s *Store) lockTimeout() time.Duration {
	if s.LockTimeout > 0 {
		return s.LockTimeout
	}
	return 30 * time.Second
}

func (s *Store) heartbeatStaleAfter() time.Duration {
	if s.HeartbeatStaleAfter > 0 {
		return s.HeartbeatStaleAfter
	}
	return 5 * time.Minute
}

func (s *Store) sleep(d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (s *Store) renameFn(oldPath, newPath string) error {
	if s.Rename != nil {
		return s.Rename(oldPath, newPath)
	}
	return moveFileEx(oldPath, newPath)
}

func (s *Store) aliveFn(pid int, created int64) bool {
	if s.Alive != nil {
		return s.Alive(pid, created)
	}
	return pidAlive(pid, created)
}

// PIDAlive reports whether pid currently exists (created, when
// non-zero, must match the process incarnation). It is the same probe
// the stale-metadata reap uses; remove (D42) uses it to tell a live run
// (refuse deletion, cancel instead) from a stale crash marker left by a
// crash (removable with --running).
func (s *Store) PIDAlive(pid int, created int64) bool { return s.aliveFn(pid, created) }

// ProcessStartTime returns the process start time for pid when available.
func ProcessStartTime(pid int) (time.Time, bool) { return processStartTime(pid) }

func (s *Store) pid() int {
	if s.PID != 0 {
		return s.PID
	}
	return os.Getpid()
}

func (s *Store) log(event, id string, kv ...job.KV) {
	if s.Logger != nil {
		s.Logger.Log(event, id, kv...)
	}
}

func (s *Store) checkDir() error {
	if s.Dir == "" {
		return fmt.Errorf("store: empty Dir")
	}
	return nil
}

func (s *Store) jobsPath() string { return filepath.Join(s.Dir, "jobs.json") }

// readFileRetry reads path, retrying briefly on a Windows sharing violation
// (another process mid-rename). Load is lock-free by design, so a concurrent
// Add's atomic rename can momentarily block the read. Add's rename can take
// up to a few seconds under contention, so retry generously.
func readFileRetry(path string) ([]byte, error) {
	for i := 0; i < 200; i++ {
		data, err := os.ReadFile(path)
		if err == nil {
			return data, nil
		}
		if os.IsNotExist(err) {
			return nil, err
		}
		if pe, ok := err.(*os.PathError); ok && pe.Err == syscall.Errno(32) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		return nil, err
	}
	return os.ReadFile(path)
}
func (s *Store) bakPath() string { return s.jobsPath() + ".bak" }
func (s *Store) lockPathFor(name string) string {
	return filepath.Join(s.Dir, name+".lock")
}

// fileDoc is the on-disk wrapper.
type fileDoc struct {
	SchemaVersion int       `json:"schema_version"`
	Jobs          []job.Job `json:"jobs"`
}

type parseKind int

const (
	parseOK parseKind = iota
	parseCorrupt
	parseSchema
)

// parseDoc classifies data: ok, corrupt (syntax/type damage ->
// quarantine path), or schema (valid JSON, wrong/missing version ->
// refuse). A bare JSON array is a schema mismatch, not corruption.
func parseDoc(data []byte) ([]job.Job, parseKind, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, parseCorrupt, fmt.Errorf("store: empty jobs file")
	}
	if strings.HasPrefix(trimmed, "[") {
		return nil, parseSchema, fmt.Errorf("store: bare-array jobs file (no schema_version wrapper); refusing to guess")
	}
	if !json.Valid(data) {
		return nil, parseCorrupt, fmt.Errorf("store: jobs file is not valid JSON")
	}
	var probe struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, parseCorrupt, fmt.Errorf("store: jobs file header unreadable: %v", err)
	}
	if probe.SchemaVersion == nil {
		return nil, parseSchema, fmt.Errorf("store: missing schema_version; refusing to guess (want %d)", SchemaVersion)
	}
	if *probe.SchemaVersion != SchemaVersion {
		return nil, parseSchema, fmt.Errorf("store: unsupported schema_version %d (want %d); refusing to guess", *probe.SchemaVersion, SchemaVersion)
	}
	var doc fileDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, parseCorrupt, fmt.Errorf("store: jobs file unreadable: %v", err)
	}
	if doc.Jobs == nil {
		doc.Jobs = []job.Job{}
	}
	return doc.Jobs, parseOK, nil
}

// Load reads jobs.json without taking jobs.lock (list/status never
// block). A missing file is a fresh empty store. Corruption is
// quarantined and restored from .bak (see package notes); a schema
// mismatch is refused with an error.
func (s *Store) Load() ([]job.Job, error) { return s.load(false) }

// load implements Load; alreadyLocked skips re-acquiring jobs.lock on
// the quarantine path (Tx.Load).
func (s *Store) load(alreadyLocked bool) ([]job.Job, error) {
	if err := s.checkDir(); err != nil {
		return nil, err
	}
	data, err := readFileRetry(s.jobsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []job.Job{}, nil
		}
		return nil, fmt.Errorf("store: read jobs.json: %w", err)
	}
	jobs, kind, perr := parseDoc(data)
	if kind == parseOK {
		return jobs, nil
	}
	if kind == parseSchema {
		return nil, perr
	}
	// Corrupt: quarantine+restore, under jobs.lock so a concurrent
	// saver cannot be mid-rename when we move the file.
	if !alreadyLocked {
		lk, lerr := s.acquireLock("jobs")
		if lerr != nil {
			return nil, fmt.Errorf("store: jobs.json corrupt (%v) and jobs.lock unavailable for quarantine: %w", perr, lerr)
		}
		defer func() { _ = lk.Release() }()
		// Re-read fresh: another process may have fixed it meanwhile.
		data, err = readFileRetry(s.jobsPath())
		if err != nil {
			if os.IsNotExist(err) {
				return []job.Job{}, nil
			}
			return nil, fmt.Errorf("store: read jobs.json: %w", err)
		}
		jobs, kind, perr = parseDoc(data)
		if kind == parseOK {
			return jobs, nil
		}
		if kind == parseSchema {
			return nil, perr
		}
	}
	return s.quarantineRestore(data, perr)
}

func (s *Store) quarantineRestore(data []byte, cause error) ([]job.Job, error) {
	badPath := s.uniqueBadPath()
	if err := s.renameWithRetry(s.jobsPath(), badPath); err != nil {
		// Fall back to copying the bad bytes aside before restoring.
		if werr := os.WriteFile(badPath, data, 0o644); werr != nil { //nolint:gosec // state file we own
			s.log("store_quarantine_failed", "", job.KV{Key: "path", Value: badPath})
			return nil, fmt.Errorf("store: jobs.json corrupt (%v); quarantine rename failed (%v) and copy failed (%v)", cause, err, werr)
		}
	}
	s.log("store_quarantined", "", job.KV{Key: "bad_path", Value: badPath}, job.KV{Key: "error", Value: cause.Error()})

	bakData, err := os.ReadFile(s.bakPath())
	if err != nil {
		return nil, fmt.Errorf("store: jobs.json corrupt (%v), quarantined to %s; no readable backup: %v", cause, badPath, err)
	}
	jobs, kind, perr := parseDoc(bakData)
	if kind != parseOK {
		return nil, fmt.Errorf("store: jobs.json corrupt (%v), quarantined to %s; backup also unusable (%v)", cause, badPath, perr)
	}
	if err := s.writeAtomic(s.jobsPath(), bakData); err != nil {
		return nil, fmt.Errorf("store: backup parsed but restore write failed: %v (bad file at %s)", err, badPath)
	}
	s.log("store_restored", "", job.KV{Key: "bad_path", Value: badPath}, job.KV{Key: "jobs", Value: fmt.Sprint(len(jobs))})
	return jobs, nil
}

func (s *Store) uniqueBadPath() string {
	base := fmt.Sprintf("%s.bad-%s", s.jobsPath(), s.now().UTC().Format("20060102-150405"))
	p := base
	for i := 2; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
		p = fmt.Sprintf("%s-%d", base, i)
	}
}

// Save persists jobs under jobs.lock (short critical section):
// atomic rename with retry, then refreshes jobs.json.bak.
func (s *Store) Save(jobs []job.Job) error {
	if err := s.checkDir(); err != nil {
		return err
	}
	lk, err := s.acquireLock("jobs")
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()
	return s.saveLocked(jobs)
}

// saveLocked is Save without locking; caller holds jobs.lock.
func (s *Store) saveLocked(jobs []job.Job) error {
	if err := s.checkDir(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return fmt.Errorf("store: create state dir: %w", err)
	}
	kept, dropped := capRejected(jobs)
	if dropped > 0 {
		s.log("store_rejected_capped", "", job.KV{Key: "dropped", Value: fmt.Sprint(dropped)})
	}
	sorted := append([]job.Job{}, kept...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	doc := fileDoc{SchemaVersion: SchemaVersion, Jobs: sorted}
	if doc.Jobs == nil {
		doc.Jobs = []job.Job{}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("store: marshal jobs: %w", err)
	}
	data = append(data, '\n')
	if err := s.writeAtomic(s.jobsPath(), data); err != nil {
		return fmt.Errorf("store: write jobs.json: %w", err)
	}
	// Refresh last-good backup. Best effort: the save already
	// succeeded, so a .bak failure is logged, not returned.
	if err := s.writeAtomic(s.bakPath(), data); err != nil {
		s.log("store_bak_failed", "", job.KV{Key: "error", Value: err.Error()})
	} else {
		s.log("store_saved", "", job.KV{Key: "jobs", Value: fmt.Sprint(len(sorted))})
	}
	return nil
}

// capRejected drops the oldest rejected records beyond the cap,
// preserving survivor order. dropped reports how many were removed.
func capRejected(jobs []job.Job) (kept []job.Job, dropped int) {
	type idx struct{ i int }
	var rej []int
	for i, j := range jobs {
		if j.State == job.StateRejected {
			rej = append(rej, i)
		}
	}
	if len(rej) <= maxRejectedRecords {
		return jobs, 0
	}
	byAge := append([]int{}, rej...)
	sort.SliceStable(byAge, func(a, b int) bool {
		ja, jb := jobs[byAge[a]], jobs[byAge[b]]
		if !ja.Created.Equal(jb.Created) {
			return ja.Created.Before(jb.Created)
		}
		return byAge[a] < byAge[b]
	})
	drop := map[int]bool{}
	for _, i := range byAge[:len(byAge)-maxRejectedRecords] {
		drop[i] = true
	}
	for i, j := range jobs {
		if !drop[i] {
			kept = append(kept, j)
		}
	}
	return kept, len(drop)
}

// writeAtomic writes data to path via a same-directory temp file and
// a retrying rename, so readers never observe a partial file.
func (s *Store) writeAtomic(path string, data []byte) error {
	tmp := fmt.Sprintf("%s.tmp-%d-%s", path, os.Getpid(), randomHex())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	cleanup := func(err error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := f.Write(data); err != nil {
		return cleanup(fmt.Errorf("store: write temp: %w", err))
	}
	if err := f.Sync(); err != nil {
		return cleanup(fmt.Errorf("store: sync temp: %w", err))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: close temp: %w", err)
	}
	if err := s.renameWithRetry(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Store) renameWithRetry(oldPath, newPath string) error {
	var err error
	for attempt := 0; attempt <= renameRetries; attempt++ {
		if err = s.renameFn(oldPath, newPath); err == nil {
			return nil
		}
		if attempt < renameRetries {
			s.sleep(s.retryDelay())
		}
	}
	return fmt.Errorf("store: rename %s -> %s failed after %d retries: %w", oldPath, newPath, renameRetries, err)
}

func randomHex() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Delete permanently removes every job for which match returns true,
// under jobs.lock (load -> mutate -> save), and returns the removed
// records. Deletion is not a state transition: the records vanish from
// jobs.json (and .bak is refreshed by the same save). Callers must
// exclude live runs before deleting.
func (s *Store) Delete(match func(j job.Job) bool) ([]job.Job, error) {
	if match == nil {
		return nil, fmt.Errorf("store: delete: nil match")
	}
	var removed []job.Job
	err := s.Update(func(cur []job.Job) ([]job.Job, error) {
		var next []job.Job
		for _, j := range cur {
			if match(j) {
				removed = append(removed, j)
				continue
			}
			next = append(next, j)
		}
		if next == nil {
			next = []job.Job{}
		}
		return next, nil
	})
	if err != nil {
		return nil, err
	}
	return removed, nil
}

// Tx is a load->mutate->save transaction under jobs.lock. Use the
// Tx methods inside WithLock; calling Store.Save/Load-with-lock
// methods from inside the callback would re-acquire the lock.
type Tx struct {
	s      *Store
	jobs   []job.Job
	loaded bool
}

// Load returns the current jobs (loading on first use, with the
// quarantine-restore rules) as a copy.
func (tx *Tx) Load() ([]job.Job, error) {
	if !tx.loaded {
		jobs, err := tx.s.load(true)
		if err != nil {
			return nil, err
		}
		tx.jobs = jobs
		tx.loaded = true
	}
	return copyJobs(tx.jobs), nil
}

// Save persists jobs (still under the WithLock lock) and refreshes
// the transaction cache.
func (tx *Tx) Save(jobs []job.Job) error {
	if err := tx.s.saveLocked(jobs); err != nil {
		return err
	}
	tx.jobs = copyJobs(jobs)
	tx.loaded = true
	return nil
}

func copyJobs(jobs []job.Job) []job.Job {
	out := make([]job.Job, len(jobs))
	for i, j := range jobs {
		out[i] = j
		if j.Vars != nil {
			m := make(map[string]string, len(j.Vars))
			for k, v := range j.Vars {
				m[k] = v
			}
			out[i].Vars = m
		}
	}
	return out
}

// WithLock runs fn under jobs.lock (short critical sections only:
// load->mutate->save, never across a probe/run).
func (s *Store) WithLock(fn func(tx *Tx) error) error {
	if err := s.checkDir(); err != nil {
		return err
	}
	lk, err := s.acquireLock("jobs")
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()
	return fn(&Tx{s: s})
}

// Update is WithLock + load + fn + save in one step.
func (s *Store) Update(fn func(cur []job.Job) ([]job.Job, error)) error {
	return s.WithLock(func(tx *Tx) error {
		cur, err := tx.Load()
		if err != nil {
			return err
		}
		next, err := fn(cur)
		if err != nil {
			return err
		}
		return tx.Save(next)
	})
}

// Add inserts j, or — when a job with the same identity (folded dir,
// target, vars) already exists — updates only its UI and MaxRun,
// keeping its state and history (idempotent re-add; state
// transitions such as resume remain the caller's Update). j.Dir is
// normalized to the native stored form and any DRY variable (any
// case) is dropped, except dry=0 (the explicit wet switch). It returns
// the stored record and whether it was newly added.
func (s *Store) Add(j job.Job) (job.Job, bool, error) {
	if err := s.checkDir(); err != nil {
		return job.Job{}, false, err
	}
	nd, err := pathutil.Normalize(j.Dir)
	if err != nil {
		return job.Job{}, false, fmt.Errorf("store: add: %w", err)
	}
	if j.ShownDir == "" {
		j.ShownDir = nd
	}
	j.Dir = pathutil.Resolve(nd)
	if strings.TrimSpace(j.Target) == "" {
		return job.Job{}, false, fmt.Errorf("store: add: empty target")
	}
	cleanVars := map[string]string{}
	for k, v := range j.Vars {
		if strings.EqualFold(k, "dry") && v != "0" {
			continue
		}
		cleanVars[k] = v
	}
	j.Vars = cleanVars

	var result job.Job
	var added bool
	err = s.WithLock(func(tx *Tx) error {
		cur, err := tx.Load()
		if err != nil {
			return err
		}
		id, err := s.uniqueID(cur, j.Dir, j.Target, j.Vars)
		if err != nil {
			return err
		}
		for i := range cur {
			if cur[i].ID == id {
				cur[i].UI = j.UI
				cur[i].MaxRun = j.MaxRun
				cur[i].Checker = j.Checker
				if cur[i].ShownDir == "" { // a record from before links were resolved
					cur[i].ShownDir = cur[i].Dir
					cur[i].Dir = j.Dir
				}
				if err := tx.Save(cur); err != nil {
					return err
				}
				result, added = cur[i], false
				return nil
			}
		}
		j.ID = id
		if j.Created.IsZero() {
			j.Created = s.now().UTC()
		}
		if j.State == "" {
			j.State = job.StateActive
		}
		cur = append(cur, j)
		if err := tx.Save(cur); err != nil {
			return err
		}
		result, added = j, true
		return nil
	})
	if err != nil {
		return job.Job{}, false, err
	}
	return result, added, nil
}

// ApplyState sets Finished when j enters a terminal state (once) and
// clears it when j is non-terminal (brief D20: prune ages from
// Finished). now is stored in UTC.
func ApplyState(j *job.Job, now time.Time) {
	if j.State.Terminal() {
		if j.Finished == nil {
			t := now.UTC()
			j.Finished = &t
		}
	} else {
		j.Finished = nil
	}
}

// FindByIDOrPrefix resolves an exact id or a unique id prefix
// (cancel accepts either). Ambiguous prefixes list the matches.
func FindByIDOrPrefix(jobs []job.Job, prefix string) ([]job.Job, error) {
	if prefix == "" {
		return nil, fmt.Errorf("store: empty id")
	}
	var exact, pref []job.Job
	for _, j := range jobs {
		if j.ID == prefix {
			exact = append(exact, j)
		} else if strings.HasPrefix(j.ID, prefix) {
			pref = append(pref, j)
		}
	}
	if len(exact) > 0 {
		return exact, nil
	}
	switch len(pref) {
	case 0:
		return nil, fmt.Errorf("store: no job with id %q", prefix)
	case 1:
		return pref, nil
	default:
		ids := make([]string, len(pref))
		for i, j := range pref {
			ids[i] = j.ID
		}
		return nil, fmt.Errorf("store: ambiguous id prefix %q matches: %s", prefix, strings.Join(ids, ", "))
	}
}
