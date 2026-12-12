// Package sched manages the Windows scheduled task that runs
// `away tick-all` (away-spec.md section 8, decision D29):
//
//   - Task name `away-tick` (D2); when the name is taken (a second Windows
//     account), `enable` falls back to `away-tick-<username>`.
//   - Task creation and updates go exclusively through the PowerShell
//     ScheduledTasks cmdlets (`Register-ScheduledTask`, `Get-ScheduledTask`,
//     `Enable-ScheduledTask`, `Disable-ScheduledTask`). No XML file is ever
//     written, read or stored; triggers are passed as objects built with
//     `New-ScheduledTaskTrigger`.
//   - Triggers: user logon plus a 15-minute repeat (ONIDLE dropped).
//   - Protective settings are explicit cmdlet parameters on
//     `New-ScheduledTaskSettingsSet` (verified PS 5.1 parameter names,
//     D34): -AllowStartIfOnBatteries, -DontStopIfGoingOnBatteries,
//     ExecutionTimeLimit PT0S, StartWhenAvailable, -MultipleInstances
//     IgnoreNew, Hidden. (The XML/CIM names DisallowStartIfOnBatteries,
//     StopIfGoingOnBatteries, MultipleInstancesPolicy are NOT cmdlet
//     parameters.) WakeToRun is set explicitly at creation; on
//     re-register Enable reads the existing task's WakeToRun and
//     carries the user's value over (never clobbers the tweak).
//   - `disable` disables the task; it never deletes it.
//
// Every PowerShell invocation is non-profile, non-interactive and bounded by
// a context timeout. The cmdlet surface sits behind a small PowerShell
// interface so tests assert the generated scripts without registering
// anything. Non-Windows builds get a stub scheduler (D30).
package sched

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"away/internal/job"
)

// DefaultTimeout bounds each PowerShell invocation.
const DefaultTimeout = 30 * time.Second

// DefaultName is the primary task name (D2).
const DefaultName = "away-tick"

// RepeatInterval is the periodic repeat of the second trigger.
const RepeatInterval = 15 * time.Minute

// ErrNotWindows is returned by the stub scheduler on non-Windows builds (D30).
var ErrNotWindows = errors.New("sched: task scheduler integration is Windows-only")

// errNotRegistered means no away-tick* task exists yet; Status reports
// Exists=false instead of failing.
var errNotRegistered = errors.New("sched: task away-tick is not registered (run away enable)")

// PowerShell runs one PowerShell script and returns its stdout. The real
// implementation shells out to powershell.exe with an explicit timeout;
// tests stub it to capture the generated cmdlet script.
type PowerShell interface {
	Output(ctx context.Context, script string) (string, error)
}

// Task implements job.Scheduler for one task name and executable path.
type Task struct {
	Name    string        // empty: DefaultName with the D2 username fallback
	ExePath string        // the binary tick-all launches; empty: os.Executable()
	PS      PowerShell    // nil: the real PowerShell runner
	Timeout time.Duration // nil-range: DefaultTimeout
}

// compile-time check against the frozen seam.
var _ job.Scheduler = (*Task)(nil)

// New returns a Task wired to the real PowerShell runner.
func New() *Task { return &Task{} }

func (t *Task) runner() PowerShell {
	if t.PS != nil {
		return t.PS
	}
	return realPowerShell{}
}

func (t *Task) timeout() time.Duration {
	if t.Timeout > 0 {
		return t.Timeout
	}
	return DefaultTimeout
}

func (t *Task) run(ctx context.Context, script string) (string, error) {
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := t.runner().Output(ctx, script)
	if err != nil {
		return out, err
	}
	return out, nil
}

func (t *Task) exe() (string, error) {
	if t.ExePath != "" {
		return t.ExePath, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("sched: resolve executable: %w", err)
	}
	return exe, nil
}

// quotePS single-quotes a string for PowerShell (single quotes doubled).
func quotePS(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// Enable registers (or re-registers with -Force) the away task. Per D2 the
// plain name is preferred; if an `away-tick` task already exists under a
// different user, the name gains the username suffix.
func (t *Task) Enable() error {
	exe, err := t.exe()
	if err != nil {
		return err
	}
	ctx := context.Background()
	// Name resolution: does any away-tick* task exist, and is the plain
	// name taken?
	out, err := t.run(ctx, "$ErrorActionPreference='Stop'; Get-ScheduledTask -TaskName "+quotePS("away-tick*")+
		" -ErrorAction SilentlyContinue | ForEach-Object { $_.TaskName }")
	if err != nil {
		return fmt.Errorf("sched: probe existing tasks: %w", err)
	}
	name := DefaultName
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == DefaultName {
			name = DefaultName + "-" + userName()
			break
		}
	}
	// WakeToRun (F5/spec section 8): set at creation; on re-register,
	// read the existing task's value and carry the user's tweak over
	// instead of clobbering it with a fresh settings object.
	wake := true // creation default (spec section 8 protective settings)
	wakeOut, err := t.run(ctx, buildWakeReadScript(name))
	if err != nil {
		return fmt.Errorf("sched: read existing task settings: %w", err)
	}
	switch strings.TrimSpace(wakeOut) {
	case "True":
		wake = true
	case "False":
		wake = false
	case "":
		// No existing task (or unreadable): creation default stands.
	default:
		if strings.EqualFold(strings.TrimSpace(wakeOut), "false") {
			wake = false
		}
	}
	script := buildRegisterScript(name, exe, wake)
	if _, err := t.run(ctx, script); err != nil {
		return fmt.Errorf("sched: register task %s: %w", name, err)
	}
	return nil
}

// buildWakeReadScript reads the existing task's WakeToRun (empty output
// when the task does not exist yet).
func buildWakeReadScript(name string) string {
	return `
$ErrorActionPreference = 'Stop'
$existing = Get-ScheduledTask -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if ($existing) { Write-Output $existing.Settings.WakeToRun }
`
}

// Disable disables the task (reversible; never deletes).
func (t *Task) Disable() error {
	name, err := t.resolveName(context.Background())
	if err != nil {
		return err
	}
	if _, err := t.run(context.Background(),
		"$ErrorActionPreference='Stop'; Disable-ScheduledTask -TaskName "+quotePS(name)); err != nil {
		return fmt.Errorf("sched: disable task %s: %w", name, err)
	}
	return nil
}

// Status reads the task back (read only): state, last/next run time and
// whether wake-to-run is set.
func (t *Task) Status() (job.TaskStatus, error) {
	name, err := t.resolveName(context.Background())
	if err != nil {
		if errors.Is(err, errNotRegistered) {
			return job.TaskStatus{}, nil
		}
		return job.TaskStatus{}, err
	}
	script := `
$ErrorActionPreference = 'Stop'
$task = Get-ScheduledTask -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if (-not $task) { Write-Output 'EXISTS=no'; exit 0 }
Write-Output 'EXISTS=yes'
Write-Output "STATE=$($task.State)"
Write-Output "WAKE=$($task.Settings.WakeToRun)"
Write-Output "IGNORENEW=$($task.Settings.MultipleInstances)"
$info = Get-ScheduledTaskInfo -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if ($info) {
  Write-Output "LAST=$($info.LastRunTime.ToString('o'))"
  Write-Output "NEXT=$($info.NextRunTime.ToString('o'))"
}
`
	out, err := t.run(context.Background(), script)
	if err != nil {
		return job.TaskStatus{}, fmt.Errorf("sched: query task %s: %w", name, err)
	}
	return parseStatus(out)
}

// resolveName finds which of the two D2 names is registered, for
// disable/status. Empty result means the task does not exist yet.
func (t *Task) resolveName(ctx context.Context) (string, error) {
	out, err := t.run(ctx, "$ErrorActionPreference='Stop'; Get-ScheduledTask -TaskName "+quotePS("away-tick*")+
		" -ErrorAction SilentlyContinue | ForEach-Object { $_.TaskName }")
	if err != nil {
		return "", fmt.Errorf("sched: probe existing tasks: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == DefaultName || line == DefaultName+"-"+userName() {
			return line, nil
		}
	}
	return "", errNotRegistered
}

// buildRegisterScript is the one place the cmdlet arguments live; tests
// assert on it (D29: no XML anywhere, triggers as objects). Parameter
// names are the verified PS 5.1 cmdlet names (D34), NOT the XML/CIM
// property names. $ErrorActionPreference='Stop' ensures a mid-script
// cmdlet failure cannot exit 0 behind a later succeeding statement.
func buildRegisterScript(name, exe string, wake bool) string {
	wakeArg := "-WakeToRun:$false"
	if wake {
		wakeArg = "-WakeToRun"
	}
	return `
$ErrorActionPreference = 'Stop'
$name = ` + quotePS(name) + `
$t1 = New-ScheduledTaskTrigger -AtLogOn
$t2 = New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 15)
$s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds 0) -StartWhenAvailable ` + wakeArg + ` -MultipleInstances IgnoreNew -Hidden
$a = New-ScheduledTaskAction -Execute ` + quotePS(exe) + ` -Argument 'tick-all'
Register-ScheduledTask -TaskName $name -Trigger $t1,$t2 -Settings $s -Action $a -Force | Out-Null
`
}

// parseStatus reads the KEY=value lines Status emits.
func parseStatus(out string) (job.TaskStatus, error) {
	var ts job.TaskStatus
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "EXISTS":
			ts.Exists = v == "yes"
		case "STATE":
			ts.Enabled = v == "Ready" || v == "Running"
		case "WAKE":
			ts.WakeToRun = v == "True"
		case "IGNORENEW":
			ts.InstancesIgnoreNew = v == "IgnoreNew"
		case "LAST":
			if p, err := time.Parse(time.RFC3339, v); err == nil && p.Year() > 1 {
				ts.LastRun = &p
			}
		case "NEXT":
			if p, err := time.Parse(time.RFC3339, v); err == nil && p.Year() > 1 {
				ts.NextRun = &p
			}
		}
	}
	return ts, nil
}

func cut(s, sep string) (string, string, bool) {
	i := strings.Index(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// userName is the D2 username suffix source.
func userName() string {
	if v := os.Getenv("USERNAME"); v != "" {
		return v
	}
	if v := os.Getenv("USER"); v != "" {
		return v
	}
	return "user"
}
