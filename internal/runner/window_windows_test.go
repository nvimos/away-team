//go:build windows

package runner

import (
	"os/exec"
	"syscall"
	"testing"
)

// TASK-342: the GUI-subsystem away.exe with no console (scheduled tick-all,
// detached background run child) must start make with CREATE_NO_WINDOW +
// SW_HIDE; otherwise Windows creates a visible console window for make and
// its descendants.
func TestSetSysProcAttrHidesWindowForGUIBinaryWithoutConsole(t *testing.T) {
	oldGUI, oldConsole := processIsGUI, processHasConsole
	processIsGUI = func() bool { return true }
	processHasConsole = func() bool { return false }
	t.Cleanup(func() { processIsGUI, processHasConsole = oldGUI, oldConsole })

	cmd := exec.Command("make")
	setSysProcAttr(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr not set")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("CreationFlags %#x lacks CREATE_NO_WINDOW", cmd.SysProcAttr.CreationFlags)
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("HideWindow is false")
	}
	// Existing flags (CREATE_SUSPENDED set later by prepareJobObject) stay.
	cmd2 := exec.Command("make")
	cmd2.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createSuspended}
	setSysProcAttr(cmd2)
	if cmd2.SysProcAttr.CreationFlags != createSuspended|createNoWindow {
		t.Fatalf("CreationFlags %#x, want suspended|no-window", cmd2.SysProcAttr.CreationFlags)
	}
}

// A GUI binary attached to a console, and a console-subsystem build (go test,
// go run, non-Windows targets), keep inheriting the console as before.
func TestSetSysProcAttrLeavesConsoleInheritance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		gui     bool
		console bool
	}{
		{"GUI binary attached to console", true, true},
		{"console build without console", false, false},
		{"console build with console", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldGUI, oldConsole := processIsGUI, processHasConsole
			processIsGUI = func() bool { return tc.gui }
			processHasConsole = func() bool { return tc.console }
			t.Cleanup(func() { processIsGUI, processHasConsole = oldGUI, oldConsole })

			cmd := exec.Command("make")
			setSysProcAttr(cmd)
			if cmd.SysProcAttr != nil {
				t.Fatalf("SysProcAttr = %+v, want nil (console inheritance kept)", cmd.SysProcAttr)
			}
		})
	}
}
