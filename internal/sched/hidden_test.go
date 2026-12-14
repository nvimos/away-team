// Tests for the hidden scheduled-task launch (TASK-339): the task action
// starts wscript.exe with a generated VBScript wrapper that runs
// `away.exe tick-all` with window style 0, and Status unwraps that action
// back to the away binary so the D54 other-exe warning keeps working.
package sched

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// wrapperText is the canonical launcher content the register script emits
// (the Set-Content array joined into lines).
func wrapperText(away string) string {
	return "' away tick-all hidden launcher: written by away enable; re-run away enable to refresh it.\r\n" +
		"Set shell = CreateObject(\"WScript.Shell\")\r\n" +
		"shell.Run \"\"\"" + away + "\"\" tick-all\", 0, False\r\n"
}

// writeWrapper saves a launcher the way the register script writes it:
// PS 5.1 Set-Content -Encoding Unicode is UTF-16LE with a BOM.
func writeWrapper(t *testing.T, path, away string) {
	t.Helper()
	text := wrapperText(away)
	u := utf16.Encode([]rune(text))
	buf := make([]byte, 2+2*len(u))
	binary.LittleEndian.PutUint16(buf, 0xFEFF)
	for i, v := range u {
		binary.LittleEndian.PutUint16(buf[2+2*i:], v)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Status on a hidden action reports the wrapped away path, not wscript.exe,
// and the rest of the task state stays parsed.
func TestStatusUnwrapsHiddenAction(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	wrapper := filepath.Join(t.TempDir(), wrapperName)
	writeWrapper(t, wrapper, `C:\installed\away.exe`)
	status := strings.Join([]string{
		"EXISTS=yes",
		"STATE=Ready",
		"EXE=wscript.exe",
		`ARGS=//B "` + wrapper + `"`,
		"WAKE=True",
	}, "\r\n") + "\r\n"
	f := &fakePS{outs: []string{"away-tick-alice\n", status}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil || !ts.Exists || !ts.Enabled {
		t.Fatalf("status %+v err %v", ts, err)
	}
	if got := task.RegisteredExe(); got != `C:\installed\away.exe` {
		t.Fatalf("RegisteredExe %q, want the unwrapped away path", got)
	}
}

// resolveRegisteredExe: the unwrap tolerates the flag-free argument form
// and an ANSI (re-saved) wrapper; a gone or edited wrapper is unknown,
// never wscript.exe (otherExeLine must not compare against the host).
func TestResolveRegisteredExe(t *testing.T) {
	wrapper := filepath.Join(t.TempDir(), wrapperName)
	writeWrapper(t, wrapper, `C:\installed\away.exe`)
	ansi := filepath.Join(t.TempDir(), wrapperName)
	if err := os.WriteFile(ansi, []byte(wrapperText(`C:\ansi\away.exe`)), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(t.TempDir(), wrapperName)
	if err := os.WriteFile(edited, []byte(" MsgBox \"someone got here\" "), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		exe  string
		args string
		want string
	}{
		{"legacy direct action", `C:\old dir\away.exe`, "tick-all", `C:\old dir\away.exe`},
		{"hidden action", "wscript.exe", `//B "` + wrapper + `"`, `C:\installed\away.exe`},
		{"hidden action, no //B flag", "WSCRIPT.EXE", `"` + wrapper + `"`, `C:\installed\away.exe`},
		{"hidden action, ANSI wrapper", "wscript.exe", `//B ` + ansi, `C:\ansi\away.exe`},
		{"wrapper deleted", "wscript.exe", `//B "` + filepath.Join(t.TempDir(), "gone.vbs") + `"`, ""},
		{"wrapper edited past recognition", "wscript.exe", `//B ` + edited, ""},
		{"hidden action, no arguments", "wscript.exe", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveRegisteredExe(tc.exe, tc.args); got != tc.want {
				t.Fatalf("resolveRegisteredExe(%q, %q) = %q, want %q", tc.exe, tc.args, got, tc.want)
			}
		})
	}
}

// The wrapper must start away with window style 0 and never wait on it,
// and wscript must run in batch mode (//B): a script error then cannot pop
// a dialog either. Shape check on the one generator.
func TestRegisterScriptHiddenLaunchShape(t *testing.T) {
	reg := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, wrapperPath(`C:\tools\away.exe`), true, 15)
	if !strings.Contains(reg, ", 0, False") {
		t.Errorf("wrapper lacks hidden window style + no-wait:\n%s", reg)
	}
	if !strings.Contains(reg, "'//B \"'") {
		t.Errorf("action lacks wscript batch mode (//B):\n%s", reg)
	}
	// The Run line carries the registered exe quoted, then tick-all.
	if !strings.Contains(reg, `'shell.Run """' + $exe + '"" tick-all"`) {
		t.Errorf("wrapper Run line lost the exe variable:\n%s", reg)
	}
}
