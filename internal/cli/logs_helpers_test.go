package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runlogs"
	"away/internal/store"
)

// logsState resolves the state dir the way the CLI does (LOCALAPPDATA).
func logsState(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", base)
	return filepath.Join(base, "away")
}

// logsCall runs one away invocation against the given state dir.
func logsCall(t *testing.T, state string, args ...string) (int, string, string) {
	t.Helper()
	var out, errw bytes.Buffer
	code := Main(Config{StateDir: state, Stdout: &out, Stderr: &errw, Args: args,
		Now: func() time.Time { return logsNow }})
	return code, out.String(), errw.String()
}

// logsNow is the fixed clock of logsCall: 30 s past a minute, so an
// age from a minute stamp equals the age from the file's seconds-stamp
// for files stamped in their minute's first 30 s.
var logsNow = time.Date(2026, 12, 15, 0, 0, 30, 0, time.UTC)

// logLine is one expected log-listing row; key is the colour key.
type logLine struct {
	id, stamp, bytes, base, target, key, path string
}

// wantLogTable renders the expected listing independently of
// formatRunRows: header "id start age bytes dir target path", age from
// the minute stamp against logsNow, age/bytes/dir right-aligned, only
// id coloured at level.
func wantLogTable(level colorLevel, lines []logLine) string {
	rows := [][]string{{"id", "start", "age", "bytes", "dir", "target", "path"}}
	for _, l := range lines {
		start, err := time.Parse("2006-01-02-1504", l.stamp)
		age := "-"
		if err == nil {
			d := logsNow.Sub(start)
			switch {
			case d < time.Minute:
				age = fmt.Sprintf("%ds ago", int(d.Seconds()))
			case d < time.Hour:
				age = fmt.Sprintf("%dm ago", int(d.Minutes()))
			default:
				age = fmt.Sprintf("%dh ago", int(d.Hours()))
			}
		}
		rows = append(rows, []string{l.id, l.stamp, age, l.bytes, l.base, l.target, l.path})
	}
	w := make([]int, 7)
	for _, r := range rows {
		for i, c := range r {
			w[i] = max(w[i], len(c))
		}
	}
	right := []bool{false, false, true, true, true, false, false}
	var b strings.Builder
	for ri, r := range rows {
		for i, c := range r {
			if i > 0 {
				b.WriteString("  ")
			}
			pad := strings.Repeat(" ", w[i]-len(c))
			if ri > 0 && i == 0 {
				c = colorizeDir(level, lines[ri-1].key, c)
			}
			if right[i] {
				b.WriteString(pad + c)
			} else if i == len(r)-1 {
				b.WriteString(c)
			} else {
				b.WriteString(c + pad)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// addFailingJob adds a job whose make target always fails, printing a
// marker line first.
func addFailingJob(t *testing.T, state string) job.Job {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("work:\n\t@echo boom-marker\n\t@exit 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: dir, Target: "work"})
	if err != nil {
		t.Fatal(err)
	}
	return added
}

// writeRunLog fabricates one retained log file under
// <state>/logs/<jobID>/.
func writeRunLog(t *testing.T, state, jobID, name, body string) {
	t.Helper()
	dir := filepath.Join(state, "logs", jobID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// addStateJob adds one store job in dir+state and returns it.
// Same-folder jobs need distinct targets or Add revives the same job.
func addStateJob(t *testing.T, state, dir string, st job.State, target string) job.Job {
	t.Helper()
	store := &store.Store{Dir: state}
	j, _, err := store.Add(job.Job{Dir: dir, Target: target, State: st})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// logPath is the expected path column for one retained log file, home
// as ~.
func logPath(t *testing.T, state, jobID, name string) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	return tildeDir(filepath.Join(state, "logs", jobID, name), home)
}

// wantLogGroups renders the pinned log-listing bytes for the given
// job-id -> "<stamp>  <bytes>  <dir-basename>  <target>" lines as a
// plain wantLogTable: one row per file, ids sorted. The path column is
// derived from the retained files on disk in runlogs order.
func wantLogGroups(state string, groups map[string][]string) string {
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	home, _ := os.UserHomeDir()
	var lines []logLine
	for _, id := range ids {
		files, _ := runlogs.ListJob(state, id)
		for i, line := range groups[id] {
			f := strings.Split(line, "  ")
			p := ""
			// ListJob is newest first; the listing is oldest first.
			if k := len(files) - 1 - i; k >= 0 {
				p = tildeDir(files[k].Path, home)
			}
			lines = append(lines, logLine{id: id, stamp: f[0], bytes: f[1], base: f[2], target: f[3], path: p})
		}
	}
	return wantLogTable(colorNone, lines)
}

// logsDirLine is the stderr logs-root line both log listings used to
// print; TASK-370 moved the path into every row and dropped the line.
func logsDirLine(state string) string {
	return ""
}
