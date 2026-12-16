// Scheduler commands (away-spec.md section 8, decisions D2, D29, D30):
// `away enable` registers the away-tick scheduled task through the PowerShell
// ScheduledTasks cmdlets, `away disable` disables it. Both are thin wrappers
// over the frozen job.Scheduler seam (internal/sched); tests inject a stub
// via Config.Scheduler.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	awayconfig "away/internal/config"
	"away/internal/job"
	"away/internal/log"
	"away/internal/sched"
	"away/internal/terminate"
	"away/internal/tick"
)

// WakeReminder is printed whenever the task's wake-to-run state matters:
// away sets it at enable and preserves the existing value on re-enable,
// so a manual Task Scheduler tweak survives `away enable` (spec section 8).
const WakeReminder = "note: wake-to-run is set by away at enable and preserved on re-enable (changeable in Task Scheduler)"

// scheduler builds the Scheduler for enable/disable, honouring the test seam.
func scheduler(cfg Config) (job.Scheduler, error) {
	if cfg.Scheduler != nil {
		return cfg.Scheduler, nil
	}
	return sched.New(), nil
}

// runEnable registers (or refreshes) the scheduled task.
func runEnable(cfg Config, out, errw io.Writer, argv []string) int {
	if code := noArgsCmd("enable", argv, "away enable", out, errw); code != -1 {
		return code
	}
	s, err := scheduler(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	// Honour the configured restart interval (idle config knob) when
	// registering the scheduled task, and print the same interval.
	every := awayconfig.DefaultRestartEveryMinutes
	dir, _ := stateDir(cfg)
	if cf, _ := awayconfig.Load(dir); cf != nil && cf.Task.RestartEveryMinutes > 0 {
		every = cf.Task.RestartEveryMinutes
	}
	if ts, ok := s.(*sched.Task); ok {
		ts.RepeatInterval = time.Duration(every) * time.Minute
	}
	registeredMsg := fmt.Sprintf("scheduled task registered (logon + every %dm): tick-all starts with the task", every)
	if err := s.Enable(); err != nil {
		if !sched.IsAccessDenied(err) {
			fmt.Fprintf(errw, "away enable: %v\n", err)
			return ExitRejected
		}
		// Elevated path (owner request, 2026-12-13): registering the
		// scheduled task needs administrator rights; retry through
		// Start-Process -Verb RunAs with a clear message on decline.
		fmt.Fprintln(errw, "away enable: registering the scheduled task needs administrator rights")
		fmt.Fprintln(errw, "retrying in an elevated process (accept the User Account Control prompt)...")
		elevator, canElevate := s.(interface{ ElevateEnable() error })
		if !canElevate {
			fmt.Fprintln(errw, "elevation is unavailable in this environment; re-run `away enable` from an administrator terminal")
			return ExitRejected
		}
		if eerr := elevator.ElevateEnable(); eerr != nil {
			fmt.Fprintf(errw, "away enable: %v\n", eerr)
			fmt.Fprintln(errw, "if you declined the elevation prompt (or it timed out), re-run `away enable` from an administrator terminal")
			return ExitRejected
		}
		fmt.Fprintf(out, "scheduled task registered via the elevated process (logon + every %dm): tick-all starts with the task\n", every)
		clearDisableRequest(dir, errw)
		fmt.Fprintln(out, WakeReminder)
		return ExitOK
	}
	clearDisableRequest(dir, errw)
	fmt.Fprintln(out, registeredMsg)
	fmt.Fprintln(out, WakeReminder)
	return ExitOK
}

// clearDisableRequest removes the persistent disable stop request once
// the task is enabled again (D60). A failure is a warning, not an enable
// failure: the task is already registered.
func clearDisableRequest(dir string, errw io.Writer) {
	if dir == "" {
		return
	}
	if err := tick.ClearDisable(dir); err != nil {
		fmt.Fprintf(errw, "away enable: warning: cannot clear stop request: %v\n", err)
	}
}

// runDisable disables the scheduled task (reversible, never deletes) and
// writes the persistent stop request that makes live tick supervisors
// finish the run in flight (if any) and exit without starting another
// (D60). Manual `away run` processes and jobs are unaffected, and
// disable does not wait for a run to finish.
func runDisable(cfg Config, out, errw io.Writer, argv []string) int {
	if code := noArgsCmd("disable", argv, "away disable", out, errw); code != -1 {
		return code
	}
	s, err := scheduler(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	if err := s.Disable(); err != nil {
		fmt.Fprintf(errw, "away disable: %v\n", err)
		return ExitRejected
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away disable: %v\n", err)
		return ExitRejected
	}
	if err := tick.RequestDisable(dir); err != nil {
		fmt.Fprintf(errw, "away disable: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintln(out, "scheduled task disabled (re-enable with: away enable)")
	return ExitOK
}

// runStatusTask reports the task state for `away status` (read-only). It
// never fails the status command: a scheduler error is a printed warning.
func runStatusTask(cfg Config, out io.Writer) {
	s, err := scheduler(cfg)
	if err != nil {
		fmt.Fprintf(out, "task: %v\n", err)
		return
	}
	ts, err := s.Status()
	if err != nil {
		fmt.Fprintf(out, "task: %v\n", err)
		return
	}
	if !ts.Exists {
		fmt.Fprintln(out, "task: not registered (run: away enable)")
		printTickerStopping(out, cfg)
		return
	}
	state := "disabled"
	if ts.Enabled {
		state = "enabled"
	}
	last, next := "never", "unknown"
	if ts.LastRun != nil {
		last = ts.LastRun.Local().Format("2006-01-02 15:04:05")
	}
	if !ts.Enabled {
		// A disabled task has no next run time (D60).
		next = "-"
	} else if ts.NextRun != nil {
		next = ts.NextRun.Local().Format("2006-01-02 15:04:05")
	}
	wake := "no"
	if ts.WakeToRun {
		wake = "yes"
	}
	fmt.Fprintf(out, "task: %s, last run %s, next run %s, wake-to-run: %s\n", state, last, next, wake)
	if line := otherExeLine(s); line != "" {
		fmt.Fprintln(out, line)
	}
	if line := tickVersionLine(cfg); line != "" {
		fmt.Fprintln(out, line)
	}
	printTickerStopping(out, cfg)
	fmt.Fprintln(out, WakeReminder)
}

// tickerStoppingLines returns one line per live tick supervisor that is
// still finishing its run after `away disable` (D60): the stop request
// is present and the process is registered as running a job.
func tickerStoppingLines(dir string) []string {
	if dir == "" || !tick.DisableRequested(dir) {
		return nil
	}
	var lines []string
	for _, e := range terminate.TickWorkers(dir) {
		if e.JobID == "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("ticker: stopping after %s (pid %d)", e.JobID, e.PID))
	}
	return lines
}

// printTickerStopping prints the ticker finishing lines for status/info.
func printTickerStopping(out io.Writer, cfg Config) {
	dir, err := stateDir(cfg)
	if err != nil {
		return
	}
	for _, line := range tickerStoppingLines(dir) {
		fmt.Fprintln(out, line)
	}
}

// tickVersionLine names the away build the scheduled task last ran and
// warns when it is not this one. The task runs the installed binary,
// which can lag the build the owner just made: a build that predates
// run logs cannot write one, so a job then fails with no log at all.
// The version comes from the tick_start line the supervisor writes on
// every tick (older builds write none, which is itself the warning).
func tickVersionLine(cfg Config) string {
	dir, err := stateDir(cfg)
	if err != nil {
		return ""
	}
	tickVer, found := log.TickVersion(dir)
	if !found {
		return ""
	}
	self := cfg.Version
	if self == "" {
		self = VersionFallback
	}
	switch {
	case tickVer == "":
		return "note: the last tick ran an away that records no version (older build): run make install, its runs leave no run logs"
	case tickVer == self:
		return "last tick: away " + tickVer
	default:
		return fmt.Sprintf("note: the last tick ran away %s (this build is %s): run make install, the task's older away leaves no run logs", tickVer, self)
	}
}

// otherExeLine says so when the scheduled task starts another binary than
// this one: its runs then follow that version, not this one (D54). Call it
// after s.Status(). Empty when they match or the program is unknown.
func otherExeLine(s job.Scheduler) string {
	r, ok := s.(interface{ RegisteredExe() string })
	if !ok || r.RegisteredExe() == "" {
		return ""
	}
	self, err := os.Executable()
	if err != nil || sameFile(self, r.RegisteredExe()) {
		return ""
	}
	fix := "to switch to this one: away enable"
	if !sched.Registrable(self) {
		fix = "to fix: away enable from the installed away"
	}
	return fmt.Sprintf("task runs another away: %s (this one: %s); %s",
		filepath.ToSlash(r.RegisteredExe()), filepath.ToSlash(self), fix)
}

func sameFile(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// stubScheduler is the cli test seam: a Scheduler that never touches
// PowerShell. Enable/Disable succeed; Status reports a registered task.
// The extra fields drive the elevated-enable path (Enable error, the
// ElevateEnable outcome, and whether elevation was attempted).
type stubScheduler struct {
	status job.TaskStatus
	err    error
	// enableErr is Enable's error; when it is an access-denied error
	// the cli retries through ElevateEnable (optional interface).
	enableErr error
	// elevateErr is ElevateEnable's error; elevateCalled is set true.
	elevateErr    error
	elevateCalled *bool
	exe           string // RegisteredExe
	actionExe     string // ActionExe (raw action path)
	lastResult    int
	hasLastResult bool
}

func (s stubScheduler) RegisteredExe() string { return s.exe }
func (s stubScheduler) ActionExe() string     { return s.actionExe }
func (s stubScheduler) LastTaskResult() (int, bool) {
	return s.lastResult, s.hasLastResult
}

func (s stubScheduler) Enable() error { return s.enableErr }
func (s stubScheduler) Disable() error {
	return nil
}
func (s stubScheduler) ElevateEnable() error {
	if s.elevateCalled != nil {
		*s.elevateCalled = true
	}
	return s.elevateErr
}
func (s stubScheduler) Status() (job.TaskStatus, error) {
	return s.status, s.err
}
