// Tests for scheduled-task action read-back (TASK-342): the canonical
// action runs away.exe directly with argument tick-all, a legacy TASK-341
// hidden launcher action is still unwrapped to its away path so the D54
// other-binary warning keeps comparing away binaries, and a legacy
// TASK-339 wscript action resolves to unknown.
package sched

import (
	"strings"
	"testing"
)

// Status on the canonical direct action reports the away binary itself.
func TestStatusReadsDirectAction(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	status := strings.Join([]string{
		"EXISTS=yes",
		"STATE=Ready",
		`EXE=C:\installed\away.exe`,
		"ARGS=tick-all",
		"WAKE=True",
	}, "\r\n") + "\r\n"
	f := &fakePS{outs: []string{"\\nvimos-away-team\\alice\\|away-tick\n", status}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil || !ts.Exists || !ts.Enabled {
		t.Fatalf("status %+v err %v", ts, err)
	}
	if got := task.RegisteredExe(); got != `C:\installed\away.exe` {
		t.Fatalf("RegisteredExe %q, want the direct away path", got)
	}
}

// Status on a legacy launcher action reports the away path from the
// action's arguments, not the launcher, and the rest of the task state
// stays parsed.
func TestStatusUnwrapsLegacyLauncherAction(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	status := strings.Join([]string{
		"EXISTS=yes",
		"STATE=Ready",
		`EXE=C:\installed\away-tick-hidden.exe`,
		`ARGS="C:\installed\away.exe" tick-all`,
		"WAKE=True",
	}, "\r\n") + "\r\n"
	f := &fakePS{outs: []string{"\\nvimos-away-team\\alice\\|away-tick\n", status}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil || !ts.Exists || !ts.Enabled {
		t.Fatalf("status %+v err %v", ts, err)
	}
	if got := task.RegisteredExe(); got != `C:\installed\away.exe` {
		t.Fatalf("RegisteredExe %q, want the away path from the action arguments", got)
	}
}

// resolveRegisteredExe: a direct action reports itself; a legacy TASK-341
// launcher action is unwrapped to the away path in its arguments; a
// legacy TASK-339 wscript action is unknown — never wscript.exe and never
// the .vbs path it names — so otherExeLine never compares against a host.
func TestResolveRegisteredExe(t *testing.T) {
	launcher := `C:\tools\away-tick-hidden.exe`
	for _, tc := range []struct {
		name string
		exe  string
		args string
		want string
	}{
		{"direct action", `C:\tools\away.exe`, "tick-all", `C:\tools\away.exe`},
		{"direct action with spaces", `C:\some dir\away.exe`, "tick-all", `C:\some dir\away.exe`},
		{"legacy direct action", `C:\old dir\away.exe`, "tick-all", `C:\old dir\away.exe`},
		{"legacy launcher action", launcher, `"C:\installed\away.exe" tick-all`, `C:\installed\away.exe`},
		{"legacy launcher, spaced away path", `C:\some dir\away-tick-hidden.exe`, `"C:\installed dir\away.exe" tick-all`, `C:\installed dir\away.exe`},
		{"legacy launcher, unquoted away path", launcher, `C:\installed\away.exe tick-all`, `C:\installed\away.exe`},
		{"legacy launcher, no arguments", launcher, "", ""},
		{"legacy launcher, unterminated quote", launcher, `"C:\installed\away.exe tick-all`, ""},
		{"legacy launcher, empty program", launcher, `"" tick-all`, ""},
		{"legacy launcher without .exe suffix", `C:\tools\away-tick-hidden`, `"C:\installed\away.exe" tick-all`, `C:\installed\away.exe`},
		{"legacy wscript action", `C:\Windows\System32\wscript.exe`, `//B "C:\tools\away-tick-hidden.vbs"`, ""},
		{"legacy wscript action, no arguments", "WSCRIPT.EXE", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveRegisteredExe(tc.exe, tc.args); got != tc.want {
				t.Fatalf("resolveRegisteredExe(%q, %q) = %q, want %q", tc.exe, tc.args, got, tc.want)
			}
		})
	}
}
