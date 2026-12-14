// Run-log tests (run-logs proposal): every run through runOne writes one
// log file, the footer records the real outcome (battery kills keep
// their cause, a bogus make records its error), and a logging failure
// never fails the run.
package tick

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"away/internal/job"
	"away/internal/runner"
)

// readLog reads the log files a test run wrote (the supervisor may loop
// several cycles): every one must carry a footer, and their concatenation
// is returned.
func readLog(t *testing.T, stDir, id string) string {
	t.Helper()
	dir := filepath.Join(stDir, "logs", id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read log dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatalf("no log for %s", id)
	}
	var all strings.Builder
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read log: %v", err)
		}
		if !strings.Contains(string(data), "--- end ---\n# {\"end\":") {
			t.Fatalf("%s has no footer:\n%s", e.Name(), data)
		}
		all.Write(data)
	}
	return all.String()
}

// echoRunner writes into the sink and returns a completed outcome.
func echoRunner(line string, out runner.RunResult) RunFunc {
	return func(_ context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
		if sink != nil {
			_, _ = sink.Write([]byte(line))
		}
		return out, nil
	}
}

// TestRunLogWrittenAndFooterRecordsOutcome pins the happy path: the sink
// receives the output, the file lands under <state>/logs/<id>, footer
// fields carry the outcome, and last_run_log stores the state-relative
// path.
func TestRunLogWrittenAndFooterRecordsOutcome(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "runlog1")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{SettleDelay: time.Millisecond,
		Store:  st,
		Idle:   FakeIdleSource{},
		Runner: echoRunner("make says hi\n", res(0, "yes", intp(7), "")),
		Infra:  map[string]int{},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	log := readLog(t, st.Dir, j.ID)
	if !strings.Contains(log, "make says hi\n") {
		t.Fatalf("body lost:\n%s", log)
	}
	if !strings.HasPrefix(log, "# away run log v1\n# {\"job\":\"") {
		t.Fatalf("header wrong:\n%s", log)
	}
	if !strings.Contains(log, `"target":"all"`) || !strings.Contains(log, `"dir":`) {
		t.Fatalf("header fields missing:\n%s", log)
	}
	if strings.Contains(log, `"path":`) {
		t.Fatalf("header still records the parent PATH:\n%s", log)
	}
	if !strings.Contains(log, `"exit":0`) || !strings.Contains(log, `"remaining":"yes"`) || !strings.Contains(log, `"bytes_cut":0`) {
		t.Fatalf("footer fields missing:\n%s", log)
	}
	got := findJob(t, st, j.ID)
	if got.LastRunLog == "" || !strings.HasPrefix(filepath.ToSlash(got.LastRunLog), "logs/"+j.ID+"/") {
		t.Fatalf("last_run_log = %q, want a state-relative logs/<id>/ path", got.LastRunLog)
	}
}

// TestRunLogHeaderRecordsResolvedTools pins TASK-331 at the tick seam:
// the header carries the slash-separated resolved make/sh paths the
// injected resolver was given (fake paths, no real filesystem), a
// resolver miss omits that field instead of failing the run, and no
// parent PATH is recorded.
func TestRunLogHeaderRecordsResolvedTools(t *testing.T) {
	t.Parallel()
	makePath := filepath.Join("fakebin", "make.exe")
	shPath := filepath.Join("fakebin", "sh.exe")
	cases := []struct {
		name   string
		sh     string
		wantSh bool
	}{
		{name: "both resolved", sh: shPath, wantSh: true},
		{name: "sh miss omitted", sh: "", wantSh: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			j := activeJob(t, "runlogtools")
			st, stored := newTestStore(t, j)
			j = stored[0]
			var called []string
			opts := Options{SettleDelay: time.Millisecond,
				Store:  st,
				Idle:   FakeIdleSource{},
				Runner: echoRunner("tools hi\n", res(0, "no", nil, "")),
				Infra:  map[string]int{},
				ToolLookup: func(tool string) string {
					called = append(called, tool)
					switch tool {
					case "make":
						return makePath
					case "sh":
						return tc.sh
					}
					return ""
				},
			}
			if err := Run(context.Background(), opts); err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := strings.Join(called, ","); got != "make,sh" {
				t.Fatalf("resolver asked for %q, want make,sh", got)
			}
			log := readLog(t, st.Dir, j.ID)
			if !strings.Contains(log, `"make":"`+filepath.ToSlash(makePath)+`"`) {
				t.Fatalf("header must carry the resolved make path:\n%s", log)
			}
			if tc.wantSh && !strings.Contains(log, `"sh":"`+filepath.ToSlash(shPath)+`"`) {
				t.Fatalf("header must carry the resolved sh path:\n%s", log)
			}
			if !tc.wantSh && strings.Contains(log, `"sh":`) {
				t.Fatalf("unresolved sh must be omitted:\n%s", log)
			}
			if strings.Contains(log, `"path":`) {
				t.Fatalf("header still records the parent PATH:\n%s", log)
			}
		})
	}
}

// TestRunLogBatteryStopShowsCause pins that the footer is written after
// the outcome is decided: a battery stop shows killed_by=battery.
func TestRunLogBatteryStopShowsCause(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "runlogbat")
	st, stored := newTestStore(t, j)
	j = stored[0]
	opts := Options{
		Store:       st,
		Idle:        FakeIdleSource{},
		Power:       &lowAfterStart{},
		StopPoll:    10 * time.Millisecond,
		Runner:      blockRunner(nil),
		Infra:       map[string]int{},
		SettleDelay: time.Millisecond,
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	log := readLog(t, st.Dir, j.ID)
	if !strings.Contains(log, `"killed_by":"battery"`) {
		t.Fatalf("footer must show the battery stop:\n%s", log)
	}
}

// TestRunLogBogusMakeLeavesError pins that a run which could not start
// still records the error in the footer (and away is not misled).
func TestRunLogBogusMakeLeavesError(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "runlogbad")
	st, stored := newTestStore(t, j)
	j = stored[0]
	boom := errors.New("runner: run did not start: exec: no make")
	opts := Options{SettleDelay: time.Millisecond,
		Store: st,
		Idle:  FakeIdleSource{},
		Runner: func(context.Context, job.Job, io.Writer) (runner.RunResult, error) {
			return runner.RunResult{ExitCode: -1, Remaining: "unknown"}, boom
		},
		Infra: map[string]int{},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	log := readLog(t, st.Dir, j.ID)
	if !strings.Contains(log, `"exit":-1`) || !strings.Contains(log, `"error":"runner: run did not start: exec: no make"`) {
		t.Fatalf("footer must record the start error:\n%s", log)
	}
}

// TestRunLogFailureNeverFailsRun pins the logging-error rule: when the
// log cannot be created (logs/ is a file), the run still happens, the
// warning fires once, last_error is untouched by logging, and
// last_run_log stays empty.
func TestRunLogFailureNeverFailsRun(t *testing.T) {
	t.Parallel()
	j := activeJob(t, "runlogerr")
	st, stored := newTestStore(t, j)
	j = stored[0]
	// A file where logs/ must live: MkdirAll fails, Start errors.
	if err := os.WriteFile(filepath.Join(st.Dir, "logs"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warned []string
	var mu sync.Mutex
	opts := Options{SettleDelay: time.Millisecond,
		Store: st,
		Idle:  FakeIdleSource{},
		Runner: func(_ context.Context, _ job.Job, _ io.Writer) (runner.RunResult, error) {
			return res(0, "no", nil, ""), nil
		},
		Infra: map[string]int{},
		Warn: func(msg string) {
			mu.Lock()
			defer mu.Unlock()
			warned = append(warned, msg)
		},
	}
	if err := Run(context.Background(), opts); err != nil {
		t.Fatalf("a logging error must never fail the run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(warned) != 1 || !strings.Contains(warned[0], "run log") {
		t.Fatalf("want exactly one run-log warning, got %q", warned)
	}
	got := findJob(t, st, j.ID)
	if got.LastRunLog != "" {
		t.Fatalf("last_run_log = %q, want empty", got.LastRunLog)
	}
	if got.LastError != "" || got.State != job.StateDone {
		t.Fatalf("logging must not touch last_error/state: %+v", got)
	}
}
