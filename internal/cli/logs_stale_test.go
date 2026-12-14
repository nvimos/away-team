package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
)

// A job that ran without a log says what is known about the run, and names
// the scheduled binary when it is another one (D54).
func TestLogsRanWithoutLog(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ran := time.Date(2026, 12, 13, 14, 33, 9, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		lastRun *time.Time
		exe     string
		want    []string
		notWant string
	}{
		{"never ran", nil, `C:\old\away.exe`, []string{"it has not run yet"}, "another away"},
		{"ran, other binary", &ran, `C:\old\away.exe`,
			[]string{"failed, exit code 2", "task runs another away: C:/old/away.exe", "away enable"}, "not run yet"},
		{"ran, same binary", &ran, self, []string{"failed, exit code 2"}, "another away"},
		{"ran, unknown binary", &ran, "", []string{"failed, exit code 2"}, "another away"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &store.Store{Dir: t.TempDir()}
			j, _, err := st.Add(job.Job{Dir: t.TempDir(), Target: "all"})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Update(func(jobs []job.Job) ([]job.Job, error) {
				jobs[0].LastRun = tc.lastRun
				jobs[0].State = job.StateFailed
				jobs[0].Reason = "exit code 2"
				return jobs, nil
			}); err != nil {
				t.Fatal(err)
			}
			code, out, errw := runMain(Config{StateDir: st.Dir, Scheduler: stubScheduler{exe: tc.exe}}, "logs", j.ID)
			if code != ExitOK || errw.Len() != 0 {
				t.Fatalf("code %d err %q", code, errw.String())
			}
			for _, w := range append(tc.want, "no run log recorded for "+j.ID) {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
			if strings.Contains(out.String(), tc.notWant) {
				t.Errorf("output has %q:\n%s", tc.notWant, out.String())
			}
		})
	}
}

func TestStatusNamesOtherExe(t *testing.T) {
	t.Parallel()
	s := stubScheduler{status: job.TaskStatus{Exists: true, Enabled: true}, exe: `C:\old\away.exe`}
	_, out, _ := runMain(Config{StateDir: t.TempDir(), Scheduler: s}, "status")
	if !strings.Contains(out.String(), "task runs another away: C:/old/away.exe") {
		t.Fatalf("status:\n%s", out.String())
	}
}
