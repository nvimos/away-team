package sched

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakePS captures the generated scripts and returns canned outputs in order.
type fakePS struct {
	scripts []string
	outs    []string
	err     error
}

func (f *fakePS) Output(ctx context.Context, script string) (string, error) {
	f.scripts = append(f.scripts, script)
	out := ""
	if len(f.outs) > 0 {
		out, f.outs = f.outs[0], f.outs[1:]
	}
	return out, f.err
}

func newTestTask(f *fakePS) *Task {
	return &Task{ExePath: `C:\tools\away.exe`, PS: f}
}

// fakeLauncher writes a stand-in hidden launcher where Enable expects
// one and returns its path. The real launcher is a built binary that
// Enable cannot generate (TASK-341); all it requires is that the file
// exists beside the registered away binary.
func fakeLauncher(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), launcherName)
	if err := os.WriteFile(p, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// newEnableTask builds a task whose Enable file checks pass: the
// synthetic away path (C:\tools\away.exe) is not under temp, and the
// launcher override points at a file that exists.
func newEnableTask(t *testing.T, f *fakePS) *Task {
	t.Helper()
	return &Task{ExePath: `C:\tools\away.exe`, LauncherPath: fakeLauncher(t), PS: f}
}

func TestEnableScriptUsesCmdletsOnly(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{""}}
	task := newEnableTask(t, f)
	if err := task.Enable(); err != nil {
		t.Fatal(err)
	}
	if len(f.scripts) != 2 {
		t.Fatalf("%d scripts, want 2 (wake-read + register)", len(f.scripts))
	}
	reg := f.scripts[1]
	for _, want := range []string{
		"$ErrorActionPreference = 'Stop'",
		"New-ScheduledTaskTrigger -AtLogOn",
		"New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 15)",
		"New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries",
		"-DontStopIfGoingOnBatteries",
		"-ExecutionTimeLimit (New-TimeSpan -Seconds 0)",
		"-StartWhenAvailable",
		"-WakeToRun",
		"-MultipleInstances IgnoreNew",
		"-Hidden",
		// Hidden launch (TASK-341): the action runs the compiled
		// launcher with the away path as its first argument. No
		// script file is written and away never runs directly.
		"$exe = 'C:\\tools\\away.exe'",
		"$launcher = " + quotePS(task.LauncherPath),
		"New-ScheduledTaskAction -Execute $launcher",
		`-Argument ('"' + $exe + '" tick-all')`,
		"Register-ScheduledTask -TaskName $name -Trigger $t1,$t2 -Settings $s -Action $a -Force",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("register script lacks %q:\n%s", want, reg)
		}
	}
	// The registered exe must not be the console-flashing direct
	// action (TASK-341): away survives only as the launcher's
	// argument, read back by Status.
	if strings.Contains(reg, "-Execute 'C:\\tools\\away.exe'") {
		t.Errorf("register script must not start away directly (visible console):\n%s", reg)
	}
	// No scripting host anywhere: the TASK-339 VBScript wrapper is gone.
	for _, bad := range []string{".vbs", "wscript", "WScript", "Set-Content", "CreateObject"} {
		if strings.Contains(reg, bad) {
			t.Errorf("register script still references scripting host %q:\n%s", bad, reg)
		}
	}
	// Verified PS 5.1 cmdlet names only (D34): the XML/CIM property
	// names are not parameters and PowerShell rejects them.
	for _, bad := range []string{"-DisallowStartIfOnBatteries", "-StopIfGoingOnBatteries", "-MultipleInstancesPolicy"} {
		if strings.Contains(reg, bad) {
			t.Errorf("register script uses invalid cmdlet parameter %q:\n%s", bad, reg)
		}
	}
	for _, s := range f.scripts {
		if !strings.Contains(s, "$ErrorActionPreference") {
			t.Errorf("generated script lacks $ErrorActionPreference='Stop':\n%s", s)
		}
	}
	if strings.Contains(strings.Join(f.scripts, "\n"), ".xml") || strings.Contains(strings.Join(f.scripts, "\n"), "schtasks") {
		t.Error("D29 violation: XML or schtasks in the scripts")
	}
}

// TestEnableUsesCanonicalUsernameName pins F6: Enable always uses
// the spec section 8 name `away-tick-<username>` — no D2 probe, no
// plain-name fork, no duplicate task beside a same-user plain task.
func TestEnableUsesCanonicalUsernameName(t *testing.T) {
	f := &fakePS{outs: []string{""}}
	task := newEnableTask(t, f)
	t.Setenv("USERNAME", "alice")
	if err := task.Enable(); err != nil {
		t.Fatal(err)
	}
	if len(f.scripts) != 2 {
		t.Fatalf("%d scripts, want 2 (wake-read + register), no name probe: %v", len(f.scripts), f.scripts)
	}
	wakeRead, reg := f.scripts[0], f.scripts[1]
	if !strings.Contains(wakeRead, "'away-tick-alice'") || !strings.Contains(wakeRead, "Settings.WakeToRun") {
		t.Errorf("wake-read script should target the canonical task:\n%s", wakeRead)
	}
	if !strings.Contains(reg, "'away-tick-alice'") {
		t.Errorf("register script should use away-tick-alice:\n%s", reg)
	}
	if strings.Contains(reg, "-TaskName 'away-tick'") || strings.Contains(reg, "$name = 'away-tick'\n") {
		t.Errorf("register script must not use the plain legacy name:\n%s", reg)
	}
}

// TestEnablePreservesUserWakeToRun pins F5: task creation sets
// -WakeToRun; re-register reads the existing task's WakeToRun and
// carries the user's value over instead of clobbering it.
func TestEnablePreservesUserWakeToRun(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wakeOut string
		want    string
		notWant string
	}{
		{"creation sets WakeToRun", "", "-WakeToRun -MultipleInstances", "-WakeToRun:$false"},
		{"existing false preserved", "False\n", "-WakeToRun:$false", "-WakeToRun -MultipleInstances"},
		{"existing true preserved", "True\n", "-WakeToRun -MultipleInstances", "-WakeToRun:$false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakePS{outs: []string{tc.wakeOut}}
			task := newEnableTask(t, f)
			t.Setenv("USERNAME", "alice")
			if err := task.Enable(); err != nil {
				t.Fatal(err)
			}
			if len(f.scripts) != 2 {
				t.Fatalf("%d scripts, want 2 (wake-read + register)", len(f.scripts))
			}
			if !strings.Contains(f.scripts[0], "Settings.WakeToRun") {
				t.Errorf("Enable must read existing WakeToRun before re-register:\n%s", f.scripts[0])
			}
			reg := f.scripts[1]
			if !strings.Contains(reg, tc.want) {
				t.Errorf("register script lacks %q:\n%s", tc.want, reg)
			}
			if strings.Contains(reg, tc.notWant) {
				t.Errorf("register script wrongly contains %q:\n%s", tc.notWant, reg)
			}
		})
	}
}

func TestDisableScript(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick-alice\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	// First script probes the name; second disables (never deletes).
	dis := f.scripts[1]
	if !strings.Contains(dis, "Disable-ScheduledTask -TaskName 'away-tick-alice'") {
		t.Errorf("disable script:\n%s", dis)
	}
	if strings.Contains(dis, "Unregister-ScheduledTask") {
		t.Error("disable must never delete the task")
	}
}

// TestDisablePrefersCanonicalOverLegacyPlain pins F6 resolution
// order: with both tasks present, disable acts on the canonical
// `away-tick-<username>`, never the stale plain one.
func TestDisablePrefersCanonicalOverLegacyPlain(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick\naway-tick-alice\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[1], "Disable-ScheduledTask -TaskName 'away-tick-alice'") {
		t.Errorf("disable must prefer canonical name:\n%s", f.scripts[1])
	}
}

// TestDisableFallsBackToLegacyPlain: with only a pre-F6 plain task
// present, disable still finds and disables it.
func TestDisableFallsBackToLegacyPlain(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[1], "Disable-ScheduledTask -TaskName 'away-tick'") {
		t.Errorf("disable should fall back to legacy plain task:\n%s", f.scripts[1])
	}
}

func TestStatusParsesReadBack(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick-alice\n", strings.Join([]string{
		"EXISTS=yes",
		"STATE=Ready",
		"WAKE=True",
		"IGNORENEW=IgnoreNew",
		"LAST=2026-12-12T09:00:00.0000000Z",
		"NEXT=2026-12-12T09:15:00.0000000Z",
	}, "\n") + "\n"}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !ts.Exists || !ts.Enabled || !ts.WakeToRun || !ts.InstancesIgnoreNew {
		t.Fatalf("parsed: %+v", ts)
	}
	if ts.LastRun == nil || ts.LastRun.Hour() != 9 {
		t.Fatalf("last run: %v", ts.LastRun)
	}
	if ts.NextRun == nil || ts.NextRun.Minute() != 15 {
		t.Fatalf("next run: %v", ts.NextRun)
	}
	// Status is read-only: only probe + query scripts ran.
	if len(f.scripts) != 2 {
		t.Fatalf("%d scripts, want 2", len(f.scripts))
	}
	// Readback property is MultipleInstances (real PS 5.1 property),
	// not the XML/CIM MultipleInstancesPolicy (D34).
	q := f.scripts[1]
	if !strings.Contains(q, "Settings.MultipleInstances)") {
		t.Errorf("status script lacks Settings.MultipleInstances readback:\n%s", q)
	}
	// TASK-341: ARGS= must be read back too — it carries the hidden
	// action's arguments whose first token is the away path that
	// resolveRegisteredExe unwraps.
	if !strings.Contains(q, `Write-Output "ARGS=`) {
		t.Errorf("status script lacks ARGS= readback:\n%s", q)
	}
	if strings.Contains(q, "MultipleInstancesPolicy") {
		t.Errorf("status script uses invalid MultipleInstancesPolicy property:\n%s", q)
	}
	if !strings.Contains(q, "$ErrorActionPreference = 'Stop'") {
		t.Errorf("status script lacks $ErrorActionPreference='Stop':\n%s", q)
	}
}

func TestStatusMissingTask(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"", "EXISTS=no\n"}}
	task := newTestTask(f)
	ts, err := task.Status()
	if err != nil {
		t.Fatal(err)
	}
	if ts.Exists {
		t.Fatal("Exists should be false")
	}
	if ts.WakeToRun || ts.Enabled {
		t.Fatalf("defaults must be false: %+v", ts)
	}
}

func TestDisableWithoutTaskErrors(t *testing.T) {
	f := &fakePS{outs: []string{""}}
	task := newTestTask(f)
	if err := task.Disable(); err == nil {
		t.Fatal("disable without a registered task should error")
	}
}

func TestRegisterScriptSetsWakeToRun(t *testing.T) {
	// F5: the register script sets WakeToRun explicitly (true at
	// creation, or the carried-over user value on re-register).
	on := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, launcherPath(`C:\tools\away.exe`), true, 15)
	if !strings.Contains(on, "-WakeToRun -MultipleInstances") {
		t.Errorf("register script (wake=true) lacks bare -WakeToRun:\n%s", on)
	}
	off := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, launcherPath(`C:\tools\away.exe`), false, 15)
	if !strings.Contains(off, "-WakeToRun:$false") {
		t.Errorf("register script (wake=false) lacks -WakeToRun:$false:\n%s", off)
	}
	// The wake-read script reads Settings.WakeToRun.
	if s := buildWakeReadScript("away-tick-alice"); !strings.Contains(s, "Settings.WakeToRun") {
		t.Errorf("wake-read script lacks Settings.WakeToRun:\n%s", s)
	}
}

// TestRegisterScriptHiddenLaunch pins TASK-341 shape: the launcher is
// derived beside the registered exe and the task action runs it with the
// away path as its first argument, quoted for spaces. Presence/shape
// only, no layout.
func TestRegisterScriptHiddenLaunch(t *testing.T) {
	if got := launcherPath(`C:\tools\some dir\away.exe`); got != `C:\tools\some dir\away-tick-hidden.exe` {
		t.Fatalf("launcherPath = %q", got)
	}
	reg := buildRegisterScript("away-tick-alice", `C:\tools\some dir\away.exe`, launcherPath(`C:\tools\some dir\away.exe`), true, 15)
	for _, want := range []string{
		"$exe = 'C:\\tools\\some dir\\away.exe'",
		"$launcher = 'C:\\tools\\some dir\\away-tick-hidden.exe'",
		"New-ScheduledTaskAction -Execute $launcher",
		`-Argument ('"' + $exe + '" tick-all')`,
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("register script lacks %q:\n%s", want, reg)
		}
	}
	// The action's executable must be the launcher, never the
	// console-subsystem away exe directly (that is the visible console).
	if strings.Contains(reg, "-Execute 'C:") {
		t.Errorf("register script must not start the away exe directly:\n%s", reg)
	}
	// The launch is a compiled binary action: no script file is
	// written and no scripting host runs (TASK-341).
	for _, bad := range []string{".vbs", "wscript", "WScript", "Set-Content"} {
		if strings.Contains(reg, bad) {
			t.Errorf("register script references %q:\n%s", bad, reg)
		}
	}
}

func TestRepeatIntervalScript(t *testing.T) {
	if m := (&Task{}).repeatMinutes(); m != 15 {
		t.Fatalf("default repeatMinutes = %d, want 15", m)
	}
	if m := (&Task{RepeatInterval: 30 * time.Minute}).repeatMinutes(); m != 30 {
		t.Fatalf("custom repeatMinutes = %d, want 30", m)
	}
	s := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, launcherPath(`C:\tools\away.exe`), true, 30)
	if !strings.Contains(s, "-RepetitionInterval (New-TimeSpan -Minutes 30)") {
		t.Fatalf("register script lacks 30-minute repeat:\n%s", s)
	}
	if d := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, launcherPath(`C:\tools\away.exe`), true, 0); !strings.Contains(d, "-Minutes 15)") {
		t.Fatalf("zero minutes did not default to 15:\n%s", d)
	}
}

func TestParseTimestampsWithFractionalSeconds(t *testing.T) {
	// PowerShell 'o' format carries 7-digit fractions.
	out := "LAST=2026-12-12T09:00:00.1234567Z\nNEXT=2026-12-12T09:15:00.0000000+01:00\n"
	ts, err := parseStatus(out)
	if err != nil {
		t.Fatal(err)
	}
	if ts.LastRun == nil || ts.NextRun == nil {
		t.Fatalf("timestamps not parsed: %+v", ts)
	}
	want := time.Date(2026, 12, 12, 9, 0, 0, 123456700, time.UTC)
	if !ts.LastRun.Equal(want) {
		t.Fatalf("last = %v, want %v", ts.LastRun, want)
	}
}

func TestQuotePS(t *testing.T) {
	if got := quotePS("a'b"); got != "'a''b'" {
		t.Fatalf("quotePS = %q", got)
	}
}

// TestGeneratedScriptsParseWithVerifiedNames parses the generated
// register script with the real PowerShell parser API and enumerates
// New-ScheduledTaskSettingsSet parameters, asserting every verified
// PS 5.1 name (D34) exists. Read-only: nothing is registered. Skips
// when powershell is not on PATH.
func TestGeneratedScriptsParseWithVerifiedNames(t *testing.T) {
	ps, err := exec.LookPath("powershell")
	if err != nil {
		t.Skip("powershell not on PATH")
	}
	reg := buildRegisterScript("away-tick-alice", `C:\tools\away.exe`, launcherPath(`C:\tools\away.exe`), true, 15)
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "register.ps1")
	if err := os.WriteFile(scriptPath, []byte(reg), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Parser-API parse only (no execution of the register script).
	harness := "$tok=$null; $errs=$null; " +
		"[void][System.Management.Automation.Language.Parser]::ParseInput(" +
		"[IO.File]::ReadAllText(" + quotePS(scriptPath) + "), [ref]$tok, [ref]$errs); " +
		"if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Output $_.Message }; exit 1 }"
	out, err := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", harness).CombinedOutput()
	if err != nil {
		t.Fatalf("PowerShell parser rejects generated register script: %v\n%s\nscript:\n%s", err, out, reg)
	}
	// Parameter existence (read-only enumeration).
	out, err = exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command",
		"(Get-Command New-ScheduledTaskSettingsSet).Parameters.Keys").CombinedOutput()
	if err != nil {
		t.Fatalf("enumerate New-ScheduledTaskSettingsSet parameters: %v\n%s", err, out)
	}
	params := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		params[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{"AllowStartIfOnBatteries", "DontStopIfGoingOnBatteries", "MultipleInstances", "StartWhenAvailable", "ExecutionTimeLimit", "Hidden", "WakeToRun"} {
		if !params[want] {
			t.Errorf("verified parameter %q not present on this PowerShell (have %v)", want, params)
		}
	}
}
