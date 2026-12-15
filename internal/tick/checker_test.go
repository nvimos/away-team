package tick

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/runner"
)

// fakeRunByTarget builds a RunFunc answering per target and recording the
// targets it was asked to run.
func fakeRunByTarget(answers map[string]runner.RunResult, called *[]string) RunFunc {
	return func(_ context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
		*called = append(*called, j.Target)
		if sink != nil {
			_, _ = io.WriteString(sink, "output of "+j.Target+"\n")
		}
		return answers[j.Target], nil
	}
}

func unknownRun() runner.RunResult { return runner.RunResult{Remaining: "unknown"} }

func TestWithCheckerAdoptsCheckerLine(t *testing.T) {
	t.Parallel()
	var called []string
	n := 7
	run := fakeRunByTarget(map[string]runner.RunResult{
		"chk": {Remaining: "yes", Count: &n, Tail: []string{"remaining work = yes [count=7]"}},
	}, &called)
	var sink bytes.Buffer
	j := job.Job{ID: "ab", Target: "work", Checker: "chk", Vars: map[string]string{"x": "1"}}
	var events []string
	got := withChecker(context.Background(), run, j, &sink, unknownRun(),
		func(ev, _ string, _ ...job.KV) { events = append(events, ev) })
	if got.Remaining != "yes" || got.Count == nil || *got.Count != 7 {
		t.Fatalf("result = %s/%v, want yes/7 from the checker", got.Remaining, got.Count)
	}
	if len(called) != 1 || called[0] != "chk" {
		t.Fatalf("runs = %v, want only the checker", called)
	}
	if !strings.Contains(sink.String(), "--- checker ---\noutput of chk") {
		t.Fatalf("run log lacks the checker marker and output: %q", sink.String())
	}
	if len(events) != 0 {
		t.Fatalf("events = %v, want none when the checker answered", events)
	}
}

func TestWithCheckerNeitherLineLogsNoStatusLine(t *testing.T) {
	t.Parallel()
	var called []string
	run := fakeRunByTarget(map[string]runner.RunResult{"chk": unknownRun()}, &called)
	j := job.Job{ID: "ab", Target: "work", Checker: "chk"}
	var tried string
	got := withChecker(context.Background(), run, j, nil, unknownRun(),
		func(ev, _ string, kv ...job.KV) {
			if ev == "no-status-line" {
				tried = kv[0].Value
			}
		})
	if got.Remaining != "unknown" {
		t.Fatalf("remaining = %s, want unknown (job stays scheduled)", got.Remaining)
	}
	if tried != "work,chk" {
		t.Fatalf("targets tried = %q, want work,chk", tried)
	}
}

func TestWithCheckerSkipsWhenMainHasLineOrNoChecker(t *testing.T) {
	t.Parallel()
	var called []string
	run := fakeRunByTarget(nil, &called)
	main := runner.RunResult{Remaining: "no"}
	got := withChecker(context.Background(), run, job.Job{Target: "work", Checker: "chk"}, nil, main, nil)
	if got.Remaining != "no" || len(called) != 0 {
		t.Fatalf("checker ran despite a valid main line (called %v)", called)
	}
	var events []string
	got = withChecker(context.Background(), run, job.Job{ID: "ab", Target: "work"}, nil, unknownRun(),
		func(ev, _ string, _ ...job.KV) { events = append(events, ev) })
	if got.Remaining != "unknown" || len(called) != 0 || len(events) != 1 {
		t.Fatalf("no-checker case: called %v events %v", called, events)
	}
	failed := runner.RunResult{Remaining: "unknown", ExitCode: 2}
	withChecker(context.Background(), run, job.Job{Target: "work", Checker: "chk"}, nil, failed, nil)
	if len(called) != 0 {
		t.Fatalf("checker ran after a failed main run: %v", called)
	}
}
