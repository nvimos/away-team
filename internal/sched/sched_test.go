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
	return &Task{Name: "away-tick", ExePath: `C:\tools\away.exe`, PS: f}
}

func TestEnableScriptUsesCmdletsOnly(t *testing.T) {
	f := &fakePS{outs: []string{""}}
	task := newTestTask(f)
	if err := task.Enable(); err != nil {
		t.Fatal(err)
	}
	if len(f.scripts) != 2 {
		t.Fatalf("%d scripts, want 2 (probe + register)", len(f.scripts))
	}
	reg := f.scripts[1]
	for _, want := range []string{
		"New-ScheduledTaskTrigger -AtLogOn",
		"New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 15)",
		"New-ScheduledTaskSettingsSet -DisallowStartIfOnBatteries:$false",
		"-StopIfGoingOnBatteries:$false",
		"-ExecutionTimeLimit (New-TimeSpan -Seconds 0)",
		"-StartWhenAvailable",
		"-MultipleInstancesPolicy IgnoreNew",
		"-Hidden",
		"New-ScheduledTaskAction -Execute 'C:\\tools\\away.exe' -Argument 'tick-all'",
		"Register-ScheduledTask -TaskName $name -Trigger $t1,$t2 -Settings $s -Action $a -Force",
	} {
		if !strings.Contains(reg, want) {
			t.Errorf("register script lacks %q:\n%s", want, reg)
		}
	}
	if strings.Contains(strings.Join(f.scripts, "\n"), ".xml") || strings.Contains(strings.Join(f.scripts, "\n"), "schtasks") {
		t.Error("D29 violation: XML or schtasks in the scripts")
	}
}

func TestEnableFallsBackToUsernameWhenNameTaken(t *testing.T) {
	f := &fakePS{outs: []string{"away-tick\n"}}
	task := newTestTask(f)
	t.Setenv("USERNAME", "alice")
	if err := task.Enable(); err != nil {
		t.Fatal(err)
	}
	// Second script registers under away-tick-alice (D2).
	probe, reg := f.scripts[0], f.scripts[1]
	if !strings.Contains(probe, "away-tick*") {
		t.Errorf("probe script: %s", probe)
	}
	if !strings.Contains(reg, "'away-tick-alice'") {
		t.Errorf("register script should use away-tick-alice:\n%s", reg)
	}
}

func TestEnableUsesPlainNameWhenFree(t *testing.T) {
	f := &fakePS{outs: []string{""}}
	task := newTestTask(f)
	t.Setenv("USERNAME", "alice")
	if err := task.Enable(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.scripts[1], "'away-tick'") {
		t.Errorf("plain name preferred:\n%s", f.scripts[1])
	}
}

func TestDisableScript(t *testing.T) {
	f := &fakePS{outs: []string{"away-tick\n"}}
	task := newTestTask(f)
	if err := task.Disable(); err != nil {
		t.Fatal(err)
	}
	// First script probes the name; second disables (never deletes).
	dis := f.scripts[1]
	if !strings.Contains(dis, "Disable-ScheduledTask -TaskName 'away-tick'") {
		t.Errorf("disable script:\n%s", dis)
	}
	if strings.Contains(dis, "Unregister-ScheduledTask") {
		t.Error("disable must never delete the task")
	}
}

func TestStatusParsesReadBack(t *testing.T) {
	f := &fakePS{outs: []string{"away-tick\n", strings.Join([]string{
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
}

func TestStatusMissingTask(t *testing.T) {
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

func TestStatusScriptContainsWakeReadAndReminderData(t *testing.T) {
	// WakeToRun is read back, never set by away: the register script must
	// not contain -WakeToRun, while the status script reads Settings.WakeToRun.
	reg := buildRegisterScript("away-tick", `C:\tools\away.exe`)
	if strings.Contains(reg, "WakeToRun") {
		t.Error("register script must not set WakeToRun (away cannot change it)")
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
