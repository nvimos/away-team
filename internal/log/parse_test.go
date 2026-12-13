// Read-only parsing of away.log / rotated siblings (D43).
package log

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLog(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRunStatsDurationsAndCounts(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "away.log",
		"2026-12-13T10:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T10:05:00.000Z run_end id=abc123 exit=0 killed_by= remaining=no\n"+
			"2026-12-13T11:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T11:30:00.000Z run_end id=abc123 exit=0 killed_by= remaining=no\n"+
			"2026-12-13T12:00:00.000Z run_start id=def456 target=build\n"+
			"2026-12-13T12:00:10.000Z state_changed id=abc123 from=active to=done\n")
	stats, err := ParseRunStats(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := stats["abc123"]
	if got.Runs != 2 {
		t.Errorf("runs = %d, want 2", got.Runs)
	}
	if !got.HasDuration || got.Duration != 30*time.Minute {
		t.Errorf("duration = %v (has %v), want 30m", got.Duration, got.HasDuration)
	}
	// run_start with no run_end: no entry, never invented.
	if _, ok := stats["def456"]; ok {
		t.Errorf("unpaired run_start invented stats: %+v", stats["def456"])
	}
}

func TestParseRunStatsRotatedOrder(t *testing.T) {
	dir := t.TempDir()
	// away.log.3 is oldest: its run_end pairs with the run_start in .2.
	writeLog(t, dir, "away.log.3",
		"2026-12-12T09:00:00.000Z run_end id=abc123 exit=0\n")
	writeLog(t, dir, "away.log.2",
		"2026-12-12T09:10:00.000Z run_start id=abc123 target=build\n")
	writeLog(t, dir, "away.log.1",
		"2026-12-13T10:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T10:20:00.000Z run_end id=abc123 exit=0\n")
	writeLog(t, dir, "away.log",
		"2026-12-13T11:00:00.000Z run_end id=def456 exit=1\n")
	stats, err := ParseRunStats(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := stats["abc123"]
	if got.Runs != 2 {
		t.Errorf("runs = %d, want 2", got.Runs)
	}
	// The newest matching pair is in away.log.1 (20m), not the stale
	// rotated run_end before its start.
	if got.Duration != 20*time.Minute {
		t.Errorf("duration = %v, want 20m", got.Duration)
	}
}

func TestParseRunStatsMixedLegacyAndOffsetTimestamps(t *testing.T) {
	// Mixed: a legacy Z pair, an offset pair, and a pair split across the
	// rotation boundary (offset run_start in away.log.1, Z run_end in
	// away.log). All instants are the same as the all-Z equivalent below.
	mixed := t.TempDir()
	writeLog(t, mixed, "away.log.1",
		"2026-12-13T10:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T10:05:00.000Z run_end id=abc123 exit=0\n"+
			"2026-12-13T12:00:00.000+01:00 run_start id=abc123 target=build\n"+
			"2026-12-13T12:30:00.000+01:00 run_end id=abc123 exit=0\n"+
			"2026-12-13T13:00:00.000+01:00 run_start id=abc123 target=build\n")
	writeLog(t, mixed, "away.log",
		"2026-12-13T12:20:00.000Z run_end id=abc123 exit=0\n")

	// All-Z equivalent: identical instants, entirely in the legacy format.
	allZ := t.TempDir()
	writeLog(t, allZ, "away.log.1",
		"2026-12-13T10:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T10:05:00.000Z run_end id=abc123 exit=0\n"+
			"2026-12-13T11:00:00.000Z run_start id=abc123 target=build\n"+
			"2026-12-13T11:30:00.000Z run_end id=abc123 exit=0\n"+
			"2026-12-13T12:00:00.000Z run_start id=abc123 target=build\n")
	writeLog(t, allZ, "away.log",
		"2026-12-13T12:20:00.000Z run_end id=abc123 exit=0\n")

	mixedStats, err := ParseRunStats(mixed)
	if err != nil {
		t.Fatal(err)
	}
	allZStats, err := ParseRunStats(allZ)
	if err != nil {
		t.Fatal(err)
	}
	got := mixedStats["abc123"]
	if got.Runs != 3 {
		t.Errorf("mixed runs = %d, want 3", got.Runs)
	}
	// Newest pair is split across the rotation: 13:00+01:00 (12:00Z) to
	// 12:20Z is 20m, identical for mixed and all-Z.
	if !got.HasDuration || got.Duration != 20*time.Minute {
		t.Errorf("mixed duration = %v (has %v), want 20m", got.Duration, got.HasDuration)
	}
	if want := allZStats["abc123"]; got != want {
		t.Errorf("mixed stats = %+v, all-Z stats = %+v, want identical", got, want)
	}
}

func TestParseRunStatsMissingDir(t *testing.T) {
	stats, err := ParseRunStats(filepath.Join(t.TempDir(), "nope"))
	if err != nil || len(stats) != 0 {
		t.Fatalf("stats = %v, err = %v; want empty, nil", stats, err)
	}
}

func TestParseRunStatsIgnoresGarbage(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "away.log",
		"not a log line\n"+
			"2026-99-99T99:99:99.999Z run_end id=zzz exit=0\n"+
			"2026-12-13T10:00:00.000Z run_end exit=0\n")
	stats, err := ParseRunStats(dir)
	if err != nil || len(stats) != 0 {
		t.Fatalf("stats = %v, err = %v; want empty, nil", stats, err)
	}
}
