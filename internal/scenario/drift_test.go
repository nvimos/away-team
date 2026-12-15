package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"away/internal/job"
)

type driftScheduler struct {
	exists bool
	exe    string
}

func (d driftScheduler) Enable() error  { return nil }
func (d driftScheduler) Disable() error { return nil }
func (d driftScheduler) Status() (job.TaskStatus, error) {
	return job.TaskStatus{Exists: d.exists, Enabled: true}, nil
}
func (d driftScheduler) RegisteredExe() string { return d.exe }

// TASK-368 scenario 12: each drift between task, tick version, store schema
// and locks produces one warning in `away list`/`away info`; none when all
// agree.
func TestScenarioDriftWarnings(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("all agree", func(t *testing.T) {
		s := New(t)
		s.Version = "v1.0.0-dev-gNEW"
		s.Scheduler = driftScheduler{exists: true, exe: self}
		if err := os.WriteFile(filepath.Join(s.State, "away.log"),
			[]byte("2026-12-16T03:00:00.000Z tick_start pid=1 away=v1.0.0-dev-gNEW\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, out, _ := s.CLI("list")
		_, info, _ := s.CLI("info")
		for _, text := range []string{out, info} {
			if strings.Contains(text, "warning:") {
				t.Fatalf("unexpected warning:\n%s", text)
			}
		}
	})

	t.Run("task runs another away", func(t *testing.T) {
		s := New(t)
		other := filepath.Join(s.Root, "old-away.exe")
		if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		s.Scheduler = driftScheduler{exists: true, exe: other}
		want := "warning: task runs another away: " + filepath.ToSlash(other)
		_, out, _ := s.CLI("list")
		if !strings.Contains(out, want) {
			t.Fatalf("list:\n%s", out)
		}
		_, info, _ := s.CLI("info")
		if !strings.Contains(info, want) {
			t.Fatalf("info:\n%s", info)
		}
	})

	t.Run("last tick older build", func(t *testing.T) {
		s := New(t)
		s.Version = "v1.0.0-dev-gNEW"
		s.Scheduler = driftScheduler{exists: false}
		if err := os.WriteFile(filepath.Join(s.State, "away.log"),
			[]byte("2026-12-16T03:00:00.000Z tick_start pid=1 away=v1.0.0-dev-gOLD\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, out, _ := s.CLI("list")
		if !strings.Contains(out, "warning: the last tick ran away v1.0.0-dev-gOLD") {
			t.Fatalf("list:\n%s", out)
		}
	})

	t.Run("store schema newer", func(t *testing.T) {
		s := New(t)
		s.Scheduler = driftScheduler{exists: false}
		if err := os.WriteFile(filepath.Join(s.State, "jobs.json"),
			[]byte(`{"schema_version":2,"jobs":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		_, out, _ := s.CLI("list")
		if !strings.Contains(out, "warning: job store schema_version 2 is newer") {
			t.Fatalf("list:\n%s", out)
		}
	})

	t.Run("leftover dead pid lock", func(t *testing.T) {
		s := New(t)
		s.Scheduler = driftScheduler{exists: false}
		if err := os.WriteFile(filepath.Join(s.State, "tick.lock.pid"), []byte("999999"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, out, _ := s.CLI("list")
		if !strings.Contains(out, "warning: leftover lock file tick.lock from dead pid 999999") {
			t.Fatalf("list:\n%s", out)
		}
	})
}
