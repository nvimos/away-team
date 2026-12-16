//go:build slow

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestUILockAcrossProcesses pins TASK-379 AC #3: two real `away run`
// processes against one store, in different folders, never overlap UI
// runs when ui.lock is held across processes.
func TestUILockAcrossProcesses(t *testing.T) {
	bin := buildAwaySlow(t)
	env, stateDir := slowEnv(t, bin)
	markerPath := filepath.ToSlash(filepath.Join(t.TempDir(), "marker.txt"))
	recipe := fmt.Sprintf("work:\n\t@echo start >> \"%s\"\n\t@sleep 2\n\t@echo end >> \"%s\"\n\t@echo remaining work = no [count=0]\n", markerPath, markerPath)
	dirOne := slowJobFolder(t, "ui-one", recipe)
	dirTwo := slowJobFolder(t, "ui-two", recipe)

	add := func(dir string) string {
		code, out, errw := runAwayCmd(t, bin, env, dir, "add", "--ui", "work")
		if code != 0 {
			t.Fatalf("add in %s exit %d (stdout %q stderr %q)", dir, code, out, errw)
		}
		return lastLine(out)
	}
	idOne, idTwo := add(dirOne), add(dirTwo)

	p1 := startAway(t, bin, env, dirOne, "run", idOne, "--wait")
	waitForSlow(t, 30*time.Second, "first UI run to write start", func() bool {
		data, _ := os.ReadFile(markerPath)
		return strings.Contains(string(data), "start")
	})
	p2 := startAway(t, bin, env, dirTwo, "run", idTwo, "--wait")

	code1 := p1.wait(t, 60*time.Second)
	if code1 != ExitOK {
		t.Fatalf("first run exit %d (stdout %q stderr %q)", code1, p1.out.String(), p1.errb.String())
	}
	code2 := p2.wait(t, 60*time.Second)
	if code2 != ExitOK && code2 != ExitRejected {
		t.Fatalf("second run exit %d, want 0 (waited) or 1 (skipped) (stdout %q stderr %q)", code2, p2.out.String(), p2.errb.String())
	}

	data, err := os.ReadFile(markerPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(data))
	if len(lines) == 0 || lines[0] != "start" {
		t.Fatalf("marker content = %q, want start/end sequence", data)
	}
	starts := 0
	for i, line := range lines {
		want := "start"
		if i%2 == 1 {
			want = "end"
		}
		if line != want {
			t.Fatalf("overlap or malformed marker sequence %q at item %d (want %s)", lines, i, want)
		}
		if line == "start" {
			starts++
		}
	}
	if len(lines)%2 != 0 {
		t.Fatalf("incomplete marker sequence %q", lines)
	}
	if code2 == ExitRejected {
		if starts != 1 {
			t.Fatalf("second run rejected but marker shows %d starts: %q", starts, lines)
		}
		if !strings.Contains(p2.errb.String(), "UI job") {
			t.Fatalf("rejected second run stderr lacks UI busy reason: %q", p2.errb.String())
		}
		logData, err := os.ReadFile(filepath.Join(stateDir, "away.log"))
		if err != nil {
			t.Fatalf("read away.log: %v", err)
		}
		if !strings.Contains(string(logData), "run_busy") || !strings.Contains(string(logData), "UI job") {
			t.Fatalf("away.log lacks run_busy UI log line:\n%s", logData)
		}
	} else if starts != 2 {
		t.Fatalf("second run succeeded but marker shows %d starts: %q", starts, lines)
	}
}
