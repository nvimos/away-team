package sched

import (
	"context"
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

// newEnableTask builds a task whose Enable file checks pass: the
// synthetic away path (C:\tools\away.exe) is not under temp. The away
// binary is the only file Enable needs (TASK-342).
func newEnableTask(t *testing.T, f *fakePS) *Task {
	t.Helper()
	return &Task{ExePath: `C:\tools\away.exe`, PS: f}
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
		// TASK-374: visible task in its own folder, no -Hidden.
		"$name = 'away-tick'",
		"$path = '\\nvimos-away-team\\alice\\'",
		"Register-ScheduledTask -TaskName $name -TaskPath $path -Trigger $t1,$t2 -Settings $s -Action $a -Force",
		// Migration removes legacy root tasks after registering.
		"Unregister-ScheduledTask -TaskName 'away-tick-alice' -TaskPath '\\' -Confirm:$false -ErrorAction SilentlyContinue",
		"Unregister-ScheduledTask -TaskName 'away-tick' -TaskPath '\\' -Confirm:$false -ErrorAction SilentlyContinue",
		// Direct action (TASK-342): the task runs the registered
		// away binary with argument tick-all. No launcher binary or
		// script file is involved.
		"$exe = 'C:\\tools\\away.exe'",
		"New-ScheduledTaskAction -Execute $exe -Argument 'tick-all'",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("register script lacks %q:\n%s", want, reg)
		}
	}
	if strings.Contains(reg, "-Hidden") {
		t.Errorf("register script must not hide the task (-Hidden):\n%s", reg)
	}
	if regIdx, unregIdx := strings.Index(reg, "Register-ScheduledTask"), strings.Index(reg, "Unregister-ScheduledTask"); unregIdx >= 0 && regIdx > unregIdx {
		t.Errorf("legacy delete runs before the new task is registered:\n%s", reg)
	}
	// The launcher (TASK-341) is gone: no launcher variable or binary
	// name in the register script, and no scripting host (TASK-339).
	for _, bad := range []string{"$launcher", "away-tick-hidden", ".vbs", "wscript", "WScript", "Set-Content", "CreateObject"} {
		if strings.Contains(reg, bad) {
			t.Errorf("register script references %q:\n%s", bad, reg)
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

// TestEnableUsesCanonicalUsernameName pins TASK-374: Enable registers
// `\nvimos-away-team\<username>\away-tick` and reads the existing task
// at that path first, with legacy root names only as fallbacks.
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
	for _, want := range []string{
		"'away-tick'", "'\\nvimos-away-team\\alice\\'", "Settings.WakeToRun",
	} {
		if !strings.Contains(wakeRead, want) {
			t.Errorf("wake-read script lacks %q:\n%s", want, wakeRead)
		}
	}
	// The new path lookup comes before the legacy fallback lookups.
	if newIdx, oldIdx := strings.Index(wakeRead, "-TaskPath '\\nvimos-away-team\\alice\\'"), strings.Index(wakeRead, "'away-tick-alice'"); oldIdx >= 0 && newIdx > oldIdx {
		t.Errorf("wake-read should read the new path before legacy names:\n%s", wakeRead)
	}
	if !strings.Contains(reg, "$name = 'away-tick'") || !strings.Contains(reg, "$path = '\\nvimos-away-team\\alice\\'") {
		t.Errorf("register script should use the new path and leaf name:\n%s", reg)
	}
	if strings.Contains(reg, "$name = 'away-tick-alice'") {
		t.Errorf("register script uses the legacy name as the new task name:\n%s", reg)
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
	f := &fakePS{outs: []string{"\\nvimos-away-team\\alice\\|away-tick\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	// First script probes the name; second disables (never deletes).
	dis := f.scripts[1]
	if !strings.Contains(dis, "Disable-ScheduledTask -TaskName 'away-tick' -TaskPath '\\nvimos-away-team\\alice\\'") {
		t.Errorf("disable script:\n%s", dis)
	}
	if strings.Contains(dis, "Unregister-ScheduledTask") {
		t.Error("disable must never delete the task")
	}
}

// TestDisablePrefersCanonicalOverLegacyPlain pins TASK-374 resolution
// order: with both the new-path task and legacy root tasks present,
// disable acts on the new path, never the stale ones.
func TestDisablePrefersCanonicalOverLegacyPlain(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick\naway-tick-alice\n\\nvimos-away-team\\alice\\|away-tick\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[1], "Disable-ScheduledTask -TaskName 'away-tick' -TaskPath '\\nvimos-away-team\\alice\\'") {
		t.Errorf("disable must prefer the new path:\n%s", f.scripts[1])
	}
}

// TestDisablePrefersLegacyUserOverLegacyPlain: with only legacy root
// tasks present, the F6 per-user name wins over the plain one.
func TestDisablePrefersLegacyUserOverLegacyPlain(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"away-tick\naway-tick-alice\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[1], "Disable-ScheduledTask -TaskName 'away-tick-alice' -TaskPath '\\'") {
		t.Errorf("disable must prefer legacy per-user name:\n%s", f.scripts[1])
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
	if !strings.Contains(f.scripts[1], "Disable-ScheduledTask -TaskName 'away-tick' -TaskPath '\\'") {
		t.Errorf("disable should fall back to legacy plain task:\n%s", f.scripts[1])
	}
}

func TestTaskNamesCanonicalPathFirst(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	got := TaskNames()
	want := []string{`\nvimos-away-team\alice\away-tick`, "away-tick-alice", "away-tick"}
	if len(got) != len(want) {
		t.Fatalf("TaskNames = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("TaskNames[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestStatusParsesReadBack(t *testing.T) {
	t.Setenv("USERNAME", "alice")
	f := &fakePS{outs: []string{"\\nvimos-away-team\\alice\\|away-tick\n", strings.Join([]string{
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
	if !strings.Contains(q, "Get-ScheduledTask -TaskName 'away-tick' -TaskPath '\\nvimos-away-team\\alice\\'") {
		t.Errorf("status script does not query the canonical task path:\n%s", q)
	}
	if !strings.Contains(q, "Settings.MultipleInstances)") {
		t.Errorf("status script lacks Settings.MultipleInstances readback:\n%s", q)
	}
	// ARGS= must be read back too: it carries a legacy TASK-341 launcher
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
	const path = `\nvimos-away-team\alice\`
	// F5: the register script sets WakeToRun explicitly (true at
	// creation, or the carried-over user value on re-register).
	on := buildRegisterScript("away-tick", path, `C:\tools\away.exe`, true, 15)
	if !strings.Contains(on, "-WakeToRun -MultipleInstances") {
		t.Errorf("register script (wake=true) lacks bare -WakeToRun:\n%s", on)
	}
	off := buildRegisterScript("away-tick", path, `C:\tools\away.exe`, false, 15)
	if !strings.Contains(off, "-WakeToRun:$false") {
		t.Errorf("register script (wake=false) lacks -WakeToRun:$false:\n%s", off)
	}
	// The wake-read script reads Settings.WakeToRun.
	if s := buildWakeReadScript("away-tick", path, "away-tick-alice", "away-tick"); !strings.Contains(s, "Settings.WakeToRun") {
		t.Errorf("wake-read script lacks Settings.WakeToRun:\n%s", s)
	}
}

// TestRegisterScriptDirectAction pins the TASK-342 action shape: the task
// runs the registered away binary directly with argument tick-all, even
// when the path contains spaces. Presence/shape only, no layout.
func TestRegisterScriptDirectAction(t *testing.T) {
	reg := buildRegisterScript("away-tick", `\nvimos-away-team\alice\`, `C:\tools\some dir\away.exe`, true, 15)
	for _, want := range []string{
		"$exe = 'C:\\tools\\some dir\\away.exe'",
		"New-ScheduledTaskAction -Execute $exe -Argument 'tick-all'",
		"Register-ScheduledTask -TaskName $name -TaskPath $path -Trigger $t1,$t2 -Settings $s -Action $a -Force",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("register script lacks %q:\n%s", want, reg)
		}
	}
	// No second launcher binary and no scripting host.
	for _, bad := range []string{"$launcher", "away-tick-hidden", ".vbs", "wscript", "WScript", "Set-Content"} {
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
	const path = `\nvimos-away-team\alice\`
	s := buildRegisterScript("away-tick", path, `C:\tools\away.exe`, true, 30)
	if !strings.Contains(s, "-RepetitionInterval (New-TimeSpan -Minutes 30)") {
		t.Fatalf("register script lacks 30-minute repeat:\n%s", s)
	}
	if d := buildRegisterScript("away-tick", path, `C:\tools\away.exe`, true, 0); !strings.Contains(d, "-Minutes 15)") {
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
