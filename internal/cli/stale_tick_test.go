package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// seedLog adds job and writes one complete run log for it whose footer
// ends at footerEnd (the value a run that finished then would record).
func seedLog(t *testing.T, footerEnd string) (*store.Store, job.Job) {
	t.Helper()
	st := &store.Store{Dir: t.TempDir()}
	j, _, err := st.Add(job.Job{Dir: t.TempDir(), Target: "all"})
	if err != nil {
		t.Fatal(err)
	}
	rel := "logs/" + j.ID + "/20261213T200439.849Z.log"
	abs := filepath.Join(st.Dir, "logs", j.ID, "20261213T200439.849Z.log")
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# away run log v1\n# {\"job\":\"" + j.ID + "\"}\n--- output ---\n" +
		"done in 0m 47s\n--- end ---\n" +
		"# {\"end\":\"" + footerEnd + "\",\"duration_ms\":52344,\"exit\":0,\"remaining\":\"yes\",\"bytes_cut\":0}\n"
	if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(jobs []job.Job) ([]job.Job, error) {
		jobs[0].LastRunLog = rel
		return jobs, nil
	}); err != nil {
		t.Fatal(err)
	}
	return st, j
}

// A newest file that is an older run must not pass for the latest one: when
// the job's last run left no log, say so after the file (the incident that
// showed a successful log for a failed job).
func TestLogsNewestFileIsNotLatestRun(t *testing.T) {
	t.Parallel()
	lastRun := time.Date(2026, 12, 13, 22, 18, 10, 166577500, time.UTC)
	for _, tc := range []struct {
		name      string
		footerEnd string
		wantNote  bool
	}{
		{"stale file", "20261213T200559.764Z", true},
		{"file is the last run", "20261213T221810.166Z", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, j := seedLog(t, tc.footerEnd)
			if err := st.Update(func(jobs []job.Job) ([]job.Job, error) {
				jobs[0].LastRun = &lastRun
				jobs[0].State = job.StateFailed
				jobs[0].Reason = "exit code 2"
				return jobs, nil
			}); err != nil {
				t.Fatal(err)
			}
			cfg := Config{StateDir: st.Dir, Scheduler: stubScheduler{exe: `C:\old\away.exe`}}
			code, out, errw := runMain(cfg, "logs", j.ID)
			if code != ExitOK || errw.Len() != 0 {
				t.Fatalf("code %d err %q", code, errw.String())
			}
			if !strings.Contains(out.String(), "done in 0m 47s") {
				t.Errorf("log body missing:\n%s", out.String())
			}
			got := strings.Contains(out.String(), "has no run log")
			if got != tc.wantNote {
				t.Fatalf("note present = %v, want %v:\n%s", got, tc.wantNote, out.String())
			}
			if !tc.wantNote {
				return
			}
			for _, want := range []string{
				"the latest run " + lastRun.Local().Format("2006-01-02 15:04:05") + " (failed, exit code 2)",
				"task runs another away: C:/old/away.exe",
			} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output lacks %q:\n%s", want, out.String())
				}
			}
		})
	}
}

// status names the build the scheduled task last ticked with and warns when
// it is not this one: that stale installed binary is what leaves no logs.
func TestStatusNamesStaleTickVersion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logLine := "2026-12-13T23:18:08.847+01:00 tick_start pid=1 away=v1.0.0-dev-gOLD\n"
	if err := os.WriteFile(filepath.Join(dir, "away.log"), []byte(logLine), 0o644); err != nil {
		t.Fatal(err)
	}
	s := stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}}
	_, out, _ := runMain(Config{StateDir: dir, Scheduler: s, Version: "v1.0.0-dev-gNEW"}, "status")
	want := "the last tick ran away v1.0.0-dev-gOLD (this build is v1.0.0-dev-gNEW)"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("status:\n%s", out.String())
	}

	// The same build is reported plainly, without the warning.
	_, out, _ = runMain(Config{StateDir: dir, Scheduler: s, Version: "v1.0.0-dev-gOLD"}, "status")
	if !strings.Contains(out.String(), "last tick: away v1.0.0-dev-gOLD") ||
		strings.Contains(out.String(), "make install") {
		t.Fatalf("status:\n%s", out.String())
	}
}
