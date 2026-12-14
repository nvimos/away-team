// Read-only parsing of away.log's tick_start lines (a stale installed
// binary is what silently stops run logs).
package log

import "testing"

// TickVersion reports the build the scheduled task last ticked with: the
// newest tick_start line wins, across rotations; an older build logs none.
func TestTickVersion(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, dir, "away.log.1",
		"2026-12-13T10:00:00.000+01:00 tick_start pid=1 away=v1.0.0-dev-gOLD\n")
	writeLog(t, dir, "away.log",
		"2026-12-13T11:00:00.000+01:00 tick_start pid=2 away=v1.0.0-dev-gNEW\n"+
			"2026-12-13T11:15:00.000+01:00 tick_end\n")
	if got, found := TickVersion(dir); !found || got != "v1.0.0-dev-gNEW" {
		t.Fatalf("TickVersion = %q, %v; want v1.0.0-dev-gNEW, true", got, found)
	}
	// A tick_start line from a build that records no version is found
	// but empty: status turns that into the stale-install note.
	dir2 := t.TempDir()
	writeLog(t, dir2, "away.log", "2026-12-13T10:00:00.000Z tick_start pid=1\n")
	if got, found := TickVersion(dir2); !found || got != "" {
		t.Fatalf("TickVersion = %q, %v; want \"\", true", got, found)
	}
	if _, found := TickVersion(t.TempDir()); found {
		t.Fatal("TickVersion found a tick with no away.log")
	}
}
