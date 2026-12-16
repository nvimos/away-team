// Package terminate (TASK-317, OP rulings D56/D59) lets one away process
// ask every other away process for the same state directory to stop
// gracefully: a `terminate`/`stop` command sets a per-process named
// event (Windows) or sends SIGTERM (Unix), and each long-running away
// process turns that — plus console Ctrl-C/Ctrl-Break (and, on Unix,
// SIGTERM) — into one cause-carrying context cancellation.
//
// Registration: a long-running command (tick-all, run, run --wait)
// registers before it takes its tick/folder lock. Registration creates
// the named event Local\away-stop-<hash>-<pid> FIRST, then writes
// <state>/procs/<pid>-<creation ticks> (JSON: pid, event name, command,
// start time, creation ticks, current job). The hash is the first 16
// hex chars of sha256(lower(abs(clean(stateDir)))). Stale entries (pid
// gone, or pid reused with a different creation time) are removed
// uncounted; alive-but-unreachable entries (e.g. another session)
// stay and are not counted in signaled. The caller itself and its
// ancestors are never signaled, so `make install` run under a
// supervisor cannot kill the supervisor it is running under.
//
// The named event is the reliable path. Console Ctrl-C/Break are
// handled where delivered (foreground/console processes only); console
// close, logoff and shutdown are NOT promised for hidden/detached
// supervisors (review reconciliation, narrowed promise).
package terminate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GracefulDeadline is the one shutdown budget (OP ruling D56,
// 2026-12-14): the graceful steps on a stop signal — flush the run
// log, kill the tree via the Job Object, write the footer, persist the
// outcome — run inside it. The Job Object kill is the first kill step
// and is effectively immediate; the slow taskkill fallback is not
// waited out on the abort path.
const GracefulDeadline = 33 * time.Second

// DefaultWaitTimeout bounds how long Signal waits for signaled
// processes to exit before reporting still-running pids (30 s, review
// reconciliation).
const DefaultWaitTimeout = 30 * time.Second

// Abort causes carried by the stop context (context.WithCancelCause).
// Error() is the cause string recorded on the job and in the run log.
var (
	ErrTerminate = errors.New("terminate")
	ErrStop      = errors.New("stop")
	ErrCtrlC     = errors.New("ctrl-c")
	ErrSIGTERM   = errors.New("sigterm")
)

// IsAbortCause reports whether err is a deliberate-stop cause
// (terminate, stop, Ctrl-C/Ctrl-Break, or a Unix SIGTERM transport of
// those). A generic context.Canceled is deliberately not an abort:
// the tick loop treats it as a plain parent shutdown.
func IsAbortCause(err error) bool {
	return errors.Is(err, ErrTerminate) || errors.Is(err, ErrStop) ||
		errors.Is(err, ErrCtrlC) || errors.Is(err, ErrSIGTERM)
}

// AbortCauseString returns the recorded cause string for ctx's abort
// cause, or "" when ctx was not cancelled by a deliberate stop.
func AbortCauseString(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	c := context.Cause(ctx)
	if IsAbortCause(c) {
		return c.Error()
	}
	return ""
}

// causeForString maps a recorded cause string back to its sentinel.
func causeForString(s string) error {
	switch strings.TrimSpace(s) {
	case "stop":
		return ErrStop
	case "ctrl-c", "ctrl-break":
		return ErrCtrlC
	case "sigterm":
		return ErrSIGTERM
	default:
		return ErrTerminate
	}
}

// Entry is one <state>/procs/<pid>-<creation ticks> registry record.
type Entry struct {
	PID     int       `json:"pid"`
	Event   string    `json:"event"`
	Command string    `json:"command"`
	Start   time.Time `json:"start"`
	Created int64     `json:"created"`
	// JobID is the job this process is running right now ("" when
	// idle); `away stop <id>` matches on it.
	JobID string `json:"job,omitempty"`
}

// StateHash is the state-dir hash in the event name: sha256 of
// lower(abs(clean(stateDir))), first 16 hex chars.
func StateHash(stateDir string) string {
	abs, err := filepath.Abs(filepath.Clean(stateDir))
	if err != nil {
		abs = filepath.Clean(stateDir)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(abs)))
	return hex.EncodeToString(sum[:])[:16]
}

// EventName is the named stop event for pid in stateDir.
func EventName(stateDir string, pid int) string {
	return fmt.Sprintf(`Local\away-stop-%s-%d`, StateHash(stateDir), pid)
}

// ProcsDir is <state>/procs.
func ProcsDir(stateDir string) string { return filepath.Join(stateDir, "procs") }

// EntryPath is the registry file path for one process incarnation.
func EntryPath(stateDir string, pid int, created int64) string {
	return filepath.Join(ProcsDir(stateDir), fmt.Sprintf("%d-%d", pid, created))
}

// causePath sits beside the registry file and names who signaled
// (terminate vs stop): the single named event cannot carry that bit,
// so the signaler writes it before setting the event / sending
// SIGTERM and the watcher reads it. Best effort only — a missing or
// unreadable cause file defaults to "terminate".
func causePath(entryPath string) string { return entryPath + ".cause" }

// Registration is a live process registry entry plus its stop event.
type Registration struct {
	Entry Entry

	dir  string
	path string
	ev   eventHandle

	mu     sync.Mutex
	closed bool
}

// Register creates the named event first, then writes the registry
// file. Callers (long-running commands) invoke it before their tick
// or folder lock.
func Register(stateDir, command string) (*Registration, error) {
	pid := os.Getpid()
	created := processIdentity(pid)
	e := Entry{
		PID:     pid,
		Event:   EventName(stateDir, pid),
		Command: command,
		Start:   time.Now().UTC(),
		Created: created,
	}
	ev, err := createStopEvent(e.Event)
	if err != nil {
		return nil, fmt.Errorf("terminate: create stop event: %w", err)
	}
	r := &Registration{Entry: e, dir: stateDir, ev: ev,
		path: EntryPath(stateDir, pid, created)}
	if err := os.MkdirAll(ProcsDir(stateDir), 0o755); err != nil {
		closeStopEvent(ev)
		return nil, fmt.Errorf("terminate: create procs dir: %w", err)
	}
	if err := r.writeEntryLocked(); err != nil {
		closeStopEvent(ev)
		return nil, err
	}
	return r, nil
}

// SetJob records the job this process is currently running ("" when
// idle) in the registry file, atomically. `away stop <id>` reads it.
func (r *Registration) SetJob(jobID string) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.Entry.JobID = jobID
	return r.writeEntryLocked()
}

func (r *Registration) writeEntryLocked() error {
	data, err := json.Marshal(r.Entry)
	if err != nil {
		return fmt.Errorf("terminate: marshal registry entry: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(r.path, data)
}

func writeFileAtomic(path string, data []byte) error {
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("terminate: write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows rename refuses an existing destination (SetJob
		// rewrites): remove and retry once.
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("terminate: rename %s: %w", path, err2)
		}
	}
	return nil
}

// Close removes the registry file (and cause file) and closes the
// event handle. Idempotent.
func (r *Registration) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	_ = os.Remove(r.path)
	_ = os.Remove(causePath(r.path))
	closeStopEvent(r.ev)
}

// readCause returns the recorded signaler cause for this registration.
func (r *Registration) readCause() error {
	if r == nil {
		return ErrTerminate
	}
	data, err := os.ReadFile(causePath(r.path))
	if err != nil {
		return ErrTerminate
	}
	return causeForString(string(data))
}

// Watch derives a context that is cancelled — with a cause — when the
// parent is cancelled, when a console signal arrives (Ctrl-C /
// Ctrl-Break, and SIGTERM on Unix), or when this process's named stop
// event is set. The returned cleanup stops the watchers and must be
// called when the command finishes; it is idempotent. A nil reg
// watches signals and the parent only.
func Watch(parent context.Context, reg *Registration) (context.Context, func()) {
	if parent == nil {
		parent = context.Background()
	}
	// WithoutCancel keeps the parent's values but drops its automatic
	// cancel propagation: a plain parent cancel would otherwise stamp
	// the child with context.Canceled before the goroutine below can
	// translate it to its real cause (ctrl-c).
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(parent))
	stopCh := make(chan struct{})
	var wg sync.WaitGroup

	// Parent: a plain parent cancel in production comes from the
	// binary's Ctrl-C wiring (cmd/away), so it maps to ctrl-c unless
	// it already carries an abort cause.
	wg.Add(1)
	go func() {
		defer wg.Done()
		select {
		case <-parent.Done():
			c := context.Cause(parent)
			if !IsAbortCause(c) && !errors.Is(c, context.DeadlineExceeded) {
				c = ErrCtrlC
			}
			cancel(c)
		case <-stopCh:
		}
	}()

	// Console / OS signals.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, stopSignals()...)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer signal.Stop(sigCh)
		for {
			select {
			case s := <-sigCh:
				cancel(signalCause(s, reg))
				return
			case <-stopCh:
				return
			}
		}
	}()

	// Named event (Windows; a no-op wait elsewhere).
	if reg != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if waitStopEvent(reg.ev, stopCh) {
				cancel(reg.readCause())
			}
		}()
	}

	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			close(stopCh)
			cancel(context.Canceled)
			wg.Wait()
		})
	}
	return ctx, cleanup
}

func signalCause(s os.Signal, reg *Registration) error {
	// A Unix SIGTERM from `away terminate`/`away stop` carries the
	// signaler's cause file; console signals keep their own cause.
	if s != nil && s.String() == "terminated" {
		if reg != nil {
			if _, err := os.Stat(causePath(reg.path)); err == nil {
				return reg.readCause()
			}
		}
		return ErrSIGTERM
	}
	return ErrCtrlC
}

// AliveState classifies a registry pid against its recorded creation.
type AliveState int

const (
	Alive        AliveState = iota // same process incarnation, alive
	AliveUnknown                   // exists, but identity unverifiable (access denied)
	Gone                           // pid does not exist
	Reused                         // pid exists but is a different incarnation
)

// SignalOptions tunes Signal. Zero values give production defaults;
// Alive/Signal/Now/Sleep are test seams (the 30 s still-running path
// is driven by a fake clock through Now+Sleep).
type SignalOptions struct {
	// JobID, when non-empty, signals only the process running that
	// job (`away stop <id>`); empty signals every live process.
	JobID string
	// Cause is the recorded abort cause: "terminate" (default) or
	// "stop".
	Cause string
	// WaitTimeout bounds the exit wait. 0 = DefaultWaitTimeout;
	// negative = do not wait.
	WaitTimeout time.Duration
	// PollInterval is the exit-wait poll cadence (0 = 100ms).
	PollInterval time.Duration
	// Now/Sleep are the clock seam for the bounded wait.
	Now   func() time.Time
	Sleep func(time.Duration)
	// SelfPID excludes this pid (0 = os.Getpid()).
	SelfPID int
	// Exclude lists ancestor pid -> creation ticks that must never be
	// signaled (nil = Ancestors()).
	Exclude map[int]int64
	// Alive classifies pids (nil = platform probe).
	Alive func(pid int, created int64) AliveState
	// SignalFunc delivers the stop signal to one entry and reports
	// reachability (nil = platform signal, after writing the cause
	// file).
	SignalFunc func(e Entry) bool
}

// Result reports one Signal run.
type Result struct {
	Signaled     int   // reachable processes that were signaled
	PIDs         []int // the signaled pids
	StillRunning []int // signaled pids still alive after the wait
}

type loadedEntry struct {
	Entry Entry
	Path  string
}

// Signal asks every matching live away process in stateDir to stop.
// `away terminate` (JobID "") signals every other live process;
// `away stop <id>` signals only that job's process. It never signals
// the caller or its ancestors, removes stale entries uncounted,
// leaves alive-but-unreachable entries in place uncounted, then waits
// (bounded) for the signaled processes to exit.
func Signal(stateDir string, opts SignalOptions) (Result, error) {
	self := opts.SelfPID
	if self == 0 {
		self = os.Getpid()
	}
	exclude := opts.Exclude
	if exclude == nil {
		exclude = Ancestors(self)
	}
	cause := opts.Cause
	if cause == "" {
		cause = "terminate"
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	classify := opts.Alive
	if classify == nil {
		classify = classifyAlive
	}

	entries, err := loadEntries(stateDir)
	if err != nil {
		return Result{}, err
	}
	var signaled []loadedEntry
	for _, le := range entries {
		e := le.Entry
		if e.PID == self {
			continue // never ourselves; keep the entry
		}
		if created, ok := exclude[e.PID]; ok &&
			(e.Created == 0 || created == 0 || e.Created == created) {
			continue // an ancestor: never signaled, entry kept
		}
		if opts.JobID != "" && !entryMatchesJob(e, opts.JobID) {
			continue
		}
		switch classify(e.PID, e.Created) {
		case Gone, Reused:
			removeEntry(le) // stale: removed, uncounted
			continue
		}
		// Alive or AliveUnknown: try to reach it.
		reachable := false
		if opts.SignalFunc != nil {
			reachable = opts.SignalFunc(e)
		} else {
			writeCauseFile(le.Path, cause)
			reachable = signalEntry(e)
		}
		if reachable {
			signaled = append(signaled, le)
		}
		// Unreachable (other session / no event): entry stays,
		// not counted in signaled.
	}

	res := Result{Signaled: len(signaled)}
	for _, le := range signaled {
		res.PIDs = append(res.PIDs, le.Entry.PID)
	}

	timeout := opts.WaitTimeout
	if timeout == 0 {
		timeout = DefaultWaitTimeout
	}
	if timeout > 0 && len(signaled) > 0 {
		deadline := now().Add(timeout)
		for {
			still := stillAlive(signaled, classify)
			if len(still) == 0 {
				break
			}
			if !now().Before(deadline) {
				break
			}
			sleep(poll)
		}
	}
	for _, le := range stillAlive(signaled, classify) {
		res.StillRunning = append(res.StillRunning, le.Entry.PID)
	}
	return res, nil
}

// TickWorkers returns the live tick-all supervisor registrations for
// stateDir that are currently running a job (JobID non-empty), ordered
// by pid. It is read-only apart from dropping unparseable registry
// files, and is used by status/info to report a supervisor finishing
// after `away disable`.
func TickWorkers(stateDir string) []Entry {
	entries, err := loadEntries(stateDir)
	if err != nil {
		return nil
	}
	var out []Entry
	for _, le := range entries {
		e := le.Entry
		if e.Command != "tick-all" || e.JobID == "" {
			continue
		}
		switch classifyAlive(e.PID, e.Created) {
		case Alive, AliveUnknown:
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

func stillAlive(signaled []loadedEntry, classify func(int, int64) AliveState) []loadedEntry {
	var still []loadedEntry
	for _, le := range signaled {
		switch classify(le.Entry.PID, le.Entry.Created) {
		case Alive, AliveUnknown:
			still = append(still, le)
		}
	}
	return still
}

func removeEntry(le loadedEntry) {
	_ = os.Remove(le.Path)
	_ = os.Remove(causePath(le.Path))
}

func writeCauseFile(entryPath, cause string) {
	_ = os.WriteFile(causePath(entryPath), []byte(cause), 0o644)
}

func entryMatchesJob(e Entry, jobID string) bool {
	if e.JobID != "" {
		return e.JobID == jobID
	}
	// Fallback for entries that only name the job in their command
	// (`run <id> [--wait]`).
	f := strings.Fields(e.Command)
	return len(f) >= 2 && f[0] == "run" && f[1] == jobID
}

// LoadEntries reads the registry files in <state>/procs. A missing
// directory is an empty registry. Unparseable files are removed and
// skipped (they cannot be trusted to name a live process).
func loadEntries(stateDir string) ([]loadedEntry, error) {
	dir := ProcsDir(stateDir)
	des, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("terminate: read procs dir: %w", err)
	}
	var out []loadedEntry
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		path := filepath.Join(dir, de.Name())
		e, ok := parseEntryFile(de.Name(), path)
		if !ok {
			_ = os.Remove(path)
			continue
		}
		out = append(out, loadedEntry{Entry: e, Path: path})
	}
	return out, nil
}

// parseEntryFile validates the <pid>-<created> file name and reads
// its JSON entry. The pid/creation in the name must agree with the
// JSON (a mismatch is not a trustworthy entry).
func parseEntryFile(name, path string) (Entry, bool) {
	base := strings.TrimSuffix(name, ".json")
	i := strings.IndexByte(base, '-')
	if i <= 0 || i == len(base)-1 {
		return Entry{}, false
	}
	pid, err1 := strconv.Atoi(base[:i])
	created, err2 := strconv.ParseInt(base[i+1:], 10, 64)
	if err1 != nil || err2 != nil || pid <= 0 {
		return Entry{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, false
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil || e.PID != pid {
		return Entry{}, false
	}
	if e.Created == 0 {
		e.Created = created
	} else if e.Created != created {
		return Entry{}, false
	}
	if e.PID == 0 {
		return Entry{}, false
	}
	return e, true
}

// Ancestors returns pid -> creation ticks for pid's ancestor chain
// (parent, grandparent, ...), used to exclude them from signaling.
func Ancestors(pid int) map[int]int64 {
	if pid <= 0 {
		pid = os.Getpid()
	}
	return ancestorsOf(pid)
}
