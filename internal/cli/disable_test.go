package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/store"
	"away/internal/terminate"
	"away/internal/tick"
)

// D60: disable writes the persistent stop request and enable clears it;
// disable changes no job.
func TestDisableEnableStopRequestLifecycle(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	jobDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(jobDir, "Makefile"), []byte("all:\n\t@echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := &store.Store{Dir: state}
	added, _, err := st.Add(job.Job{Dir: jobDir, Target: "all", State: job.StateActive})
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{StateDir: state, Scheduler: stubScheduler{}}
	code, out, errw := runMain(cfg, "disable")
	if code != ExitOK {
		t.Fatalf("disable exit %d, stderr %q", code, errw.String())
	}
	if !strings.Contains(out.String(), "disabled") {
		t.Fatalf("disable output = %q", out.String())
	}
	if !tick.DisableRequested(state) {
		t.Fatal("disable did not write the persistent stop request")
	}
	after, err := os.ReadFile(filepath.Join(state, "jobs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("disable changed jobs.json:\nbefore %s\nafter  %s", before, after)
	}
	jobs, err := st.Load()
	if err != nil || len(jobs) != 1 || jobs[0].ID != added.ID || jobs[0].State != job.StateActive {
		t.Fatalf("jobs after disable = %+v, %v; want unchanged active job", jobs, err)
	}

	code, _, errw = runMain(cfg, "enable")
	if code != ExitOK {
		t.Fatalf("enable exit %d, stderr %q", code, errw.String())
	}
	if tick.DisableRequested(state) {
		t.Fatal("enable did not clear the disable stop request")
	}
}

func TestDisableSchedulerErrorLeavesNoRequest(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, _, _ := runMain(Config{StateDir: state, Scheduler: failingScheduler{}}, "disable")
	if code != ExitRejected {
		t.Fatalf("disable with failing scheduler exit %d, want %d", code, ExitRejected)
	}
	if tick.DisableRequested(state) {
		t.Fatal("failed disable wrote a stop request")
	}
}

// writeTickWorker writes a live registry entry for the current test
// process as a tick-all supervisor running jobID.
func writeTickWorker(t *testing.T, state string, jobID string) int {
	t.Helper()
	pid := os.Getpid()
	dir := terminate.ProcsDir(state)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := terminate.Entry{
		PID:     pid,
		Event:   "test-event",
		Command: "tick-all",
		Start:   time.Now().UTC(),
		Created: 0,
		JobID:   jobID,
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d-0", pid)), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return pid
}

// status and info show a disabled task with no next run time and the
// ticker finishing its in-flight job while disabled.
func TestStatusInfoShowDisabledTickerStopping(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	now := time.Now()
	future := now.Add(time.Hour)
	past := now.Add(-time.Minute)
	sched := stubScheduler{status: job.TaskStatus{
		Exists:  true,
		Enabled: false,
		LastRun: &past,
		NextRun: &future,
	}}
	if err := tick.RequestDisable(state); err != nil {
		t.Fatal(err)
	}
	pid := writeTickWorker(t, state, "job123")
	wantTicker := fmt.Sprintf("ticker: stopping after job123 (pid %d)", pid)
	futureStamp := future.Local().Format("2006-01-02 15:04:05")

	code, out, errw := runMain(Config{StateDir: state, Scheduler: sched}, "status")
	if code != ExitOK {
		t.Fatalf("status exit %d, stderr %q", code, errw.String())
	}
	status := out.String()
	for _, want := range []string{"task: disabled", "next run -", wantTicker} {
		if !strings.Contains(status, want) {
			t.Errorf("status missing %q:\n%s", want, status)
		}
	}
	if strings.Contains(status, futureStamp) {
		t.Errorf("disabled status must not show a next run time (%s):\n%s", futureStamp, status)
	}

	code, out, errw = runMain(Config{StateDir: state, Scheduler: sched}, "info")
	if code != ExitOK {
		t.Fatalf("info exit %d, stderr %q", code, errw.String())
	}
	info := out.String()
	for _, want := range []string{"task  disabled", wantTicker} {
		if !strings.Contains(info, want) {
			t.Errorf("info missing %q:\n%s", want, info)
		}
	}

	// Without the stop request the ticker line is not reported.
	if err := tick.ClearDisable(state); err != nil {
		t.Fatal(err)
	}
	_, out, _ = runMain(Config{StateDir: state, Scheduler: sched}, "status")
	if strings.Contains(out.String(), "ticker:") {
		t.Errorf("status showed ticker without a disable request:\n%s", out.String())
	}
	_, out, _ = runMain(Config{StateDir: state, Scheduler: sched}, "info")
	if strings.Contains(out.String(), "ticker:") {
		t.Errorf("info showed ticker without a disable request:\n%s", out.String())
	}
}

func TestDisableHelpMentionsStoppingTickers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"disable", "--help"}, []string{"stop tick supervisors", "not\n            interrupted", "status and info show the ticker"}},
		{[]string{"-hhh"}, []string{"stop tick supervisors"}},
	}
	for _, tc := range cases {
		code, out, errw := runMainArgs(t, tc.args)
		if code != ExitOK {
			t.Fatalf("%v: exit %d, stderr %q", tc.args, code, errw)
		}
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%v help missing %q:\n%s", tc.args, want, out)
			}
		}
	}
}
