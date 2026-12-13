package log

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"away/internal/job"
)

func TestLogAppendsLocalOffsetLines(t *testing.T) {
	// Pin the local zone so a non-zero offset is proven on any host
	// (a UTC CI host would otherwise only ever exercise +00:00).
	saved := time.Local
	time.Local = time.FixedZone("TEST", 5*3600+1800)
	t.Cleanup(func() { time.Local = saved })
	dir := t.TempDir()
	l := New(dir)
	instant := time.Date(2026, 12, 12, 10, 0, 0, 123000000, time.UTC)
	l.Now = func() time.Time { return instant }
	l.Log("tick_start", "", job.KV{Key: "jobs", Value: "2"})
	l.Log("run_start", "abc123", job.KV{Key: "dir", Value: "C:\\x y"})
	data, err := os.ReadFile(filepath.Join(dir, "away.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %q", len(lines), data)
	}
	// Literal expected token: the injected UTC instant rendered in the
	// pinned +05:30 local zone — not computed via the code under test.
	wantPrefix := "2026-12-12T15:30:00.123+05:30 tick_start jobs=2"
	if !strings.HasPrefix(lines[0], wantPrefix) {
		t.Fatalf("line 0: %q, want prefix %q", lines[0], wantPrefix)
	}
	fields := strings.Fields(lines[0])
	if len(fields) == 0 || strings.HasSuffix(fields[0], "Z") {
		t.Fatalf("line 0 timestamp token must not end in Z: %q", lines[0])
	}
	if parsed, err := time.Parse("2006-01-02T15:04:05.000-07:00", fields[0]); err != nil || !parsed.Equal(instant) {
		t.Fatalf("line 0 timestamp = %v (err=%v), want instant %v", parsed, err, instant)
	}
	if !strings.Contains(lines[1], " id=abc123 dir=C:\\x y") {
		t.Fatalf("line 1: %q", lines[1])
	}
}

func TestLogRotationKeepsN(t *testing.T) {
	dir := t.TempDir()
	l := New(dir)
	l.MaxBytes = 100
	l.Keep = 3
	for i := 0; i < 40; i++ {
		l.Log("event", "id", job.KV{Key: "n", Value: strings.Repeat("x", 30)})
	}
	// away.log plus rotated .1 .2 .3; .4 and beyond must not survive.
	if _, err := os.Stat(filepath.Join(dir, "away.log")); err != nil {
		t.Fatalf("current log missing: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := os.Stat(filepath.Join(dir, "away.log."+string(rune('0'+i)))); err != nil {
			t.Fatalf("away.log.%d missing: %v", i, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "away.log.4")); !os.IsNotExist(err) {
		t.Fatalf("away.log.4 should not exist (err=%v)", err)
	}
	// The oldest kept file is .3.
	data, err := os.ReadFile(filepath.Join(dir, "away.log.3"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "n=xxx") {
		t.Fatalf("rotated file lacks content: %q", data)
	}
}

func TestLogRotationUnderThresholdDoesNotRotate(t *testing.T) {
	dir := t.TempDir()
	l := New(dir)
	l.Log("a", "")
	l.Log("b", "")
	if _, err := os.Stat(filepath.Join(dir, "away.log.1")); !os.IsNotExist(err) {
		t.Fatalf("rotated too early: %v", err)
	}
}
