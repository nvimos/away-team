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
//   - Action: tick-all starts hidden (TASK-339). The task runs
//     `wscript.exe //B <wrapper>`; the register script writes the wrapper
//     (a three-line VBScript) next to the registered away binary, and it
//     launches `away.exe tick-all` with Shell.Run window style 0, so no
//     console window is ever shown. Status unwraps that action back to
//     the away path so the D54 other-binary warning keeps working.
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
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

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
	WrapperPath    string        // hidden launcher script (TASK-339); empty: beside ExePath
	PS             PowerShell    // nil: the real PowerShell runner
	Timeout        time.Duration // nil-range: DefaultTimeout
	RepeatInterval time.Duration // periodic repeat of the second trigger; 0 = DefaultRepeatInterval

	registeredExe string // read back by Status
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
	script := buildRegisterScript(name, exe, t.wrapper(exe), wake, t.repeatMinutes())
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
// Status call; the wrapper of a hidden action is unwrapped to its away
// path, so this names the binary the tick actually runs. Empty when
// unknown. job.TaskStatus is frozen, so it is not a field there.
func (t *Task) RegisteredExe() string { return t.registeredExe }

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
	name, err := t.resolveName(context.Background())
	if err != nil {
		if errors.Is(err, errNotRegistered) {
			return job.TaskStatus{}, nil
		}
		return job.TaskStatus{}, err
	}
	// ARGS= carries the hidden action's wrapper path (TASK-339); a legacy
	// direct action leaves it as tick-all and the unwrap falls through.
	script := `
$ErrorActionPreference = 'Stop'
$task = Get-ScheduledTask -TaskName ` + quotePS(name) + ` -ErrorAction SilentlyContinue
if (-not $task) { Write-Output 'EXISTS=no'; exit 0 }
Write-Output 'EXISTS=yes'
Write-Output "STATE=$($task.State)"
Write-Output "EXE=$(@($task.Actions)[0].Execute)"
Write-Output "ARGS=$(@($task.Actions)[0].Arguments)"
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
	var exe, args string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "EXE="); ok {
			exe = strings.Trim(v, `"`)
		}
		if v, ok := strings.CutPrefix(line, "ARGS="); ok {
			args = strings.Trim(v, `"`)
		}
	}
	t.registeredExe = resolveRegisteredExe(exe, args)
	return parseStatus(out)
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

// wrapperName is the hidden launcher script written beside the registered
// away binary (TASK-339): the scheduled task runs it through wscript.exe so
// no console window ever appears.
const wrapperName = "away-tick-hidden.vbs"

// wrapperPath is the launcher path for a registered exe: appended to the
// exe's own folder, keeping the exe's separator style (these are Windows
// paths on any build host, so no filepath.Join here).
func wrapperPath(exe string) string {
	if i := strings.LastIndexAny(exe, `/\`); i >= 0 {
		return exe[:i+1] + wrapperName
	}
	return wrapperName
}

// wrapper returns the launcher path for this task: the explicit override
// when set, else beside the registered exe.
func (t *Task) wrapper(exe string) string {
	if t.WrapperPath != "" {
		return t.WrapperPath
	}
	return wrapperPath(exe)
}

// buildRegisterScript is the one place the cmdlet arguments live; tests
// assert on it (D29: no XML anywhere, triggers as objects). Parameter
// names are the verified PS 5.1 cmdlet names (D34), NOT the XML/CIM
// property names. $ErrorActionPreference='Stop' ensures a mid-script
// cmdlet failure cannot exit 0 behind a later succeeding statement.
//
// The action is hidden (TASK-339): the script first rewrites the VBScript
// wrapper beside the exe, then registers `wscript.exe //B <wrapper>` as the
// task action instead of starting away directly. Windows allocates a console
// window for a console-subsystem exe (away.exe) whenever Task Scheduler
// starts it in the interactive session; wscript.exe is a GUI-subsystem host,
// so it gets no console at all, and its Shell.Run with window style 0 hands
// the child SW_HIDE in STARTUPINFO, so away's console is created hidden
// instead of flashing. bWaitOnReturn=False lets wscript exit right away.
func buildRegisterScript(name, exe, wrapper string, wake bool, minutes int) string {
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
$wrapper = ` + quotePS(wrapper) + `
$vbsRun = 'shell.Run """' + $exe + '"" tick-all", 0, False'
Set-Content -LiteralPath $wrapper -Encoding Unicode -Value @(
  "' away tick-all hidden launcher: written by away enable; re-run away enable to refresh it.",
  'Set shell = CreateObject("WScript.Shell")',
  $vbsRun
)
$t1 = New-ScheduledTaskTrigger -AtLogOn
$t2 = New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes ` + fmt.Sprintf("%d", minutes) + `)
$s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Seconds 0) -StartWhenAvailable ` + wakeArg + ` -MultipleInstances IgnoreNew -Hidden
$a = New-ScheduledTaskAction -Execute 'wscript.exe' -Argument ('//B "' + $wrapper + '"')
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

// hiddenHost reports whether a task action starts the hidden VBScript
// launcher rather than away directly (TASK-339).
func hiddenHost(exe string) bool {
	switch strings.ToLower(baseName(exe)) {
	case "wscript.exe", "wscript":
		return true
	}
	return false
}

// wrapperRunRe matches the generated wrapper's Run line:
// shell.Run """<exe>" tick-all", 0, False — the exe is double-quoted for
// the child command line, so it appears as "" pairs inside the VBScript
// string literal.
var wrapperRunRe = regexp.MustCompile(`Run\s+"""(.+?)""\s+tick-all`)

// resolveRegisteredExe returns the away binary the task really starts: a
// direct action reports it as registered; a hidden action is unwrapped from
// the generated wrapper so the D54 other-binary warning keeps comparing
// away paths, not wscript.exe (TASK-339). Unknown (empty) when the wrapper
// is missing or edited past recognition — better unknown than a bogus
// wscript.exe that would never match this binary.
func resolveRegisteredExe(exe, args string) string {
	if !hiddenHost(exe) {
		return exe
	}
	return wrappedExe(args)
}

// wrappedExe reads the away path out of the hidden launcher: args carry the
// wrapper file ("//B <path>", the flag tolerated either way), the wrapper
// carries the Run line. Empty when either step fails.
func wrappedExe(args string) string {
	path := strings.TrimSpace(args)
	if len(path) >= 3 && strings.EqualFold(path[:3], "//B") {
		path = strings.TrimSpace(path[3:])
	}
	path = strings.Trim(path, `"`)
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	m := wrapperRunRe.FindStringSubmatch(decodeWrapper(data))
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

// decodeWrapper returns the wrapper's text. Set-Content -Encoding Unicode
// (what the register script uses) writes UTF-16 with a BOM, which wscript
// reads natively; a hand-saved ANSI/UTF-8 copy needs no decoding.
func decodeWrapper(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return decodeUTF16(data[2:], false)
	}
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return decodeUTF16(data[2:], true)
	}
	return string(data)
}

func decodeUTF16(b []byte, bigEndian bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
	}
	return string(utf16.Decode(u))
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
