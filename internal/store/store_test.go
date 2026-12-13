// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"away/internal/dur"
	"away/internal/job"
)

var baseTime = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

type fakeLogger struct {
	mu     sync.Mutex
	events []string
	kvs    []string
}

func (l *fakeLogger) Log(event, id string, kv ...job.KV) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event+" id="+id)
	for _, p := range kv {
		l.kvs = append(l.kvs, p.Key+"="+p.Value)
	}
}

func (l *fakeLogger) hasEvent(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.events {
		if strings.HasPrefix(e, name+" ") || e == name {
			return true
		}
	}
	return false
}

func (l *fakeLogger) hasKV(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, kv := range l.kvs {
		if kv == s {
			return true
		}
	}
	return false
}

func sampleJob(id string) job.Job {
	return job.Job{
		ID:      id,
		Dir:     `C:\work\proj`,
		Target:  "all",
		Vars:    map[string]string{"FOO": "bar"},
		MaxRun:  dur.Duration{Seconds: 1200},
		State:   job.StateActive,
		Created: baseTime,
	}
}

func jobsEqual(t *testing.T, want, got []job.Job) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("job count %d, want %d (%v)", len(got), len(want), got)
	}
	byID := map[string]job.Job{}
	for _, j := range got {
		byID[j.ID] = j
	}
	for _, w := range want {
		g, ok := byID[w.ID]
		if !ok {
			t.Fatalf("missing job %s in %v", w.ID, got)
		}
		if !reflect.DeepEqual(w, g) {
			t.Errorf("job %s mismatch:\n got %+v\nwant %+v", w.ID, g, w)
		}
	}
}

func TestSaveLoadRoundTripAndBak(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	jobs := []job.Job{sampleJob("abcdef"), sampleJob("123abc")}
	jobs[1].Target = "build"
	if err := s.Save(jobs); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.jobsPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"schema_version": 1`) {
		t.Errorf("schema_version missing in file:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"max_run": "20m"`) {
		t.Errorf("max_run should marshal as duration string:\n%s", raw)
	}
	bak, err := os.ReadFile(s.bakPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(bak) != string(raw) {
		t.Error(".bak should equal last-good main file after Save")
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	jobsEqual(t, jobs, got)
	// No temp leftovers.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp leftover %s", e.Name())
		}
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	got, err := s.Load()
	if err != nil || len(got) != 0 {
		t.Errorf("Load missing = %v, %v", got, err)
	}
}

func TestCorruptQuarantineRestore(t *testing.T) {
	dir := t.TempDir()
	lg := &fakeLogger{}
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}, Logger: lg}
	jobs := []job.Job{sampleJob("abcdef")}
	if err := s.Save(jobs); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.jobsPath(), []byte("{not json!!"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	jobsEqual(t, jobs, got)
	bad, _ := filepath.Glob(filepath.Join(dir, "jobs.json.bad-*"))
	if len(bad) != 1 {
		t.Errorf("quarantined files = %v, want 1", bad)
	}
	if !lg.hasEvent("store_restored") || !lg.hasEvent("store_quarantined") {
		t.Errorf("restore not logged loudly: %v", lg.events)
	}
	// Main file healed: second load clean, no new quarantine.
	got2, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	jobsEqual(t, jobs, got2)
	bad2, _ := filepath.Glob(filepath.Join(dir, "jobs.json.bad-*"))
	if len(bad2) != 1 {
		t.Errorf("second load quarantined again: %v", bad2)
	}
}

func TestCorruptNoBackupErrors(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	if err := s.Save([]job.Job{sampleJob("abcdef")}); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(s.bakPath())
	if err := os.WriteFile(s.jobsPath(), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("Load corrupt-without-backup succeeded")
	}
	bad, _ := filepath.Glob(filepath.Join(dir, "jobs.json.bad-*"))
	if len(bad) != 1 {
		t.Errorf("bad file not preserved: %v", bad)
	}
}

func TestSchemaMismatchRefused(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	raw := `{"schema_version": 99, "jobs": []}`
	if err := os.WriteFile(s.jobsPath(), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Load()
	if err == nil || !strings.Contains(err.Error(), "schema_version") {
		t.Fatalf("schema 99 Load err = %v", err)
	}
	after, _ := os.ReadFile(s.jobsPath())
	if string(after) != raw {
		t.Error("schema-mismatch file must be left untouched (no quarantine-restore)")
	}
	bad, _ := filepath.Glob(filepath.Join(dir, "jobs.json.bad-*"))
	if len(bad) != 0 {
		t.Errorf("schema mismatch quarantined: %v", bad)
	}
	// Missing version and bare array are refusals too.
	for _, content := range []string{`{"jobs": []}`, `[]`} {
		_ = os.WriteFile(s.jobsPath(), []byte(content), 0o644)
		if _, err := s.Load(); err == nil {
			t.Errorf("Load(%s) succeeded, want schema refusal", content)
		}
	}
}

func TestRenameRetryThenSuccess(t *testing.T) {
	dir := t.TempDir()
	attempts := 0
	var sleeps []time.Duration
	s := &Store{
		Dir:        dir,
		Clock:      &fakeClock{baseTime},
		RetryDelay: 7 * time.Millisecond,
		Sleep:      func(d time.Duration) { sleeps = append(sleeps, d) },
		Rename: func(o, n string) error {
			attempts++
			if attempts <= 2 {
				return errors.New("sharing violation (injected)")
			}
			return os.Rename(o, n)
		},
	}
	if err := s.Save([]job.Job{sampleJob("abcdef")}); err != nil {
		t.Fatal(err)
	}
	// 2 injected failures + main success + .bak success.
	if attempts != 4 {
		t.Errorf("rename attempts = %d, want 4 (2 fails + main + .bak)", attempts)
	}
	if len(sleeps) != 2 || sleeps[0] != 7*time.Millisecond || sleeps[1] != 7*time.Millisecond {
		t.Errorf("retry sleeps = %v, want [7ms 7ms]", sleeps)
	}
}

func TestRenameAlwaysFailsKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	good := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	orig := []job.Job{sampleJob("abcdef")}
	if err := good.Save(orig); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	var sleeps []time.Duration
	bad := &Store{
		Dir:        dir,
		Clock:      &fakeClock{baseTime},
		RetryDelay: 7 * time.Millisecond,
		Sleep:      func(d time.Duration) { sleeps = append(sleeps, d) },
		Rename: func(o, n string) error {
			attempts++
			return errors.New("denied (injected)")
		},
	}
	err := bad.Save([]job.Job{sampleJob("ffffff")})
	if err == nil {
		t.Fatal("Save with always-failing rename succeeded")
	}
	if attempts != 6 {
		t.Errorf("attempts = %d, want 6 (1 + 5 retries)", attempts)
	}
	if len(sleeps) != 5 {
		t.Errorf("sleeps = %d, want 5", len(sleeps))
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp leftover after failed rename: %s", e.Name())
		}
	}
	got, err := good.Load()
	if err != nil {
		t.Fatal(err)
	}
	jobsEqual(t, orig, got) // original preserved
}

func TestAddIdempotentAndNormalization(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	j := sampleJob("")
	j.Dir = "/c/Work"
	j.State = job.StateStalled
	j.Vars = map[string]string{"FOO": "bar", "DRY": "1"}
	first, added, err := s.Add(j)
	if err != nil {
		t.Fatal(err)
	}
	if !added || first.Dir != `C:\Work` {
		t.Fatalf("first Add = %+v added=%v dir=%q", first, added, first.Dir)
	}
	if _, hasDry := first.Vars["DRY"]; hasDry {
		t.Error("DRY stored")
	}
	// Same identity via different spelling/casing, changed ui/maxrun.
	j2 := first
	j2.Dir = `c:\work\`
	j2.State = job.StateActive
	j2.UI = true
	j2.MaxRun = dur.Duration{Seconds: 300}
	j2.Vars = map[string]string{"FOO": "bar"}
	second, added, err := s.Add(j2)
	if err != nil {
		t.Fatal(err)
	}
	if added {
		t.Error("re-add reported added=true")
	}
	if second.ID != first.ID {
		t.Errorf("re-add id changed: %s vs %s", second.ID, first.ID)
	}
	if second.State != job.StateStalled {
		t.Errorf("re-add must keep state, got %s", second.State)
	}
	if !second.UI || second.MaxRun.Seconds != 300 {
		t.Errorf("re-add must update ui/max_run: %+v", second)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("jobs after re-add = %d, want 1", len(got))
	}
}

func TestConcurrentAdds(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, LockTimeout: 15 * time.Second, RetryDelay: time.Millisecond}
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			j := sampleJob("")
			j.Target = fmt.Sprintf("t%d", i)
			if _, _, err := s.Add(j); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 16 {
		t.Fatalf("concurrent adds lost updates: %d jobs, want 16", len(got))
	}
	ids := map[string]bool{}
	for _, j := range got {
		if ids[j.ID] {
			t.Errorf("duplicate id %s", j.ID)
		}
		ids[j.ID] = true
	}
}

func TestUpdateAndTx(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	if err := s.Update(func(cur []job.Job) ([]job.Job, error) {
		return append(cur, sampleJob("a1b2c3")), nil
	}); err != nil {
		t.Fatal(err)
	}
	err := s.WithLock(func(tx *Tx) error {
		cur, err := tx.Load()
		if err != nil {
			return err
		}
		if len(cur) != 1 {
			return fmt.Errorf("tx load %d jobs", len(cur))
		}
		cur[0].Target = "changed"
		return tx.Save(cur)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load()
	if len(got) != 1 || got[0].Target != "changed" {
		t.Errorf("after tx = %+v", got)
	}
	// fn error aborts without saving.
	err = s.Update(func(cur []job.Job) ([]job.Job, error) {
		return nil, errors.New("abort")
	})
	if err == nil {
		t.Error("Update fn error swallowed")
	}
	got, _ = s.Load()
	if got[0].Target != "changed" {
		t.Error("aborted Update mutated store")
	}
}

func TestCapRejectedKeepsNewest100(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	var jobs []job.Job
	for i := 0; i < 105; i++ {
		j := sampleJob(fmt.Sprintf("r%05d", i))
		j.State = job.StateRejected
		j.Created = baseTime.Add(time.Duration(i) * time.Hour)
		jobs = append(jobs, j)
	}
	keep := sampleJob("activekeep")
	jobs = append(jobs, keep)
	if err := s.Save(jobs); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load()
	ids := map[string]bool{}
	for _, j := range got {
		ids[j.ID] = true
	}
	if len(got) != 101 {
		t.Fatalf("count = %d, want 101 (100 rejected + 1 active)", len(got))
	}
	for i := 0; i < 5; i++ {
		if ids[fmt.Sprintf("r%05d", i)] {
			t.Errorf("oldest rejected r%05d should have been capped", i)
		}
	}
	if !ids["r00104"] || !ids["activekeep"] {
		t.Error("newest rejected / active missing after cap")
	}
}

func TestLegacyDurationFormsLoad(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir}
	raw := `{"schema_version":1,"jobs":[{"id":"abc123","dir":"C:\\w","target":"all","vars":{},"ui":false,"max_run":{"Seconds":1200},"state":"active","created":"2026-12-12T10:00:00Z"},{"id":"def456","dir":"C:\\w","target":"b","vars":{},"ui":false,"max_run":300,"state":"active","created":"2026-12-12T10:00:00Z"}]}`
	if err := os.WriteFile(s.jobsPath(), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].MaxRun.Seconds != 1200 || got[1].MaxRun.Seconds != 300 {
		t.Errorf("legacy durations = %+v", got)
	}
}

func TestFindByIDOrPrefix(t *testing.T) {
	jobs := []job.Job{{ID: "abcdef"}, {ID: "abc123"}, {ID: "abd000"}}
	if got, err := FindByIDOrPrefix(jobs, "abcdef"); err != nil || len(got) != 1 {
		t.Errorf("exact = %v %v", got, err)
	}
	if got, err := FindByIDOrPrefix(jobs, "abc1"); err != nil || len(got) != 1 || got[0].ID != "abc123" {
		t.Errorf("prefix = %v %v", got, err)
	}
	if _, err := FindByIDOrPrefix(jobs, "abc"); err == nil {
		t.Error("ambiguous prefix accepted")
	}
	if _, err := FindByIDOrPrefix(jobs, "zzz"); err == nil {
		t.Error("missing prefix accepted")
	}
	if _, err := FindByIDOrPrefix(jobs, ""); err == nil {
		t.Error("empty prefix accepted")
	}
}

func TestApplyState(t *testing.T) {
	j := sampleJob("x")
	ApplyState(&j, baseTime)
	if j.Finished != nil {
		t.Error("non-terminal set Finished")
	}
	j.State = job.StateDone
	ApplyState(&j, baseTime)
	if j.Finished == nil || !j.Finished.Equal(baseTime) {
		t.Errorf("terminal Finished = %v", j.Finished)
	}
	// Second call must not move Finished.
	ApplyState(&j, baseTime.Add(time.Hour))
	if !j.Finished.Equal(baseTime) {
		t.Error("Finished moved on repeat ApplyState")
	}
	j.State = job.StateActive
	ApplyState(&j, baseTime)
	if j.Finished != nil {
		t.Error("resume did not clear Finished")
	}
}

func TestDeleteRemovesMatchingAndKeepsOthers(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Clock: &fakeClock{baseTime}}
	a, b, c := sampleJob("aaa111"), sampleJob("bbb222"), sampleJob("ccc333")
	a.State, c.State = job.StateRejected, job.StateRejected
	b.Target = "build"
	c.Target = "test"
	if _, _, err := s.Add(a); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Add(b); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Add(c); err != nil {
		t.Fatal(err)
	}
	removed, err := s.Delete(func(j job.Job) bool { return j.State == job.StateRejected })
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed %d jobs, want 2 (%v)", len(removed), removed)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].State != job.StateActive {
		t.Fatalf("survivor set = %v, want one active job", got)
	}
	// Deleting again removes nothing (no error, empty result).
	removed, err = s.Delete(func(j job.Job) bool { return j.State == job.StateRejected })
	if err != nil || len(removed) != 0 {
		t.Errorf("second Delete = %v, %v", removed, err)
	}
	if got, _ := s.Load(); len(got) != 1 {
		t.Errorf("Delete broke survivors: %v", got)
	}
}

func TestDeleteNilMatchIsError(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if _, err := s.Delete(nil); err == nil {
		t.Error("Delete(nil) should error")
	}
}
