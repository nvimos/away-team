// Package sched manages the Windows scheduled task that runs
// `away tick-all` (away-spec.md section 8, decision D29):
//
//   - Task name `away-tick-<username>` (spec section 8, F6): one
//     canonical per-user name, so enable never forks a second task
//     beside a same-user plain `away-tick`. Disable/status still
//     resolve a legacy plain task when the canonical one is absent.
//   - Task creation and updates go exclusively through the PowerShell
//     ScheduledTasks cmdlets (`Register-ScheduledTask`, `Get-ScheduledTask`,
//     `Enable-ScheduledTask`, `Disable-ScheduledTask`). No XML file is ever
//     written, read or stored; triggers are passed as objects built with
//     `New-ScheduledTaskTrigger`.
//   - Triggers: user logon plus a 15-minute repeat (ONIDLE dropped).
//   - Action: direct `<away path>` with argument `tick-all` (TASK-342).
//     The Windows away.exe is itself a GUI-subsystem binary (-H=windowsgui):
//     Task Scheduler launches it with no console window, and tick-all skips
//     the parent-console attach in internal/cli. Status still unwraps a
//     legacy TASK-341 launcher action to its away path and treats a legacy
//     TASK-339 wscript action as unknown, so the D54 other-binary warning
//     keeps comparing away paths.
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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"away/internal/job"
)

// DefaultTimeout bounds each PowerShell invocation.
const DefaultTimeout = 30 * time.Second

// DefaultName is the task-name prefix; the canonical task name is
// DefaultName + "-" + username (spec section 8). The plain prefix
// alone is the legacy (pre-F6) name, resolved only as a fallback.
const DefaultName = "away-tick"

// RepeatInterval is the periodic repeat of the second trigger.
const RepeatInterval = 15 * time.Minute

// ErrNotWindows is returned by the stub scheduler on non-Windows builds (D30).
var ErrNotWindows = errors.New("sched: task scheduler integration is Windows-only")

// errNotRegistered means no away-tick-<username> (or legacy plain)
// task exists yet; Status reports Exists=false instead of failing.
var errNotRegistered = errors.New("sched: task away-tick-<username> is not registered (run away enable)")

// PowerShell runs one PowerShell script and returns its stdout. The real
// implementation shells out to powershell.exe with an explicit timeout;
// tests stub it to capture the generated cmdlet script.
type PowerShell interface {
	Output(ctx context.Context, script string) (string, error)
}

// Task implements job.Scheduler for one task name and executable path.
type Task struct {
	Name           string        // empty: canonical away-tick-<username>; explicit value overrides (tests)
	ExePath        string        // the binary tick-all launches; empty: os.Executable()
	PS             PowerShell    // nil: the real PowerShell runner
	Timeout        time.Duration // nil-range: DefaultTimeout
	RepeatInterval time.Duration // periodic repeat of the second trigger; 0 = DefaultRepeatInterval

	registeredExe   string // read back by Status (away path, legacy unwrapped)
	actionExe       string // raw action Execute path from the last Status call
	triggerArgs     string // action arguments read by Status
	triggerUser     string // principal user read by Status
	triggerInterval time.Duration
	triggerKnown    bool
	lastResult      int // LastTaskResult from the last Status call
	hasLastResult   bool
}

// taskName is the canonical spec section 8 name (F6).
// repeatMinutes returns the task's repeat interval in minutes, defaulting
// to RepeatInterval when unset.
func (t *Task) repeatMinutes() int {
	m := int(t.RepeatInterval / time.Minute)
	if m <= 0 {
		m = int(RepeatInterval / time.Minute)
	}
	return m
}

func (t *Task) taskName() string {
	if t.Name != "" {
		return t.Name
	}
	return DefaultName + "-" + userName()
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

// Enable registers (or re-registers with -Force) the away task under
// the canonical spec section 8 name `away-tick-<username>` (F6). The
// old D2 probe-and-fallback forked a second enabled task whenever a
// same-user plain `away-tick` already existed; the canonical name
// removes that whole class. (A pre-F6 plain task is left untouched:
// it may belong to another Windows account sharing this binary.)
func (t *Task) Enable() error {
	exe, err := t.exe()
	if err != nil {
		return err
	}
	if underTemp(exe) {
		return fmt.Errorf("%w: %s; run the installed away (make install)", ErrTempExe, filepath.ToSlash(exe))
	}
	ctx := context.Background()
	name := t.taskName()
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
	script := buildRegisterScript(name, exe, wake, t.repeatMinutes())
	if _, err := t.run(ctx, script); err != nil {
		return fmt.Errorf("sched: register task %s: %w", name, err)
	}
	return nil
}

// ErrTempExe refuses to register a binary under the temp folder: a test
// build there would keep running every scheduled job with old code long
// after newer versions are installed (D54).
var ErrTempExe = errors.New("sched: not registering an away binary in the temp folder")

// Registrable reports whether Enable accepts this binary.
func Registrable(exe string) bool { return !underTemp(exe) }

// underTemp reports whether p is inside the temp folder. Both sides are
// resolved, since TEMP may be a short (8.3) path.
func underTemp(p string) bool {
	rel, err := filepath.Rel(realPath(os.TempDir()), realPath(p))
	return err == nil && filepath.IsLocal(rel)
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// RegisteredExe is the away program the task starts, as read by the last
// Status call; a legacy hidden launcher action (TASK-341) is unwrapped to
// its away path, so this names the binary the tick actually runs. Empty
// when unknown. job.TaskStatus is frozen, so it is not a field there.
func (t *Task) RegisteredExe() string { return t.registeredExe }

// ActionExe is the raw Execute path the task action names (before legacy
// launcher unwrapping); empty when unknown. Used to flag a missing exe.
func (t *Task) ActionExe() string { return t.actionExe }

// LastTaskResult returns the task's LastTaskResult and whether Status
// read one. A nonzero value means the last run failed.
func (t *Task) LastTaskResult() (int, bool) { return t.lastResult, t.hasLastResult }

// buildWakeReadScript reads the existing task's WakeToRun (empty output
// when the task does not exist yet). PS 5.1 exits 1 on a missing task
// even with -ErrorAction SilentlyContinue, so the lookup is wrapped in
// try/catch with -ErrorAction Stop: the catch is the "no task" case.
func buildWakeReadScript(name string) string {
	return `
$ErrorActionPreference = 'Stop'
$existing = $null
try { $existing = Get-ScheduledTask -TaskName ` + quotePS(name) + ` -ErrorAction Stop } catch {}
if ($existing) { Write-Output $existing.Settings.WakeToRun }
exit 0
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
	t.registeredExe = ""
	t.actionExe = ""
	t.lastResult = 0
	t.hasLastResult = false
	name, err := t.resolveName(context.Background())
	if err != nil {
		if errors.Is(err, errNotRegistered) {
			return job.TaskStatus{}, nil
		}
		return job.TaskStatus{}, err
	}
	// ARGS= is read back for legacy actions: a TASK-341 launcher action
	// carries the away path as its first argument token, which
	// resolveRegisteredExe unwraps. A direct action leaves it as tick-all
	// and the unwrap falls through. USER= and INTERVAL= feed the trigger
	// drift checks (TASK-367).
	script := `
$ErrorActionPreference = 'Stop'
$task = Get-ScheduledTask -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if (-not $task) { Write-Output 'EXISTS=no'; exit 0 }
Write-Output 'EXISTS=yes'
Write-Output "STATE=$($task.State)"
Write-Output "EXE=$(@($task.Actions)[0].Execute)"
Write-Output "ARGS=$(@($task.Actions)[0].Arguments)"
Write-Output "USER=$($task.Principal.UserId)"
$iv = ''
foreach ($tr in @($task.Triggers)) { if ($tr.Repetition -and $tr.Repetition.Interval) { $iv = $tr.Repetition.Interval.ToString(); break } }
Write-Output "INTERVAL=$iv"
Write-Output "WAKE=$($task.Settings.WakeToRun)"
Write-Output "IGNORENEW=$($task.Settings.MultipleInstances)"
$info = Get-ScheduledTaskInfo -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if ($info) {
  Write-Output "LAST=$($info.LastRunTime.ToString('o'))"
  Write-Output "NEXT=$($info.NextRunTime.ToString('o'))"
  Write-Output "RESULT=$($info.LastTaskResult)"
}
`
	out, err := t.run(context.Background(), script)
	if err != nil {
		return job.TaskStatus{}, fmt.Errorf("sched: query task %s: %w", name, err)
	}
	var exe, args string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "EXE="); ok {
			// A path Task Scheduler hands back quoted is unquoted
			// here; ARGS is never trimmed, its quotes are a legacy
			// launcher action's own argument quoting (TASK-341).
			exe = strings.Trim(v, `"`)
		}
		if v, ok := strings.CutPrefix(line, "ARGS="); ok {
			args = v
			t.triggerArgs = v
		}
		if v, ok := strings.CutPrefix(line, "USER="); ok {
			t.triggerUser = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "INTERVAL="); ok {
			t.triggerInterval = parsePSInterval(strings.TrimSpace(v))
		}
		if v, ok := strings.CutPrefix(line, "RESULT="); ok {
			if n, perr := strconv.Atoi(strings.TrimSpace(v)); perr == nil {
				t.lastResult, t.hasLastResult = n, true
			}
		}
	}
	t.actionExe = exe
	t.registeredExe = resolveRegisteredExe(exe, args)
	t.triggerKnown = true
	return parseStatus(out)
}

// TriggerInfo exposes the action arguments, principal user and repeat
// interval read by the last Status call (TASK-367 trigger drift checks).
func (t *Task) TriggerInfo() (interval time.Duration, args, user string, ok bool) {
	return t.triggerInterval, t.triggerArgs, t.triggerUser, t.triggerKnown
}

// parsePSInterval parses the ISO-8601-ish Repetition.Interval strings
// PowerShell prints (PT15M, PT1H30M) into a duration; 0 when unclear.
func parsePSInterval(s string) time.Duration {
	up := strings.ToUpper(strings.TrimSpace(s))
	if up == "" || !strings.HasPrefix(up, "PT") {
		return 0
	}
	rest := strings.TrimPrefix(up, "PT")
	var total time.Duration
	num := ""
	for _, r := range rest {
		if r >= '0' && r <= '9' {
			num += string(r)
			continue
		}
		n, err := strconv.Atoi(num)
		if err != nil {
			return 0
		}
		switch r {
		case 'H':
			total += time.Duration(n) * time.Hour
		case 'M':
			total += time.Duration(n) * time.Minute
		case 'S':
			total += time.Duration(n) * time.Second
		default:
			return 0
		}
		num = ""
	}
	return total
}

// resolveName finds the registered task for disable/status,
// canonical-first (F6): `away-tick-<username>` wins when both it and
// a legacy plain `away-tick` exist, so disable/status never act on
// the stale plain task while the canonical one keeps running. The
// plain name is only a fallback for pre-F6 tasks. Task-name compares
// are case-insensitive (Windows task names are).
func (t *Task) resolveName(ctx context.Context) (string, error) {
	out, err := t.run(ctx, "$ErrorActionPreference='Stop'; Get-ScheduledTask -TaskName "+quotePS("away-tick*")+
		" -ErrorAction SilentlyContinue | ForEach-Object { $_.TaskName }")
	if err != nil {
		return "", fmt.Errorf("sched: probe existing tasks: %w", err)
	}
	var legacy string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.EqualFold(line, t.taskName()) {
			return line, nil
		}
		if strings.EqualFold(line, DefaultName) {
			legacy = line
		}
	}
	if legacy != "" {
		return legacy, nil
	}
	return "", errNotRegistered
}

// legacyLauncherName is the TASK-341 hidden launcher binary a still-
// registered task action may name. It is no longer built or installed
// (TASK-342): this build only recognizes that legacy action in Status so
// its away path can be unwrapped for the D54 other-binary warning.
const legacyLauncherName = "away-tick-hidden.exe"

// buildRegisterScript is the one place the cmdlet arguments live; tests
// assert on it (D29: no XML anywhere, triggers as objects). Parameter
// names are the verified PS 5.1 cmdlet names (D34), NOT the
// XML/CIM property names. $ErrorActionPreference='Stop' ensures a mid-script
// cmdlet failure cannot exit 0 behind a later succeeding statement.
//
// The action runs the registered away binary directly with `tick-all`
// (TASK-342). On Windows away.exe is a GUI-subsystem binary (-H=windowsgui),
// so Task Scheduler starts it with no console window; tick-all also skips
// the parent-console attach in internal/cli. No script file or second
// launcher binary is involved (the TASK-339 VBScript wrapper and the
// TASK-341 GUI launcher are both gone).
func buildRegisterScript(name, exe string, wake bool, minutes int) string {
	if minutes <= 0 {
		minutes = int(RepeatInterval / time.Minute)
	}
	wakeArg := "-WakeToRun:$false"
	if wake {
		wakeArg = "-WakeToRun"
	}
	return `
$ErrorActionPreference = 'Stop'
$name = ` + quotePS(name) + `
$exe = ` + quotePS(exe) + `
$t1 = New-ScheduledTaskTrigger -AtLogOn
$t2 = New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes ` + fmt.Sprintf("%d", minutes) + `)
$s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds 0) -StartWhenAvailable ` + wakeArg + ` -MultipleInstances IgnoreNew -Hidden
$a = New-ScheduledTaskAction -Execute $exe -Argument 'tick-all'
Register-ScheduledTask -TaskName $name -Trigger $t1,$t2 -Settings $s -Action $a -Force | Out-Null
`
}

// baseName is the last path element for either separator (status parses
// Windows paths regardless of the build host's separator rules).
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// legacyScriptHost is the TASK-339 action's host, recognized only so
// a still-registered VBScript action never reads as the away binary.
const legacyScriptHost = "wscript.exe"

// resolveRegisteredExe returns the away binary the task really starts:
// a direct action (the canonical TASK-342 form) reports it as registered;
// a legacy TASK-341 launcher action is unwrapped from its arguments, so
// the D54 other-binary warning keeps comparing away paths, not the
// launcher. A legacy TASK-339 wscript action resolves to unknown (empty)
// rather than to wscript.exe or to the .vbs file its arguments name:
// this build reads no VBScript, and unknown beats a program that would
// never match this binary. `away enable` refreshes either legacy action
// to the direct form.
func resolveRegisteredExe(exe, args string) string {
	switch strings.ToLower(baseName(exe)) {
	case legacyLauncherName, "away-tick-hidden":
		return launchedExe(args)
	case legacyScriptHost, "wscript":
		return ""
	default:
		return exe
	}
}

// launchedExe reads the away path out of a legacy TASK-341 launcher
// action's arguments: that register script wrote `"<away path>" tick-all`,
// so the first token — quoted when it holds spaces — is the program the
// task started. Empty when there is no such token.
func launchedExe(args string) string {
	s := strings.TrimSpace(args)
	if s == "" {
		return ""
	}
	if s[0] == '"' {
		end := strings.Index(s[1:], `"`)
		if end < 0 {
			return ""
		}
		return s[1 : 1+end]
	}
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i]
	}
	return s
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

// userName is the canonical task-name suffix source (spec section 8).
func userName() string {
	if v := os.Getenv("USERNAME"); v != "" {
		return v
	}
	if v := os.Getenv("USER"); v != "" {
		return v
	}
	return "user"
}

// IsAccessDenied reports whether err is the scheduled-task
// registration failure from a non-admin shell (HRESULT 0x80070005,
// "Access is denied"): the case the elevated retry covers.
func IsAccessDenied(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "access is denied") ||
		strings.Contains(msg, "0x80070005")
}

// buildElevateScript re-runs `away enable` in an elevated process
// (owner request, 2026-12-13): Start-Process -Verb RunAs shows the UAC
// prompt; -Wait -PassThru surfaces the elevated child's exit code. A
// declined prompt makes Start-Process throw, so PowerShell exits
// nonzero and the caller sees the failure.
func buildElevateScript(exe string) string {
	return "$ErrorActionPreference = 'Stop'\n" +
		"$p = Start-Process -FilePath " + quotePS(exe) +
		" -ArgumentList 'enable' -Verb RunAs -Wait -PassThru\n" +
		"exit $p.ExitCode\n"
}

// ElevateEnable registers the task through an elevated `away enable`
// child process. The child prints into its own console window; the
// parent only mirrors its exit code.
func (t *Task) ElevateEnable() error {
	exe, err := t.exe()
	if err != nil {
		return err
	}
	if _, err := t.run(context.Background(), buildElevateScript(exe)); err != nil {
		return fmt.Errorf("sched: elevated registration did not complete: %w", err)
	}
	return nil
}

// TaskNames lists the scheduled task names to look for, canonical
// `away-tick-<username>` first, then the legacy plain `away-tick`.
func TaskNames() []string {
	return []string{DefaultName + "-" + userName(), DefaultName}
}
