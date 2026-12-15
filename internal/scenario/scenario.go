// Package scenario is the test-only scenario harness for away
// (openspec away-scenario-sim, TASK-357). One Sim owns a temp store, a
// temp job folder and a fake clock, idle source and power checker.
// CLI commands run in-process through cli.Main, a tick step runs
// tick.Run, and a scripted fake make answers both admission checks and
// job runs without starting a process.
package scenario

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"away/internal/cli"
	"away/internal/job"
	"away/internal/runner"
	"away/internal/store"
	"away/internal/tick"
)

// Clock is a settable fake clock.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock starts at start (UTC).
func NewClock(start time.Time) *Clock {
	return &Clock{now: start.UTC()}
}

// Now returns the fake current time in UTC.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t.UTC()
	c.mu.Unlock()
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// Idle is a settable fake IdleSource.
type Idle struct {
	mu   sync.Mutex
	last time.Time
}

// LastRealInput implements job.IdleSource.
func (i *Idle) LastRealInput() time.Time {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.last
}

// Set sets the last real-input time.
func (i *Idle) Set(t time.Time) {
	i.mu.Lock()
	i.last = t
	i.mu.Unlock()
}

// Power is a settable fake PowerChecker.
type Power struct {
	mu     sync.Mutex
	status job.PowerStatus
	err    error
}

// Status implements job.PowerChecker.
func (p *Power) Status() (job.PowerStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status, p.err
}

// Set sets the returned power status (clears any error).
func (p *Power) Set(s job.PowerStatus) {
	p.mu.Lock()
	p.status, p.err = s, nil
	p.mu.Unlock()
}

// SetError makes Status return err.
func (p *Power) SetError(err error) {
	p.mu.Lock()
	p.err = err
	p.mu.Unlock()
}

// Event is one captured log line.
type Event struct {
	Event string
	ID    string
	KV    []job.KV
}

// Log is an in-memory job.Logger that records events in order.
type Log struct {
	mu     sync.Mutex
	events []Event
}

// Log implements job.Logger.
func (l *Log) Log(event, id string, kv ...job.KV) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, Event{Event: event, ID: id, KV: append([]job.KV(nil), kv...)})
}

// Events returns a copy of the captured events.
func (l *Log) Events() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Event(nil), l.events...)
}

// Count reports how many times event was logged for id ("" = any id).
func (l *Log) Count(event, id string) int {
	n := 0
	for _, e := range l.Events() {
		if e.Event == event && (id == "" || e.ID == id) {
			n++
		}
	}
	return n
}

// Sim is one in-process scenario world: a temp state dir, a temp job
// folder, fake seams and a scripted fake make.
type Sim struct {
	T         testing.TB
	Root      string
	State     string
	Folder    string
	Clock     *Clock
	Idle      *Idle
	Power     *Power
	Log       *Log
	Targets   map[string]bool
	Scheduler job.Scheduler
	Version   string

	makePath string
	runner   func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error)

	mu      sync.Mutex
	runs    map[string]int    // job target -> invocations
	scripts map[string][]Step // job target -> scripted fake make calls
	calls   []Call            // fake make run calls in order
}

// Call is one recorded fake make run: the target invoked and the job's
// vars (a copy, safe to read after the run).
type Call struct {
	Target string
	Vars   map[string]string
}

// Step is one scripted fake make invocation for a target: the output
// lines it prints, its exit code and failure/kill fields.
type Step struct {
	Lines    []string
	Exit     int
	KilledBy string
	Err      error
	// Die simulates the run process dying mid-recipe: partial output is
	// flushed, the crash marker is left with a dead pid, and no footer
	// is written.
	Die bool
}

type simKilled struct{}

// Script installs a per-target scripted fake make: one Step per call,
// consumed in order. A call after the last step fails the scenario.
func (s *Sim) Script(target string, steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scripts == nil {
		s.scripts = map[string][]Step{}
	}
	s.scripts[target] = append([]Step(nil), steps...)
}

// baseTime is the fixed fake-clock start (a UTC winter afternoon).
var baseTime = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// New builds a Sim with a valid Makefile, a config.toml pointing the
// make tool at a dummy file (never executed), an idle source one hour in
// the past and an on-AC power status.
func New(t testing.TB) *Sim {
	t.Helper()
	root := t.TempDir()
	s := &Sim{
		T:       t,
		Root:    root,
		State:   filepath.Join(root, "state"),
		Folder:  filepath.Join(root, "job"),
		Clock:   NewClock(baseTime),
		Idle:    &Idle{},
		Power:   &Power{},
		Log:     &Log{},
		Targets: map[string]bool{},
		runs:    map[string]int{},
	}
	s.Idle.Set(baseTime.Add(-time.Hour))
	s.Power.Set(job.PowerStatus{OnAC: true, Percent: 100})
	for _, d := range []string{s.State, s.Folder} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("scenario: mkdir %s: %v", d, err)
		}
	}
	// The fake make path only needs to exist for toolpaths lookups; the
	// fake MakeRunner and tick Runner never execute it. The test binary
	// itself is an existing file, so no dummy file is created.
	if exe, err := os.Executable(); err == nil {
		s.makePath = exe
	} else {
		t.Fatalf("scenario: executable path: %v", err)
	}
	s.AddMakeTarget("all")
	s.SetRunner(func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
		return runner.RunResult{ExitCode: 0, Remaining: "no"}, nil
	})
	return s
}

// AddMakeTarget appends a target rule to the scenario Makefile and
// records it for the fake MakeRunner.
func (s *Sim) AddMakeTarget(name string) {
	s.T.Helper()
	s.Targets[name] = true
	f, err := os.OpenFile(filepath.Join(s.Folder, "Makefile"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.T.Fatalf("scenario: open Makefile: %v", err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s:\n\t@echo \"remaining work = yes [count=1]\"\n", name); err != nil {
		s.T.Fatalf("scenario: write Makefile: %v", err)
	}
}

// SetRunner installs the fake job runner used by tick steps.
func (s *Sim) SetRunner(fn func(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error)) {
	s.mu.Lock()
	s.runner = fn
	s.mu.Unlock()
}

// Runs reports how many times a job with target ran.
func (s *Sim) Runs(target string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[target]
}

// Calls returns the fake make run calls recorded so far, in order.
func (s *Sim) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// ExpectCalls fails unless the recorded run calls match targets (in
// order); extra args are ignored.
func (s *Sim) ExpectCalls(targets ...string) []Call {
	s.T.Helper()
	calls := s.Calls()
	if len(calls) != len(targets) {
		s.T.Fatalf("scenario: run calls = %v, want targets %v", calls, targets)
	}
	for i, want := range targets {
		if calls[i].Target != want {
			s.T.Fatalf("scenario: call %d target = %q, want %q", i, calls[i].Target, want)
		}
	}
	return calls
}

// MakeRunner returns the admission fake make runner for cli.Config.
func (s *Sim) MakeRunner() *fakeMakeRunner { return &fakeMakeRunner{s: s} }

// CLI runs one CLI invocation in-process with the scenario's state dir
// and job folder (as WorkDir, so no process chdir is needed and
// scenarios can run in parallel).
func (s *Sim) CLI(args ...string) (int, string, string) {
	s.T.Helper()
	var out, errw bytes.Buffer
	sched := s.Scheduler
	if sched == nil {
		sched = stubScheduler{}
	}
	cfg := cli.Config{
		StateDir:   s.State,
		WorkDir:    s.Folder,
		Stdout:     &out,
		Stderr:     &errw,
		Args:       args,
		Now:        s.Clock.Now,
		Scheduler:  sched,
		Version:    s.Version,
		MakeRunner: s.MakeRunner(),
		SeedRunner: s.seedRun,
		ToolConfig: map[string][]string{"make": {s.makePath}},
		Alive:      func(int, int64) bool { return false },
	}
	code := cli.Main(cfg)
	return code, out.String(), errw.String()
}

// MustCLI runs a CLI command and fails the test on a nonzero exit.
func (s *Sim) MustCLI(args ...string) string {
	s.T.Helper()
	code, out, errw := s.CLI(args...)
	if code != 0 {
		s.T.Fatalf("scenario: away %s exit %d\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), code, out, errw)
	}
	return out
}

// Add runs `away add` for target with extra args and returns the new or
// updated job id (the last token of stdout).
func (s *Sim) Add(target string, extra ...string) string {
	s.T.Helper()
	args := append([]string{"add", target}, extra...)
	out := s.MustCLI(args...)
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if isID(line) {
			return line
		}
	}
	s.T.Fatalf("scenario: no job id in add output:\n%s", out)
	return ""
}

var idRe = regexp.MustCompile(`^[0-9a-z]+$`)

func isID(s string) bool { return idRe.MatchString(s) }

// Tick runs one tick.Run supervisor session over the scenario store.
// A Step{Die: true} simulates the run process dying and is recovered
// here (the store marker stays behind for the next tick/list to detect).
func (s *Sim) Tick() {
	s.T.Helper()
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(simKilled); ok {
				return
			}
			panic(r)
		}
	}()
	st := &store.Store{Dir: s.State}
	opts := tick.Options{
		Store:       st,
		Runner:      s.tickRun,
		Idle:        s.Idle,
		Power:       s.Power,
		Log:         s.Log,
		Now:         s.Clock.Now,
		SettleDelay: time.Nanosecond,
		ToolConfig:  map[string][]string{"make": {s.makePath}},
		ToolLookup:  func(string) string { return s.makePath },
		Away:        "sim",
	}
	if err := tick.Run(context.Background(), opts); err != nil {
		s.T.Fatalf("scenario: tick.Run: %v", err)
	}
}

var statusLineRe = regexp.MustCompile(`(?i)^\s*remaining work\s*=\s*(yes|no)\s*(?:,?\s*\[?\s*count\s*=\s*(\d+)\s*\]?)?\s*$`)

func (s *Sim) tickRun(ctx context.Context, j job.Job, sink io.Writer) (runner.RunResult, error) {
	vars := make(map[string]string, len(j.Vars))
	for k, v := range j.Vars {
		vars[k] = v
	}
	s.mu.Lock()
	s.runs[j.Target]++
	s.calls = append(s.calls, Call{Target: j.Target, Vars: vars})
	steps, scripted := s.scripts[j.Target]
	if scripted {
		if len(steps) == 0 {
			s.mu.Unlock()
			return runner.RunResult{}, fmt.Errorf("scenario: scripted fake make for target %q ran out of steps", j.Target)
		}
		step := steps[0]
		s.scripts[j.Target] = steps[1:]
		s.mu.Unlock()
		if step.Die {
			return s.dieMidRun(j, step, sink)
		}
		return s.runStep(j.Target, step, sink)
	}
	fn := s.runner
	s.mu.Unlock()
	if fn == nil {
		return runner.RunResult{ExitCode: 0, Remaining: "no"}, nil
	}
	return fn(ctx, j, sink)
}

// dieMidRun writes partial output, leaves the crash marker with a dead
// pid (the in-process sim cannot kill the test process) and unwinds
// tick.Run via panic, which Tick recovers as the simulated death.
func (s *Sim) dieMidRun(j job.Job, step Step, sink io.Writer) (runner.RunResult, error) {
	for _, line := range step.Lines {
		if sink != nil {
			_, _ = io.WriteString(sink, line+"\n")
		}
	}
	if f, ok := sink.(interface{ Flush() }); ok && f != nil {
		f.Flush()
	}
	if c, ok := sink.(interface{ CloseUnfinished() error }); ok && c != nil {
		_ = c.CloseUnfinished()
	}
	now := s.Clock.Now()
	_ = (&store.Store{Dir: s.State}).Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID == j.ID {
				t := now
				cur[i].RunningSince = &t
				cur[i].RunPID = deadSimPID
			}
		}
		return cur, nil
	})
	panic(simKilled{})
}

// deadSimPID is a pid that no live process will hold (the reaper tests
// the recorded pid liveness).
const deadSimPID = 2147483647

// runStep turns one scripted fake make call into a runner.RunResult,
// parsing the status line from its output lines and writing them to the
// run-log sink, as the real runner would.
func (s *Sim) runStep(target string, step Step, sink io.Writer) (runner.RunResult, error) {
	for _, line := range step.Lines {
		if sink != nil {
			_, _ = io.WriteString(sink, line+"\n")
		}
	}
	if step.Err != nil {
		return runner.RunResult{}, step.Err
	}
	res := runner.RunResult{
		ExitCode:  step.Exit,
		Remaining: "unknown",
		KilledBy:  step.KilledBy,
		Killed:    step.KilledBy != "",
	}
	for _, line := range step.Lines {
		if m := statusLineRe.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			res.Remaining = strings.ToLower(m[1])
			if m[2] != "" {
				if n, err := strconv.Atoi(m[2]); err == nil {
					res.Count = &n
				} else {
					res.Count = nil
				}
			} else {
				res.Count = nil
			}
		}
	}
	if len(step.Lines) > 10 {
		res.Tail = append([]string(nil), step.Lines[len(step.Lines)-10:]...)
	} else {
		res.Tail = append([]string(nil), step.Lines...)
	}
	return res, nil
}

// seedRun answers add's remaining/checker seeding run with a fixed
// status line (never a process).
func (s *Sim) seedRun(_ context.Context, opts runner.Options) (runner.RunResult, error) {
	n := 0
	return runner.RunResult{
		ExitCode:  0,
		Remaining: "yes",
		Count:     &n,
		Tail:      []string{fmt.Sprintf("remaining work = yes [count=%d]", n)},
	}, nil
}

// ResolveID resolves an id or unique prefix to the full stored job id.
func (s *Sim) ResolveID(id string) string {
	s.T.Helper()
	jobs := s.Jobs()
	var hit string
	for _, j := range jobs {
		if j.ID == id {
			return j.ID
		}
		if len(id) > 0 && len(j.ID) >= len(id) && j.ID[:len(id)] == id {
			if hit != "" {
				s.T.Fatalf("scenario: id %q is ambiguous", id)
			}
			hit = j.ID
		}
	}
	if hit == "" {
		s.T.Fatalf("scenario: job %s not in store", id)
	}
	return hit
}

// Job returns the stored record for id (exact or unique prefix).
func (s *Sim) Job(id string) job.Job {
	s.T.Helper()
	full := s.ResolveID(id)
	for _, j := range s.Jobs() {
		if j.ID == full {
			return j
		}
	}
	s.T.Fatalf("scenario: job %s not in store", id)
	return job.Job{}
}

// Jobs returns all stored records.
func (s *Sim) Jobs() []job.Job {
	s.T.Helper()
	jobs, err := (&store.Store{Dir: s.State}).Load()
	if err != nil {
		s.T.Fatalf("scenario: load store: %v", err)
	}
	return jobs
}

// ExpectState fails unless the job is in want state.
func (s *Sim) ExpectState(id string, want job.State) {
	s.T.Helper()
	if got := s.Job(id); got.State != want {
		s.T.Fatalf("scenario: job %s state = %s, want %s (reason %q)", id, got.State, want, got.Reason)
	}
}

// ExpectReason fails unless the job's reason equals want.
func (s *Sim) ExpectReason(id, want string) {
	s.T.Helper()
	if got := s.Job(id); got.Reason != want {
		s.T.Fatalf("scenario: job %s reason = %q, want %q", id, got.Reason, want)
	}
}

// ExpectCount fails unless the job's last_count matches want (nil = no
// count).
func (s *Sim) ExpectCount(id string, want *int) {
	s.T.Helper()
	got := s.Job(id).LastCount
	if want == nil {
		if got != nil {
			s.T.Fatalf("scenario: job %s count = %d, want none", id, *got)
		}
		return
	}
	if got == nil || *got != *want {
		s.T.Fatalf("scenario: job %s count = %v, want %d", id, got, *want)
	}
}

// ExpectRuns fails unless the target ran want times.
func (s *Sim) ExpectRuns(target string, want int) {
	s.T.Helper()
	if got := s.Runs(target); got != want {
		s.T.Fatalf("scenario: target %s ran %d times, want %d", target, got, want)
	}
}

// ExpectLog fails unless event was logged for id at least once ("" id =
// any id).
func (s *Sim) ExpectLog(event, id string) Event {
	s.T.Helper()
	if id != "" {
		id = s.ResolveID(id)
	}
	for _, e := range s.Log.Events() {
		if e.Event == event && (id == "" || e.ID == id) {
			return e
		}
	}
	s.T.Fatalf("scenario: log event %q for id %q not found; have %v", event, id, s.Log.Events())
	return Event{}
}

// ExpectNoLog fails if event was logged for id.
func (s *Sim) ExpectNoLog(event, id string) {
	s.T.Helper()
	if id != "" {
		id = s.ResolveID(id)
	}
	if n := s.Log.Count(event, id); n > 0 {
		s.T.Fatalf("scenario: log event %q for id %q present %d times, want none", event, id, n)
	}
}

// Int returns a pointer to n (for ExpectCount).
func Int(n int) *int { return &n }

// fakeMakeRunner answers the admission make checks from the recorded
// targets without starting a process.
type fakeMakeRunner struct{ s *Sim }

func (f *fakeMakeRunner) Run(_ context.Context, _ string, _ string, args ...string) (string, string, int, error) {
	var names []string
	for _, a := range args {
		if t, ok := strings.CutPrefix(a, "away_check="); ok {
			names = append(names, t)
		}
	}
	if len(names) == 0 {
		// Status-line dry run: make all known targets look like they
		// print the status line, so admission needs no checker run.
		for name := range f.s.Targets {
			names = append(names, name)
		}
	}
	var b strings.Builder
	b.WriteString("# Files\n\n")
	for _, name := range names {
		if !f.s.Targets[name] {
			continue
		}
		fmt.Fprintf(&b, "%s:\n#  recipe to execute (from 'Makefile', line 1):\n\t@echo \"remaining work = yes [count=1]\"\n\n", name)
	}
	b.WriteString("# files hash-table stats:\n")
	return b.String(), "", 2, nil
}

// stubScheduler is a no-op job.Scheduler for CLI commands that never
// touch Task Scheduler in scenarios (enable/disable are out of scope).
type stubScheduler struct{}

func (stubScheduler) Enable() error  { return errors.New("sim: scheduler not available") }
func (stubScheduler) Disable() error { return errors.New("sim: scheduler not available") }
func (stubScheduler) Status() (job.TaskStatus, error) {
	return job.TaskStatus{}, errors.New("sim: scheduler not available")
}
