package cli

import (
	"bytes"
	"strings"
	"testing"

	"away/internal/job"
)

func TestInfoFlagsMissingActionExeAndLastResult(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	s := stubScheduler{
		status:        job.TaskStatus{Exists: true, Enabled: true},
		exe:           `C:\missing\away.exe`,
		actionExe:     `C:\missing\away-tick-hidden.exe`,
		lastResult:    0x80070002,
		hasLastResult: true,
	}
	printInfoRunner(&out, Config{Scheduler: s}, t.TempDir())
	got := out.String()
	if !strings.Contains(got, "task action exe does not exist") || !strings.Contains(got, `C:/missing/away-tick-hidden.exe`) {
		t.Errorf("missing exe not flagged:\n%s", got)
	}
	if !strings.Contains(got, "last result") || !strings.Contains(got, "0x80070002") {
		t.Errorf("last result missing:\n%s", got)
	}
	if !strings.Contains(got, "file not found") {
		t.Errorf("last result code not explained:\n%s", got)
	}
}

func TestEnableReportsConfiguredInterval(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	if code, _, errw := configCall(t, state, "set", "task.restart_every_minutes", "5"); code != ExitOK {
		t.Fatalf("config set: exit %d err %q", code, errw)
	}
	var o, e bytes.Buffer
	cfg := Config{Args: []string{"enable"}, StateDir: state, Scheduler: stubScheduler{}, Stdout: &o, Stderr: &e}
	if got := Main(cfg); got != ExitOK {
		t.Fatalf("enable exit %d stderr %q", got, e.String())
	}
	if !strings.Contains(o.String(), "every 5m") {
		t.Fatalf("enable output lacks configured 5m interval: %q", o.String())
	}
}

func TestParseTaskXMLCommand(t *testing.T) {
	t.Parallel()
	xml := `<Task><Actions><Exec><Command>"C:\dev\away.exe"</Command><Arguments>tick-all</Arguments></Exec></Actions></Task>`
	if got := parseTaskXMLCommand(xml); got != `C:\dev\away.exe` {
		t.Fatalf("command = %q", got)
	}
	if got := parseTaskXMLCommand("<Task></Task>"); got != "" {
		t.Fatalf("empty command = %q", got)
	}
}

func TestParseLastResultCSV(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		want int
		ok   bool
	}{
		`"away-tick","N/A","Ready","Interactive/Background","2026-12-15 20:00:00","0"`:           {0, true},
		`"away-tick","N/A","Ready","Interactive/Background","2026-12-15 20:00:00","-2147024894"`: {-2147024894, true},
		`"away-tick","N/A","Ready","Interactive/Background","2026-12-15 20:00:00","0x80070002"`:  {0x80070002, true},
		`bad`: {0, false},
	}
	for in, tc := range cases {
		got, ok := parseLastResultCSV(in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseLastResultCSV(%q) = %d,%v want %d,%v", in, got, ok, tc.want, tc.ok)
		}
	}
}
