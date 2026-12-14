// Read-only parsing of away.log and its rotated siblings (away.log.1..3)
// for `away list -v` (decision D43). This file never writes anything.
package log

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RunStats is the log-derived view of one job's runs: the duration of the
// newest completed run (run_end minus run_start of the newest matching
// pair; HasDuration false when no pair exists) and the total number of
// completed runs in the retained logs.
type RunStats struct {
	HasDuration bool
	Duration    time.Duration
	Runs        int
}

// runLineTime parses the log timestamp format written by Logger.Log:
// local wall-clock time with UTC offset ("2006-01-02T15:04:05.000-07:00").
// RFC3339Nano also accepts the legacy UTC format
// ("2006-01-02T15:04:05.000Z") still found in retained rotations written
// before the offset format, so one parse covers both.
func runLineTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// LogDirExists reports whether any away.log file (current or rotated)
// exists in dir. Missing data means absent, never zeroed (D43).
func LogDirExists(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "away.log")); err == nil {
		return true
	}
	for i := 1; i <= DefaultKeep; i++ {
		if _, err := os.Stat(filepath.Join(dir, "away.log."+string(rune('0'+i)))); err == nil {
			return true
		}
	}
	return false
}

// ParseRunStats reads away.log and its rotated siblings (oldest first:
// away.log.3 .. away.log.1, then away.log) and returns per-id run stats.
// Missing files are skipped silently; the result only reflects what is
// retained on disk (older runs rotate away).
func ParseRunStats(dir string) (map[string]RunStats, error) {
	stats := map[string]*RunStats{}
	pending := map[string]time.Time{}
	if dir == "" {
		return map[string]RunStats{}, nil
	}
	names := []string{
		filepath.Join(dir, "away.log."+itoa(DefaultKeep)),
		filepath.Join(dir, "away.log.2"),
		filepath.Join(dir, "away.log.1"),
		filepath.Join(dir, "away.log"),
	}
	for _, name := range names {
		f, err := os.Open(name) //nolint:gosec // path is built from fixed names
		if err != nil {
			continue // missing rotated file: fine
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parseRunLine(stats, pending, sc.Text())
		}
		f.Close()
	}
	out := make(map[string]RunStats, len(stats))
	for id, st := range stats {
		out[id] = *st
	}
	return out, nil
}

// parseRunLine parses one log line into stats/pending. Split out of
// parseRunLines so ParseRunStats keeps the pending-start state per call.
func parseRunLine(stats map[string]*RunStats, pending map[string]time.Time, line string) {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return
	}
	ts, ok := runLineTime(parts[0])
	if !ok {
		return
	}
	event := parts[1]
	if event != "run_start" && event != "run_end" {
		return
	}
	var id string
	for _, f := range parts[2:] {
		if strings.HasPrefix(f, "id=") {
			id = strings.TrimPrefix(f, "id=")
			break
		}
	}
	if id == "" {
		return
	}
	st := stats[id]
	if st == nil {
		if event == "run_start" {
			// An unpaired run_start is not a completed run: never
			// invent an entry for it (D43).
			pending[id] = ts
			return
		}
		st = &RunStats{}
		stats[id] = st
	}
	if event == "run_end" {
		st.Runs++
		if start, has := pending[id]; has && ts.After(start) {
			st.Duration = ts.Sub(start)
			st.HasDuration = true
		}
		delete(pending, id)
	} else {
		pending[id] = ts
	}
}

// TickVersion reports the version recorded by the newest tick_start line
// in away.log and its rotations ("away=<version>", empty when that line
// carries none, as older builds logged no version), and whether any
// tick_start line exists at all. The version is what `away status` uses
// to show which build the scheduled task actually ran: a stale installed
// binary is what silently stops run logs.
func TickVersion(dir string) (version string, found bool) {
	if dir == "" {
		return "", false
	}
	names := []string{
		filepath.Join(dir, "away.log."+itoa(DefaultKeep)),
		filepath.Join(dir, "away.log.2"),
		filepath.Join(dir, "away.log.1"),
		filepath.Join(dir, "away.log"),
	}
	for _, name := range names {
		f, err := os.Open(name) //nolint:gosec // path is built from fixed names
		if err != nil {
			continue // missing rotated file: fine
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) < 2 || parts[1] != "tick_start" {
				continue
			}
			found = true
			version = ""
			for _, p := range parts[2:] {
				if v, ok := strings.CutPrefix(p, "away="); ok {
					version = v
					break
				}
			}
		}
		f.Close()
	}
	return version, found
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
