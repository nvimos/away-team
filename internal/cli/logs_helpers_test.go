package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/pathutil"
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
	code := Main(Config{StateDir: state, Stdout: &out, Stderr: &errw, Args: args})
	return code, out.String(), errw.String()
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

// wantLogGroups renders the pinned log-listing bytes for the given
// job-id -> "<filename>  <bytes>  <dir-basename>  <target>" lines:
// one line per file with the id first, ids sorted, no header line.
func wantLogGroups(groups map[string][]string) string {
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	for _, id := range ids {
		for _, line := range groups[id] {
			b.WriteString(id + "  " + line + "\n")
		}
	}
	return b.String()
}

// logsDirLine is the stderr logs-root line both log listings print.
func logsDirLine(state string) string {
	return "logs dir: " + pathutil.ToReport(filepath.Join(state, "logs")) + "\n"
}
