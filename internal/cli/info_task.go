package cli

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"away/internal/sched"
)

// schtasksQuery runs `schtasks /Query /TN <name> /XML` and returns its
// stdout and exit code. A non-nil error means the process could not run or
// be waited on (exit code unknown). Tests replace it.
var schtasksQuery = realSchtasksQuery

func realSchtasksQuery(name string) (out []byte, exit int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err = exec.CommandContext(ctx, "schtasks.exe", "/Query", "/TN", name, "/XML").Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, exitErr.ExitCode(), nil
	}
	return out, 0, err
}

// quickTaskState asks schtasks.exe for the scheduled task state (~0.2 s)
// instead of the two PowerShell launches of Scheduler.Status (~8 s).
// state is "enabled", "disabled" or "not registered"; ok is false when
// schtasks is unavailable or its answer is unclear, so the caller falls
// back to the scheduler. Not found is told by a nonzero exit with no XML,
// never by localized text.
func quickTaskState() (state string, ok bool) {
	for _, name := range sched.TaskNames() {
		out, exit, err := schtasksQuery(name)
		if err != nil {
			return "", false
		}
		if exit != 0 {
			if len(strings.TrimSpace(string(out))) == 0 {
				continue // no XML: task not found under this name
			}
			return "", false
		}
		return parseTaskXMLState(string(out))
	}
	return "not registered (run: away enable)", true
}

// parseTaskXMLState reads <Enabled> under <Settings> of task XML; absent
// means enabled. Output without a <Task> element is unclear (ok=false).
func parseTaskXMLState(xml string) (string, bool) {
	xml = strings.ReplaceAll(xml, "\x00", "") // UTF-16 bytes read as bytes
	if !strings.Contains(xml, "<Task") {
		return "", false
	}
	start := strings.Index(xml, "<Settings>")
	end := strings.Index(xml, "</Settings>")
	if start >= 0 && end > start {
		settings := xml[start:end]
		if strings.Contains(settings, "<Enabled>false</Enabled>") {
			return "disabled", true
		}
	}
	return "enabled", true
}
