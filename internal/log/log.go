// Package log implements the away.log appender (decision D13): one line per
// event — "<ISO timestamp> <event> id=<id> k=v ...", local wall-clock time
// with the machine's UTC offset at that instant (e.g. +01:00) — with
// size-based rotation at ~1 MB keeping 3 rotated files (away.log.1 .. away.log.3).
//
// It satisfies the frozen job.Logger seam. Writes are best effort: a logging
// failure never fails the caller; rotation happens before the write when the
// current file has reached MaxBytes.
package log

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"away/internal/job"
)

// Defaults: rotate at ~1 MB, keep 3 rotated files (D13).
const (
	DefaultMaxBytes = 1 << 20
	DefaultKeep     = 3
)

// Logger appends structured events to <dir>/away.log with rotation.
// A zero-value Logger is not usable; construct with New.
type Logger struct {
	// Dir is the directory holding away.log.
	Dir string
	// MaxBytes is the rotation threshold; <= 0 means DefaultMaxBytes.
	MaxBytes int64
	// Keep is the number of rotated files kept; <= 0 means DefaultKeep.
	Keep int
	// Now overrides the timestamp source (tests). Nil means time.Now; the
	// instant is rendered in time.Local.
	Now func() time.Time

	mu sync.Mutex
}

// New returns a Logger writing to dir/away.log with the default rotation
// settings.
func New(dir string) *Logger {
	return &Logger{Dir: dir}
}

// Log implements job.Logger. One line per event, timestamp first, id omitted
// when empty. Never panics and never returns an error to the caller.
func (l *Logger) Log(event, id string, kv ...job.KV) {
	if l == nil || l.Dir == "" {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", l.now().In(time.Local).Format("2006-01-02T15:04:05.000-07:00"), event)
	if id != "" {
		fmt.Fprintf(&b, " id=%s", id)
	}
	for _, pair := range kv {
		fmt.Fprintf(&b, " %s=%s", pair.Key, pair.Value)
	}
	b.WriteByte('\n')

	l.mu.Lock()
	defer l.mu.Unlock()
	path := filepath.Join(l.Dir, "away.log")
	if err := l.rotateIfNeeded(path); err != nil {
		return // best effort: keep trying to append even if rotation failed
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(b.String())
}

func (l *Logger) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Logger) maxBytes() int64 {
	if l.MaxBytes > 0 {
		return l.MaxBytes
	}
	return DefaultMaxBytes
}

func (l *Logger) keep() int {
	if l.Keep > 0 {
		return l.Keep
	}
	return DefaultKeep
}

// rotateIfNeeded shifts away.log -> away.log.1 -> ... -> away.log.N (dropping
// the oldest) when the current file has reached the size threshold.
func (l *Logger) rotateIfNeeded(path string) error {
	st, err := os.Stat(path)
	if err != nil || st.Size() < l.maxBytes() {
		return nil // missing or still small: nothing to do
	}
	oldest := filepath.Join(l.Dir, fmt.Sprintf("away.log.%d", l.keep()))
	_ = os.Remove(oldest)
	for i := l.keep() - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", path, i), fmt.Sprintf("%s.%d", path, i+1))
	}
	return os.Rename(path, path+".1")
}
