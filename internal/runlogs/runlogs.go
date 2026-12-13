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
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Tunables. MaxFilesPerJob caps how many log files one job keeps (owner
// decision on the reviewer's 20-50 counter-proposal: the files stay
// readable on disk); after creating one, the oldest by name are deleted.
const (
	MaxBytes       = 8 << 20 // 8 MiB of body per file before the cut
	TailBytes      = 64 << 10
	MaxFilesPerJob = 6942
)

// nameRe matches exactly the log file names this package writes:
// <UTC start, 20261213T114808.455Z>[-N].log. Pruning and retention touch
// only regular files matching it.
var nameRe = regexp.MustCompile(`^\d{8}T\d{6}\.\d{3}Z(-\d+)?\.log$`)

// Header is the fixed header record (one JSON object, frozen field order).
type Header struct {
	Job    string            `json:"job"`
	Target string            `json:"target"`
	Vars   map[string]string `json:"vars"`
	Dir    string            `json:"dir"`
	Argv   []string          `json:"argv"`
	Start  string            `json:"start"`
	PID    int               `json:"pid"`
	Away   string            `json:"away"`
	Path   string            `json:"path"` // the parent PATH; nothing else from the environment
}

// Outcome is the fixed footer record (one JSON object, frozen field order).
type Outcome struct {
	End        string `json:"end"`
	DurationMs int64  `json:"duration_ms"`
	Exit       int    `json:"exit"`
	KilledBy   string `json:"killed_by,omitempty"`
	Remaining  string `json:"remaining"`
	Error      string `json:"error,omitempty"`
	BytesCut   int64  `json:"bytes_cut"`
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
	f   *os.File
	rel string

	maxBytes  int64
	tailBytes int

	n        int64  // body bytes written before the cut
	cut      bool   // the body cap was reached
	tail     []byte // last tailBytes of the discarded overflow
	bytesCut int64  // bytes discarded beyond the cap

	startErr error // deferred write failure (reported by Finish)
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
	if h.Path == "" {
		h.Path = os.Getenv("PATH")
	}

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
		return nil, "", rerr
	}
	if err := enforceRetention(dir, opts.maxFiles(), filepath.Base(f.Name())); err != nil {
		// Retention is best-effort: a failed deletion must not cost the
		// run its log. Note it in the file itself is wrong; drop it.
		_ = err
	}

	hj, err := json.Marshal(h)
	if err != nil {
		_ = f.Close()
		return nil, "", fmt.Errorf("runlogs: header: %w", err)
	}
	w := &Writer{f: f, rel: rel, maxBytes: opts.maxBytes(), tailBytes: opts.tailBytes()}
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
		name = filepath.Join(dir, fmt.Sprintf("%s-%d.log", strings.TrimSuffix(base, ".log"), i))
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

// Rel returns the log path relative to the state dir (the last_run_log
// value).
func (w *Writer) Rel() string { return w.rel }

// Write appends body bytes. Past the cap it discards into the retained
// tail (the last tailBytes of the overflow); it never returns an error,
// so a logging problem can never fail the run.
func (w *Writer) Write(p []byte) (int, error) {
	if w.startErr != nil {
		return len(p), nil
	}
	if w.cut {
		w.feedTail(p)
		return len(p), nil
	}
	room := w.maxBytes - w.n
	if int64(len(p)) <= room {
		if _, err := w.f.Write(p); err != nil {
			w.startErr = err
			return len(p), nil
		}
		w.n += int64(len(p))
		return len(p), nil
	}
	head := p[:room]
	if _, err := w.f.Write(head); err != nil {
		w.startErr = err
		return len(p), nil
	}
	w.n = w.maxBytes
	w.cut = true
	rest := p[room:]
	w.bytesCut += int64(len(rest))
	w.feedTail(rest)
	return len(p), nil
}

// feedTail retains the last tailBytes of the discarded overflow.
func (w *Writer) feedTail(p []byte) {
	w.tail = append(w.tail, p...)
	if over := len(w.tail) - w.tailBytes; over > 0 {
		w.tail = w.tail[over:]
	}
}

// Finish writes the cut (when the cap was hit), the end marker and the
// footer, then closes the file. It is called after the outcome is decided,
// so battery and idle stops record their real cause.
func (w *Writer) Finish(o Outcome) error {
	o.BytesCut = w.bytesCut // the writer owns the cut count
	defer func() { _ = w.f.Close() }()
	if w.startErr != nil {
		return fmt.Errorf("runlogs: %w", w.startErr)
	}
	if w.cut {
		if _, err := fmt.Fprintf(w.f, "# cut: %d bytes discarded; the last %d bytes follow\n", w.bytesCut, len(w.tail)); err != nil {
			return fmt.Errorf("runlogs: cut line: %w", err)
		}
		if _, err := w.f.Write(w.tail); err != nil {
			return fmt.Errorf("runlogs: tail: %w", err)
		}
	}
	if _, err := fmt.Fprint(w.f, "--- end ---\n"); err != nil {
		return fmt.Errorf("runlogs: end marker: %w", err)
	}
	fj, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("runlogs: footer: %w", err)
	}
	if _, err := fmt.Fprintf(w.f, "# %s\n", fj); err != nil {
		return fmt.Errorf("runlogs: footer: %w", err)
	}
	return nil
}

// enforceRetention keeps at most max files matching the name pattern in
// dir, deleting the oldest by name. keepName (the file just created) is
// never deleted.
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
	sort.Strings(names) // names are fixed-width UTC stamps: name order is age order
	excess := len(names) - max
	for i := 0; i < len(names) && excess > 0; i++ {
		if names[i] == keepName {
			continue // never the file just created
		}
		if err := os.Remove(filepath.Join(dir, names[i])); err == nil {
			excess--
		}
	}
	return nil
}

// JobPrune reports one job's prune outcome.
type JobPrune struct {
	JobID   string
	Removed int
}

// Prune keeps the keep newest files of every job under <stateDir>/logs
// (including jobs no longer in the store) and reports one entry per job
// that lost files. Only regular files matching the name pattern one level
// under logs/ are touched; links and junctions are skipped; a file already
// gone is ignored.
func Prune(stateDir string, keep int) ([]JobPrune, error) {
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
			continue // a vanished job dir is not an error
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
		sort.Strings(names)
		removed := 0
		for _, n := range names[:len(names)-keep] {
			if err := os.Remove(filepath.Join(dir, n)); err == nil || os.IsNotExist(err) {
				removed++
			}
		}
		if removed > 0 {
			report = append(report, JobPrune{JobID: jd.Name(), Removed: removed})
		}
	}
	return report, nil
}
