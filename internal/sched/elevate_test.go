// Tests for the elevated `away enable` path (owner request,
// 2026-12-13): a non-admin shell gets an elevated retry through
// Start-Process -Verb RunAs, with a clear message when declined.
package sched

import (
	"errors"
	"strings"
	"testing"
)

func TestIsAccessDenied(t *testing.T) {
	for _, msg := range []string{
		"Register-ScheduledTask: Access is denied. (Exception from HRESULT: 0x80070005 (E_ACCESSDENIED))",
		"sched: register task away-tick: exit status 1: access is denied",
		"0x80070005",
	} {
		if !IsAccessDenied(errors.New(msg)) {
			t.Errorf("IsAccessDenied(%q) = false, want true", msg)
		}
	}
	for _, msg := range []string{
		"sched: register task away-tick: exit status 1",
		"sched: read existing task settings: not found",
	} {
		if IsAccessDenied(errors.New(msg)) {
			t.Errorf("IsAccessDenied(%q) = true, want false", msg)
		}
	}
	if IsAccessDenied(nil) {
		t.Error("IsAccessDenied(nil) = true")
	}
}

func TestElevateEnableScript(t *testing.T) {
	f := &fakePS{}
	task := newTestTask(f)
	if err := task.ElevateEnable(); err != nil {
		t.Fatal(err)
	}
	if len(f.scripts) != 1 {
		t.Fatalf("%d scripts, want 1", len(f.scripts))
	}
	script := f.scripts[0]
	for _, want := range []string{
		"$ErrorActionPreference = 'Stop'",
		"Start-Process -FilePath 'C:\\tools\\away.exe'",
		"-ArgumentList 'enable'",
		"-Verb RunAs",
		"-Wait -PassThru",
		"exit $p.ExitCode",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("elevate script lacks %q:\n%s", want, script)
		}
	}
}

func TestElevateEnableDeclined(t *testing.T) {
	// A declined UAC prompt: Start-Process throws, PowerShell exits
	// nonzero, ElevateEnable wraps the failure.
	f := &fakePS{err: errors.New("exit status 1: The operation was canceled by the user")}
	task := newTestTask(f)
	err := task.ElevateEnable()
	if err == nil || !strings.Contains(err.Error(), "elevated registration did not complete") {
		t.Fatalf("err = %v, want the elevated-failure wrap", err)
	}
}
