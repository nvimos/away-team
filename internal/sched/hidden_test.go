// Tests for the hidden scheduled-task launch (TASK-341): the task action
// starts the compiled GUI-subsystem launcher away-tick-hidden.exe with
// `"<away path>" tick-all`, and Status unwraps that action back to the
// away binary so the D54 other-exe warning keeps working. The TASK-339
// VBScript wrapper is gone; a legacy wscript action resolves to unknown.
package sched

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The launcher sits beside the registered away binary, keeping the
// exe's own separator style.
func TestLauncherPathBesideExe(t *testing.T) {
	for _, tc := range []struct{ exe, want string }{
		{`C:\tools\away.exe`, `C:\tools\away-tick-hidden.exe`},
		{`C:\tools\some dir\away.exe`, `C:\tools\some dir\away-tick-hidden.exe`},
		{`D:/bin/away.exe`, `D:/bin/away-tick-hidden.exe`},
		{`away.exe`, `away-tick-hidden.exe`},
	} {
		if got := launcherPath(tc.exe); got != tc.want {
			t.Errorf("launcherPath(%q) = %q, want %q", tc.exe, got, tc.want)
		}
	}
}

// Enable refuses to register without the hidden launcher beside the
// away binary: every trigger would then fail to start. No PowerShell
// script may be generated for such an attempt (TASK-341).
func TestEnableRefusesMissingLauncher(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{}
	task := &Task{ExePath: `C:\tools\away.exe`, PS: f} // no launcher beside it
	err := task.Enable()
	if !errors.Is(err, ErrNoLauncher) {
		t.Fatalf("err %v, want ErrNoLauncher", err)
	}
	if len(f.scripts) != 0 {
		t.Fatalf("scripts were run: %v", f.scripts)
	}
}

// checkLauncher: an existing file passes, a missing path and a
// directory do not.
func TestCheckLauncher(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, launcherName)
	if err := checkLauncher(path); !errors.Is(err, ErrNoLauncher) {
		t.Fatalf("missing launcher: err %v, want ErrNoLauncher", err)
	}
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkLauncher(path); err != nil {
		t.Fatalf("present launcher: %v", err)
	}
	if err := checkLauncher(dir); !errors.Is(err, ErrNoLauncher) {
		t.Fatalf("directory: err %v, want ErrNoLauncher", err)
	}
}

// Status on a hidden action reports the away path from the action's
// arguments, not the launcher, and the rest of the task state stays
// parsed.
func TestStatusUnwrapsHiddenAction(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	status := strings.Join([]string{
		"EXISTS=yes",
		"STATE=Ready",
		`EXE=C:\installed\away-tick-hidden.exe`,
		`ARGS="C:\installed\away.exe" tick-all`,
		"WAKE=True",
	}, "\r\n") + "\r\n"
	f := &fakePS{outs: []string{"away-tick-alice\n", status}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil || !ts.Exists || !ts.Enabled {
		t.Fatalf("status %+v err %v", ts, err)
	}
	if got := task.RegisteredExe(); got != `C:\installed\away.exe` {
		t.Fatalf("RegisteredExe %q, want the away path from the action arguments", got)
	}
}

// resolveRegisteredExe: the unwrap reads the away path from the hidden
// launcher's arguments; a legacy direct action reports itself; a legacy
// TASK-339 wscript action is unknown — never wscript.exe and never the
// .vbs path it names — so otherExeLine never compares against a host.
func TestResolveRegisteredExe(t *testing.T) {
	launcher := `C:\tools\away-tick-hidden.exe`
	for _, tc := range []struct {
		name string
		exe  string
		args string
		want string
	}{
		{"legacy direct action", `C:\old dir\away.exe`, "tick-all", `C:\old dir\away.exe`},
		{"hidden launcher action", launcher, `"C:\installed\away.exe" tick-all`, `C:\installed\away.exe`},
		{"hidden launcher, spaced away path", `C:\some dir\away-tick-hidden.exe`, `"C:\installed dir\away.exe" tick-all`, `C:\installed dir\away.exe`},
		{"hidden launcher, unquoted away path", launcher, `C:\installed\away.exe tick-all`, `C:\installed\away.exe`},
		{"hidden launcher, no arguments", launcher, "", ""},
		{"hidden launcher, unterminated quote", launcher, `"C:\installed\away.exe tick-all`, ""},
		{"hidden launcher, empty program", launcher, `"" tick-all`, ""},
		{"hidden launcher without .exe suffix", `C:\tools\away-tick-hidden`, `"C:\installed\away.exe" tick-all`, `C:\installed\away.exe`},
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
