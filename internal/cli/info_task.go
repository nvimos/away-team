package cli

import (
	"context"
	"encoding/csv"
	"errors"
	"os/exec"
	"strconv"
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

// quickTask is what the fast schtasks XML query reads back.
type quickTask struct {
	state string
	exe   string // raw action <Command>
	name  string // task name found
	ok    bool
}

// quickTaskProbe asks schtasks.exe for the scheduled task state and
// action exe (~0.2 s) instead of the PowerShell launches of
// Scheduler.Status (~8 s). ok is false when schtasks is unavailable or
// its answer is unclear. Not found is told by a nonzero exit with no
// XML, never by localized text.
func quickTaskProbe() quickTask {
	for _, name := range sched.TaskNames() {
		out, exit, err := schtasksQuery(name)
		if err != nil {
			return quickTask{}
		}
		if exit != 0 {
			if len(strings.TrimSpace(string(out))) == 0 {
				continue // no XML: task not found under this name
			}
			return quickTask{}
		}
		state, ok := parseTaskXMLState(string(out))
		if !ok {
			return quickTask{}
		}
		return quickTask{state: state, exe: parseTaskXMLCommand(string(out)), name: name, ok: true}
	}
	return quickTask{state: "not registered (run: away enable)", ok: true}
}

// quickTaskState keeps the old two-value form for tests and callers that
// only need the state word.
func quickTaskState() (state string, ok bool) {
	q := quickTaskProbe()
	return q.state, q.ok
}

// schtasksCSVQuery runs `schtasks /Query /TN <name> /FO CSV /NH` for the
// last-result column (the XML export has no runtime result). Tests replace it.
var schtasksCSVQuery = realSchtasksCSVQuery

func realSchtasksCSVQuery(name string) (out []byte, exit int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err = exec.CommandContext(ctx, "schtasks.exe", "/Query", "/TN", name, "/FO", "CSV", "/NH").Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, exitErr.ExitCode(), nil
	}
	return out, 0, err
}

// parseLastResultCSV reads the Last Result column (index 5) of one CSV row.
func parseLastResultCSV(out string) (int, bool) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1
	rec, err := r.Read()
	if err != nil || len(rec) < 6 {
		return 0, false
	}
	tok := strings.TrimSpace(rec[5])
	if strings.HasPrefix(tok, "0x") || strings.HasPrefix(tok, "0X") {
		n, err := strconv.ParseInt(tok[2:], 16, 64)
		return int(n), err == nil
	}
	n, err := strconv.Atoi(tok)
	return n, err == nil
}

func quickLastResult(name string) (int, bool) {
	out, exit, err := schtasksCSVQuery(name)
	if err != nil || exit != 0 {
		return 0, false
	}
	return parseLastResultCSV(string(out))
}

// parseTaskXMLCommand reads <Command> (the action executable) out of
// task XML; empty when absent.
func parseTaskXMLCommand(xml string) string {
	xml = strings.ReplaceAll(xml, "\x00", "")
	start := strings.Index(xml, "<Command>")
	if start < 0 {
		return ""
	}
	rest := xml[start+len("<Command>"):]
	end := strings.Index(rest, "</Command>")
	if end < 0 {
		return ""
	}
	cmd := strings.TrimSpace(rest[:end])
	cmd = strings.Trim(cmd, `"`)
	return cmd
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
