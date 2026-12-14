// Command away-tick-hidden is the hidden launcher the scheduled task
// runs (away-spec.md section 8, TASK-341): it starts its command line
// with Win32 flags that never show a window, waits for the process and
// exits with its exit code.
//
// It exists because Task Scheduler starts the console-subsystem
// away.exe in the interactive session, where Windows creates and shows
// a console window for it. This launcher is linked -H=windowsgui (GUI
// subsystem, so it gets no console window of its own) and starts the
// child with CREATE_NO_WINDOW plus STARTF_USESHOWWINDOW/SW_HIDE, so no
// window is ever created or shown. No scripting host (VBScript,
// wscript, mshta) is involved: the TASK-339 wrapper was replaced with
// this compiled launcher.
//
// Usage: away-tick-hidden.exe "<away path>" tick-all
// The arguments become the child's command line as given.
package main

import "os"

// Exit codes for the launcher's own failures. The child's exit code is
// passed through unchanged, so these appear only when nothing was
// started at all (Task Scheduler's LastTaskResult then says so).
const (
	exitUsage   = 2 // no command line given
	exitFailure = 1 // the child could not be started or reaped
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(exitUsage)
	}
	code, err := runHidden(os.Args[1:])
	if err != nil {
		// GUI subsystem: there is no console to print to, and the
		// launcher must never open a window to report in.
		os.Exit(exitFailure)
	}
	os.Exit(code)
}
