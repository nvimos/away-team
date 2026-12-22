// Package runlogs keeps the output of every run (away-spec.md section 3,
// run-logs proposal): one file per run under <state dir>/logs/<job id>/,
// named after the UTC start instant. The header and the footer are each a
// single JSON object on a "#" comment line, so make output containing
// newlines cannot forge a header or footer line. The body is make's
// combined output, capped at MaxBytes with a cut line followed by the last
// TailBytes, so the end of a noisy run is never lost.
//
// A logging error never fails or stops a run: Start reports an error the
// caller notes in away.log (and warns about once on the --wait path), and
// Write never fails.
package runlogs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"away/internal/usage"
)

// Tunables. MaxFilesPerJob caps how many log files one job keeps (owner
// decision on the reviewer's 20-50 counter-proposal: the files stay
// readable on disk); after creating one, the oldest by name are deleted.
const (
	MaxBytes       = 8 << 20 // 8 MiB of body per file before the cut
	TailBytes      = 64 << 10
	MaxFilesPerJob = 6942
	// BufferBytes is the body buffer flushed when full, at Finish,
	// and on Flush (the abort pre-kill hook). Stated change
	// (TASK-317): a hard kill can now lose up to ~4 KiB of buffered
	// output that previously landed immediately.
	BufferBytes = 4 << 10
)

// nameRe matches exactly the log file names this package writes:
// <UTC start, 20261213T114808.455Z>[-N].log. Pruning and retention touch
// only regular files matching it.
var nameRe = regexp.MustCompile(`^\d{8}T\d{6}\.\d{3}Z(-\d+)?\.log$`)

// Header is the fixed header record (one JSON object, frozen field order).
// Make and Sh are the resolved tool paths actually used for the run
// (slash-separated, omitted when unresolved); nothing from the
// environment is recorded. Old logs' "path" field is never read back:
// the logs command streams the file unchanged.
type Header struct {
	Job    string            `json:"job"`
	Target string            `json:"target"`
	Vars   map[string]string `json:"vars"`
	Dir    string            `json:"dir"`
	Argv   []string          `json:"argv"`
	Start  string            `json:"start"`
	PID    int               `json:"pid"`
	Away   string            `json:"away"`
	Make   string            `json:"make,omitempty"` // resolved make executable used; empty = unresolved
	Sh     string            `json:"sh,omitempty"`   // resolved sh executable used; empty = unresolved
}

// Outcome is the fixed footer record (one JSON object, frozen field order).
type Outcome struct {
	End        string `json:"end"`
	DurationMs int64  `json:"duration_ms"`
	Exit       int    `json:"exit"`
	KilledBy   string `json:"killed_by,omitempty"`
	Remaining  string `json:"remaining"`
	Error      string `json:"error,omitempty"`
	Aborted    string `json:"aborted,omitempty"` // deliberate-stop cause (TASK-317); omitted otherwise
	BytesCut   int64  `json:"bytes_cut"`

	Usage *usage.Usage `json:"usage,omitempty"` // what the run's agents spent (TASK-386)
}

// StartOpts carries the injected seams (tests): Now for the file name and
// header/footer stamps, MaxBytes/TailBytes/MaxFiles overrides (0 = default).
type StartOpts struct {
	Now       func() time.Time
	MaxBytes  int64
	TailBytes int
	MaxFiles  int
}

func (o StartOpts) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

func (o StartOpts) maxBytes() int64 {
	if o.MaxBytes > 0 {
		return o.MaxBytes
	}
	return MaxBytes
}

func (o StartOpts) tailBytes() int {
	if o.TailBytes > 0 {
		return o.TailBytes
	}
	return TailBytes
}

func (o StartOpts) maxFiles() int {
	if o.MaxFiles > 0 {
		return o.MaxFiles
	}
	return MaxFilesPerJob
}

// Writer is the per-run log sink. It implements io.Writer; Write never
// returns an error (a logging error must never fail the run).
type Writer struct {
	f        *os.File
	rel      string
	stateDir string // for FinishAbandoned: a fresh handle when mu is wedged

	maxBytes  int64
	tailBytes int

	n        int64  // body bytes written before the cut
	cut      bool   // the body cap was reached
	last     byte   // last body byte written; 0 = no body yet
	tail     []byte // last tailBytes of the discarded overflow
	bytesCut int64  // bytes discarded beyond the cap
	pending  []byte // buffered body (< BufferBytes), flushed when full / on Flush / at Finish

	startErr error // deferred write failure (reported by Finish)

	// retentionErr is a non-fatal failure applying retention at Start
	// (reported by Finish, after the footer is written).
	retentionErr error
	finishErr    error // result of the first Finish (repeats are no-ops)

	// mu guards the cut/tail/bytesCut state and the file: after a
	// WaitDelay expiry cmd.Wait returns while an exec copy goroutine
	// may still Write (runner's capture sink path); a late Write must
	// not race Finish. finished drops those late writes.
	mu       sync.Mutex
	finished bool
}

// Start creates the log file exclusively (a "-2" suffix on a name
// collision), applies retention, and writes the header before any make
// process exists. It returns the writer and the path relative to stateDir
// (what last_run_log stores).
func Start(stateDir string, h Header, opts StartOpts) (*Writer, string, error) {
	if stateDir == "" {
		return nil, "", fmt.Errorf("runlogs: empty state dir")
	}
	start := opts.now()
	h.Start = start.Format("20060102T150405.000Z")
	// Tool provenance renders slash-separated; an empty Make/Sh simply
	// stays absent (omitempty) — never filled from the environment.
	h.Make = filepath.ToSlash(h.Make)
	h.Sh = filepath.ToSlash(h.Sh)

	dir := filepath.Join(stateDir, "logs", h.Job)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", fmt.Errorf("runlogs: create log dir: %w", err)
	}
	f, err := createExclusive(dir, start)
	if err != nil {
		return nil, "", fmt.Errorf("runlogs: create log file: %w", err)
	}
	rel, rerr := relPath(stateDir, f.Name())
	if rerr != nil {
		_ = f.Close()
		_ = os.Remove(f.Name()) // no caller will ever reference this file
		return nil, "", rerr
	}
	w := &Writer{f: f, rel: rel, stateDir: stateDir, maxBytes: opts.maxBytes(), tailBytes: opts.tailBytes()}
	if err := enforceRetention(dir, opts.maxFiles(), filepath.Base(f.Name())); err != nil {
		// Retention is best-effort: a failed deletion must not cost the
		// run its log, but it must be reported (Finish returns it, so
		// the caller notes it in away.log).
		w.retentionErr = fmt.Errorf("runlogs: retention: %w", err)
	}

	hj, err := json.Marshal(h)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, "", fmt.Errorf("runlogs: header: %w", err)
	}
	if _, werr := fmt.Fprintf(f, "# away run log v1\n# %s\n--- output ---\n", hj); werr != nil {
		w.startErr = werr
	}
	return w, rel, nil
}

// createExclusive opens <stamp>.log with O_EXCL, retrying with -2, -3, ...
// suffixes on a collision (same millisecond clock).
func createExclusive(dir string, start time.Time) (*os.File, error) {
	base := start.Format("20060102T150405.000Z") + ".log"
	name := filepath.Join(dir, base)
	for i := 2; ; i++ {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // state file we own
		if err == nil {
			return f, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		name = filepath.Join(dir, fmt.Sprintf("%s-%02d.log", strings.TrimSuffix(base, ".log"), i))
	}
}

// relPath renders p relative to stateDir (slash-separated), or an error
// when p is not inside it.
func relPath(stateDir, p string) (string, error) {
	root, err := filepath.Abs(stateDir)
	if err != nil {
		return "", fmt.Errorf("runlogs: %w", err)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("runlogs: %w", err)
	}
	r, err := filepath.Rel(root, abs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("runlogs: %s is outside the state dir", p)
	}
	return filepath.ToSlash(r), nil
}

// Resolve validates rel as a stored last_run_log value: it must resolve to
// a regular-file path inside <stateDir>/logs. It returns the absolute path.
func Resolve(stateDir, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("runlogs: empty log path")
	}
	root, err := filepath.Abs(filepath.Join(stateDir, "logs"))
	if err != nil {
		return "", err
	}
	native := filepath.FromSlash(rel)
	abs := filepath.Clean(native)
	if !filepath.IsAbs(abs) {
		abs = filepath.Clean(filepath.Join(stateDir, native))
	}
	if !filepath.IsAbs(abs) {
		a, err := filepath.Abs(abs)
		if err != nil {
			return "", err
		}
		abs = a
	}
	root = filepath.Clean(root)
	if !sameDirPrefix(abs, root) {
		return "", fmt.Errorf("runlogs: %s is outside %s", rel, filepath.ToSlash(root))
	}
	// A stored last_run_log is exactly logs/<job>/<stamp>.log: the
	// logs root itself, a bare file, and deeper paths are not logs.
	relToRoot, rerr := filepath.Rel(root, abs)
	if rerr != nil {
		return "", fmt.Errorf("runlogs: %s is outside %s", rel, filepath.ToSlash(root))
	}
	parts := strings.Split(relToRoot, string(filepath.Separator))
	if len(parts) != 2 || !nameRe.MatchString(parts[1]) {
		return "", fmt.Errorf("runlogs: %s is not a run log path under %s", rel, filepath.ToSlash(root))
	}
	// Reject a link or (on Windows) a junction planted at the logs
	// root or the job directory, and anything but a regular file at
	// the leaf. Missing components are fine: the caller reports the
	// missing log, so an Lstat error is not a Resolve error.
	for _, p := range []string{root, filepath.Join(root, parts[0])} {
		if fi, err := os.Lstat(p); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir()) {
			return "", fmt.Errorf("runlogs: %s is not a real directory", filepath.ToSlash(p))
		}
	}
	if fi, err := os.Lstat(abs); err == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("runlogs: %s is not a regular file", rel)
	}
	return abs, nil
}

// sameDirPrefix reports whether p is root itself or under it. The
// comparison is case-insensitive (Windows state dirs).
func sameDirPrefix(p, root string) bool {
	if len(p) == len(root) {
		return strings.EqualFold(p, root)
	}
	if len(p) < len(root)+1 || !strings.EqualFold(p[:len(root)], root) {
		return false
	}
	sep := p[len(root)]
	return sep == filepath.Separator || sep == '/'
}

// HasFooter reports whether the log file's last non-empty line is a
// footer JSON comment line (the same final-line rule the logs command
// uses: body text cannot forge a footer).
func HasFooter(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	if len(lines) == 0 {
		return false
	}
	last := strings.TrimRight(lines[len(lines)-1], "\r")
	return strings.HasPrefix(last, "# {") && strings.HasSuffix(last, "}")
}

// AppendDiedFooter writes a footer recording a run that died without one
// (stale crash marker detection, TASK-364). It is a no-op when the file
// already ends with a footer. The footer is the standard outcome JSON so
// logs listing/footer detection keeps working.
func AppendDiedFooter(stateDir, rel string, when time.Time, reason string) error {
	path, err := Resolve(stateDir, rel)
	if err != nil {
		return err
	}
	if HasFooter(path) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	o := Outcome{
		End:       when.UTC().Format("20060102T150405.000Z"),
		Exit:      -1,
		Remaining: "unknown",
		Error:     "run died: " + reason,
	}
	fj, err := json.Marshal(o)
	if err != nil {
		return err
	}
	data = append(data, []byte("--- end ---\n# ")...)
	data = append(data, fj...)
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// CloseUnfinished flushes and closes the handle without writing a footer
// (scenario simulation of a run process dying mid-recipe). The log stays
// footerless so dead-run detection can close it later.
func (w *Writer) CloseUnfinished() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return nil
	}
	w.flushPendingLocked()
	w.finished = true
	return w.f.Close()
}

// Rel returns the log path relative to the state dir (the last_run_log
// value).
func (w *Writer) Rel() string { return w.rel }

// Write appends body bytes to the 4 KiB buffer, flushing when the
// buffer fills. Past the cap it discards into the retained tail (the
// last tailBytes of the overflow); it never returns an error, so a
// logging problem can never fail the run.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished || w.startErr != nil {
		return len(p), nil
	}
	w.pending = append(w.pending, p...)
	for len(w.pending) >= BufferBytes {
		chunk := w.pending[:BufferBytes]
		w.writeBodyLocked(chunk)
		w.pending = append([]byte(nil), w.pending[BufferBytes:]...)
		if w.startErr != nil {
			break
		}
	}
	return len(p), nil
}

// Flush writes any buffered body to the file and syncs it. The
// runner's kill watcher calls it (the pre-kill flush hook) on a stop
// signal, before the tree is killed, so output produced before the
// abort reaches the log. Like Write it never fails the run: a sync
// failure is deferred to Finish.
func (w *Writer) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return
	}
	w.flushPendingLocked()
	if w.startErr == nil {
		if err := w.f.Sync(); err != nil {
			w.startErr = err
		}
	}
}

// flushPendingLocked drains the buffer through the cap logic. w.mu held.
func (w *Writer) flushPendingLocked() {
	if len(w.pending) > 0 {
		w.writeBodyLocked(w.pending)
		w.pending = nil
	}
}

// writeBodyLocked applies the cap/tail accounting and writes p to the
// file. w.mu held; sets startErr on failure.
func (w *Writer) writeBodyLocked(p []byte) {
	if w.startErr != nil {
		return
	}
	if w.cut {
		w.bytesCut += int64(len(p))
		w.feedTail(p)
		return
	}
	room := w.maxBytes - w.n
	if int64(len(p)) <= room {
		if _, err := w.f.Write(p); err != nil {
			w.startErr = err
			return
		}
		w.n += int64(len(p))
		if len(p) > 0 {
			w.last = p[len(p)-1]
		}
		return
	}
	head := p[:room]
	if _, err := w.f.Write(head); err != nil {
		w.startErr = err
		return
	}
	w.n = w.maxBytes
	if len(head) > 0 {
		w.last = head[len(head)-1]
	}
	w.cut = true
	rest := p[room:]
	w.bytesCut += int64(len(rest))
	w.feedTail(rest)
}

// feedTail retains the last tailBytes of the discarded overflow.
func (w *Writer) feedTail(p []byte) {
	w.tail = append(w.tail, p...)
	if over := len(w.tail) - w.tailBytes; over > 0 {
		w.tail = w.tail[over:]
	}
}

// endLine adds a newline when the body so far does not end with one, so
// the cut line and the end marker always start their own line.
func (w *Writer) endLine(errs *[]error) {
	if w.last == 0 || w.last == '\n' {
		return
	}
	if _, err := fmt.Fprint(w.f, "\n"); err != nil {
		*errs = append(*errs, fmt.Errorf("runlogs: newline: %w", err))
	}
	w.last = '\n'
}

// Finish writes the cut (when the cap was hit), the end marker and the
// footer, then closes the file. It is called after the outcome is decided,
// so battery and idle stops record their real cause. The footer is
// attempted even after an earlier write failure (a transient failure
// must not leave the log footerless); every failure — the deferred
// write error, a retention failure at Start, and the Close error — is
// reported. A repeated Finish is a no-op returning the first result.
func (w *Writer) Finish(o Outcome) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return w.finishErr
	}
	w.finished = true // late Writes (post-WaitDelay copy goroutine) are dropped
	w.finishErr = w.finishLocked(o)
	return w.finishErr
}

// FinishAbandoned is the bounded-exit variant for a run whose pre-kill
// flush timed out (TASK-317, D56). The abandoned flush may still hold mu
// in a wedged goroutine, so this path never takes it: it appends the
// aborted line, the end marker and the footer through a fresh handle.
// The buffered body that could not be flushed is lost — the same
// best-effort trade-off as a hard kill — but shutdown cannot block on a
// stuck disk. Only call it when the runner reports the flush timed out;
// the normal Finish path is byte-identical.
func (w *Writer) FinishAbandoned(o Outcome) error {
	if w.stateDir == "" {
		return errors.New("runlogs: abandoned finish: no state dir")
	}
	p := filepath.Join(w.stateDir, filepath.FromSlash(w.rel))
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return fmt.Errorf("runlogs: abandoned finish: open: %w", err)
	}
	defer func() { _ = f.Close() }()
	var errs []error
	// The unflushed body may not end with a newline; begin a fresh line.
	if _, err := fmt.Fprint(f, "\n"); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: abandoned newline: %w", err))
	}
	if o.Aborted != "" {
		if _, err := fmt.Fprintf(f, "aborted: %s\n", o.Aborted); err != nil {
			errs = append(errs, fmt.Errorf("runlogs: aborted line: %w", err))
		}
	}
	if _, err := fmt.Fprint(f, "--- end ---\n"); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: end marker: %w", err))
	}
	fj, err := json.Marshal(o)
	if err != nil {
		errs = append(errs, fmt.Errorf("runlogs: footer: %w", err))
	} else if _, err := fmt.Fprintf(f, "# %s\n", fj); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: footer: %w", err))
	}
	return errors.Join(errs...)
}

// finishLocked writes the footer and closes the file. w.mu must be held.
func (w *Writer) finishLocked(o Outcome) error {
	w.flushPendingLocked()
	// bytesCut counts everything past the cap; the retained tail is
	// written below, so it is not discarded. The writer owns the count.
	o.BytesCut = w.bytesCut - int64(len(w.tail))
	var errs []error
	if w.startErr != nil {
		errs = append(errs, fmt.Errorf("runlogs: %w", w.startErr))
	}
	if o.BytesCut > 0 {
		w.endLine(&errs)
		if _, err := fmt.Fprintf(w.f, "# cut: %d bytes discarded; the last %d bytes follow\n", o.BytesCut, len(w.tail)); err != nil {
			errs = append(errs, fmt.Errorf("runlogs: cut line: %w", err))
		}
		w.last = '\n'
	}
	if len(w.tail) > 0 {
		if _, err := w.f.Write(w.tail); err != nil {
			errs = append(errs, fmt.Errorf("runlogs: tail: %w", err))
		}
		w.last = w.tail[len(w.tail)-1]
	}
	w.endLine(&errs)
	if o.Aborted != "" {
		// Plain body line before the end marker (TASK-317); the
		// footer JSON below stays the last line (D54/TASK-330).
		if _, err := fmt.Fprintf(w.f, "aborted: %s\n", o.Aborted); err != nil {
			errs = append(errs, fmt.Errorf("runlogs: aborted line: %w", err))
		}
		w.last = '\n'
	}
	if _, err := fmt.Fprint(w.f, "--- end ---\n"); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: end marker: %w", err))
	}
	fj, err := json.Marshal(o)
	if err != nil {
		errs = append(errs, fmt.Errorf("runlogs: footer: %w", err))
	} else if _, err := fmt.Fprintf(w.f, "# %s\n", fj); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: footer: %w", err))
	}
	if w.retentionErr != nil {
		errs = append(errs, w.retentionErr)
	}
	if err := w.f.Close(); err != nil {
		errs = append(errs, fmt.Errorf("runlogs: close: %w", err))
	}
	return errors.Join(errs...)
}

// sortLogNames orders log file names by age: the fixed-width UTC stamp
// first, then the numeric collision suffix. Plain string order gets the
// suffix wrong twice over ("-02" sorts before the unsuffixed name, and
// "-10" before "-2"), so the newest file of a same-millisecond burst
// could read as the oldest.
func sortLogNames(names []string) {
	sort.Slice(names, func(i, j int) bool {
		si, ni := logNameKey(names[i])
		sj, nj := logNameKey(names[j])
		if si != sj {
			return si < sj
		}
		return ni < nj
	})
}

// logNameKey splits a log file name into its stamp and collision number
// (0 for the unsuffixed first file of the millisecond).
func logNameKey(name string) (string, int) {
	base := strings.TrimSuffix(name, ".log")
	if i := strings.LastIndexByte(base, '-'); i >= 0 {
		if n, err := strconv.Atoi(base[i+1:]); err == nil {
			return base[:i], n
		}
	}
	return base, 0
}

// enforceRetention keeps at most max files matching the name pattern in
// dir, deleting the oldest by name. keepName (the file just created) is
// never deleted. A file that vanished underfoot counts toward the cap
// (deleting another in its place would drop below it); any other failed
// removal is reported so the caller can note it, and the next-oldest
// file is tried instead.
func enforceRetention(dir string, max int, keepName string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && nameRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) <= max {
		return nil
	}
	sortLogNames(names)
	excess := len(names) - max
	var firstErr error
	for i := 0; i < len(names) && excess > 0; i++ {
		if names[i] == keepName {
			continue // never the file just created
		}
		switch err := os.Remove(filepath.Join(dir, names[i])); {
		case err == nil:
			excess--
		case os.IsNotExist(err):
			excess-- // already gone: the cap is met without our deletion
		case firstErr == nil:
			firstErr = err
		}
	}
	return firstErr
}

// JobPrune reports one job's prune outcome.
type JobPrune struct {
	JobID   string
	Removed int
	// Skipped counts files that could not be removed — typically a
	// log still held open by a running make (Windows sharing
	// violation). They are left in place, never an error.
	Skipped int
}

// Prune keeps the keep newest files of every job under <stateDir>/logs
// (including jobs no longer in the store) and reports one entry per job
// that lost files or could not be pruned. Only regular files matching
// the name pattern one level under logs/ are touched; links and
// junctions are skipped; a file already gone is ignored.
func Prune(stateDir string, keep int) ([]JobPrune, error) {
	if stateDir == "" {
		return nil, fmt.Errorf("runlogs: empty state dir")
	}
	if keep < 0 {
		return nil, fmt.Errorf("runlogs: negative keep %d", keep)
	}
	root := filepath.Join(stateDir, "logs")
	jobDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var report []JobPrune
	for _, jd := range jobDirs {
		if !jd.IsDir() {
			continue
		}
		dir := filepath.Join(root, jd.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue // a vanished job dir is not an error
			}
			return report, fmt.Errorf("runlogs: list %s: %w", filepath.ToSlash(dir), err)
		}
		var names []string
		for _, e := range entries {
			if !e.Type().IsRegular() || !nameRe.MatchString(e.Name()) {
				continue // links, junctions, foreign files: left alone
			}
			names = append(names, e.Name())
		}
		if len(names) <= keep {
			continue
		}
		sortLogNames(names)
		removed, skipped := 0, 0
		for _, n := range names[:len(names)-keep] {
			err := os.Remove(filepath.Join(dir, n))
			switch {
			case err == nil:
				removed++
			case os.IsNotExist(err):
				// Already gone: ignored, not counted as removed.
			default:
				// In use (a live run's log on Windows) or otherwise
				// unremovable: leave it, report it, never fail.
				skipped++
			}
		}
		if removed > 0 || skipped > 0 {
			report = append(report, JobPrune{JobID: jd.Name(), Removed: removed, Skipped: skipped})
		}
	}
	return report, nil
}

// File is one retained run-log file listed by List and ListJob: the
// base name under logs/<job id>/, its size in bytes, and the full
// path to open.
type File struct {
	Name string
	Size int64
	Path string
}

// JobLogs groups one job directory's retained log files.
type JobLogs struct {
	JobID string
	Files []File // newest-first
}

// List returns every job directory under <stateDir>/logs holding at
// least one retained run log (including jobs no longer in the
// store), job ids sorted, each job's files newest-first. It reuses
// Prune's traversal rules: only regular files matching the log name
// pattern one level under logs/<job id>/ count; links, junctions,
// loose files under logs/ and foreign files are skipped. An absent
// logs dir is an empty listing, not an error, and nothing is
// created.
func List(stateDir string) ([]JobLogs, error) {
	if stateDir == "" {
		return nil, fmt.Errorf("runlogs: empty state dir")
	}
	root := filepath.Join(stateDir, "logs")
	jobDirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []JobLogs
	for _, jd := range jobDirs {
		if !jd.IsDir() {
			continue // loose files and link entries under logs/
		}
		dir := filepath.Join(root, jd.Name())
		files, err := listJobDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue // a vanished job dir is not an error
			}
			return out, fmt.Errorf("runlogs: list %s: %w", filepath.ToSlash(dir), err)
		}
		if len(files) > 0 {
			out = append(out, JobLogs{JobID: jd.Name(), Files: files})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out, nil
}

// ListJob returns jobID's retained run logs under
// <stateDir>/logs/<jobID>/, newest-first (collision suffixes
// numeric, so -10 is newer than -2). A missing job directory, a
// link planted there, or a directory without matching files yields
// an empty listing, not an error.
func ListJob(stateDir, jobID string) ([]File, error) {
	if stateDir == "" {
		return nil, fmt.Errorf("runlogs: empty state dir")
	}
	// Trailing dots/spaces are rejected too: Windows normalizes them
	// away (".. " and "..." resolve to the logs dir itself), which
	// would otherwise list loose files under logs/ as a job's logs.
	if jobID == "" || jobID == "." || jobID == ".." ||
		strings.ContainsAny(jobID, `/\`) ||
		strings.TrimRight(jobID, ". ") != jobID {
		return nil, fmt.Errorf("runlogs: invalid job id %q", jobID)
	}
	dir := filepath.Join(stateDir, "logs", jobID)
	fi, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("runlogs: list %s: %w", filepath.ToSlash(dir), err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return nil, nil // links and junctions are skipped, as in Prune
	}
	files, err := listJobDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("runlogs: list %s: %w", filepath.ToSlash(dir), err)
	}
	return files, nil
}

// listJobDir lists dir's retained log files newest-first: regular
// files matching the name pattern only, ordered by sortLogNames
// reversed. A file that vanished underfoot is skipped.
func listJobDir(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byName := map[string]File{}
	var names []string
	for _, e := range entries {
		if !nameRe.MatchString(e.Name()) {
			continue // foreign files are left alone and unlisted
		}
		p := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if !fi.Mode().IsRegular() {
			continue // links, junctions and directories named like logs
		}
		byName[e.Name()] = File{Name: e.Name(), Size: fi.Size(), Path: p}
		names = append(names, e.Name())
	}
	sortLogNames(names)
	files := make([]File, 0, len(names))
	for i := len(names) - 1; i >= 0; i-- {
		files = append(files, byName[names[i]])
	}
	return files, nil
}

// ReadHeader returns the header record of the log at path: the first
// "# {...}" line within the first 16 KiB. Logs written before the
// header existed, or unreadable files, return an error.
func ReadHeader(path string) (Header, error) {
	var h Header
	f, err := os.Open(path)
	if err != nil {
		return h, err
	}
	defer f.Close()
	buf := make([]byte, 16<<10)
	n, _ := f.Read(buf)
	for _, line := range strings.Split(string(buf[:n]), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "# {") {
			err := json.Unmarshal([]byte(line[2:]), &h)
			return h, err
		}
		if line == "--- output ---" {
			break
		}
	}
	return h, errors.New("runlogs: no header record")
}
