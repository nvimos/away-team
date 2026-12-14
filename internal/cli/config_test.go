// Tests for `away config` (TASK-333): seeded defaults, get/set grammar
// and exit codes, corrupt-file behaviour (exit 1 here, config_unusable
// elsewhere), and completion candidates.
package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	awayconfig "away/internal/config"
)

func configCall(t *testing.T, state string, args ...string) (int, string, string) {
	t.Helper()
	return logsCall(t, state, append([]string{"config"}, args...)...)
}

func TestConfigDumpSeedsDefaults(t *testing.T) {
	state := t.TempDir()
	code, out, errw := configCall(t, state)
	if code != ExitOK {
		t.Fatalf("dump code %d err %q", code, errw)
	}
	data, err := os.ReadFile(filepath.Join(state, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if out != string(data) {
		t.Fatalf("printed dump != written file:\n%q\nvs\n%q", out, data)
	}
	for _, tool := range awayconfig.Tools {
		if !strings.Contains(out, `"`+tool+`"`) {
			t.Fatalf("dump missing tool %q:\n%s", tool, out)
		}
	}
	if !strings.Contains(out, `"schema_version": 1`) {
		t.Fatalf("dump missing schema_version:\n%s", out)
	}
	// Second run prints without rewriting (bytes and mtime stable).
	before, _ := os.Stat(filepath.Join(state, "config.json"))
	code, out2, _ := configCall(t, state)
	after, _ := os.Stat(filepath.Join(state, "config.json"))
	if code != ExitOK || out2 != out {
		t.Fatalf("second dump code %d, same=%v", code, out2 == out)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("second dump rewrote the file")
	}
}

func TestConfigGetSet(t *testing.T) {
	state := t.TempDir()
	// get on a missing file prints the effective defaults, writes nothing.
	code, out, errw := configCall(t, state, "get", "tools.cmd")
	if code != ExitOK {
		t.Fatalf("get code %d err %q", code, errw)
	}
	if _, err := os.Stat(filepath.Join(state, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("get created the file (err %v)", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("get output not a JSON list: %q", out)
	}
	// set replaces, then + appends; printed output is what was stored.
	code, out, errw = configCall(t, state, "set", "tools.sh", `C:\mine\sh.exe`)
	if code != ExitOK || strings.TrimSpace(out) != `["C:\\mine\\sh.exe"]` {
		t.Fatalf("set replace: code %d out %q err %q", code, out, errw)
	}
	code, out, _ = configCall(t, state, "set", "tools.sh", `+%ProgramFiles%\Git\usr\bin`)
	if code != ExitOK || !strings.Contains(out, `C:\\mine\\sh.exe`) || !strings.Contains(out, `%ProgramFiles%`) {
		t.Fatalf("set append: code %d out %q", code, out)
	}
	code, out, _ = configCall(t, state, "get", "tools.sh")
	if code != ExitOK || strings.Count(out, ",") < 1 {
		t.Fatalf("get after sets: code %d out %q", code, out)
	}
	// Stored verbatim, %VAR% unexpanded in the file.
	data, _ := os.ReadFile(filepath.Join(state, "config.json"))
	if !strings.Contains(string(data), `%ProgramFiles%`) {
		t.Fatalf("file lost verbatim %%VAR%% entry:\n%s", data)
	}
}

func TestConfigUsageErrors(t *testing.T) {
	state := t.TempDir()
	cases := [][]string{
		{"get"},
		{"get", "tools.sh", "extra"},
		{"get", "sh"},
		{"get", "tools.nope"},
		{"set", "tools.sh"},
		{"set", "tools.sh", "+"},
		{"set", "tools.sh", `C:\x`, "extra"},
		{"set", "bogus", `C:\x`},
		{"frobnicate"},
		{"--wat"},
	}
	for _, args := range cases {
		code, _, errw := configCall(t, state, args...)
		if code != ExitUsage {
			t.Errorf("config %v: code %d, want 2 (err %q)", args, code, errw)
		}
	}
	if _, err := os.Stat(filepath.Join(state, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("usage errors created a file (err %v)", err)
	}
}

func TestConfigCorruptExits1AndListLogs(t *testing.T) {
	state := t.TempDir()
	bad := `{"schema_version": 9, "tools": {}}`
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"get", "tools.sh"}, {"set", "tools.sh", `C:\x`}} {
		code, _, errw := configCall(t, state, args...)
		if code != ExitRejected {
			t.Errorf("config %v on corrupt file: code %d, want 1 (err %q)", args, code, errw)
		}
	}
	data, _ := os.ReadFile(filepath.Join(state, "config.json"))
	if string(data) != bad {
		t.Fatalf("corrupt file was reset/rewritten: %s", data)
	}
	// Elsewhere: list still works and logs config_unusable once.
	code, _, _ := logsCall(t, state, "list")
	if code != ExitOK {
		t.Fatalf("list with corrupt config: code %d", code)
	}
	logData, err := os.ReadFile(filepath.Join(state, "away.log"))
	if err != nil {
		t.Fatalf("away.log missing after list: %v", err)
	}
	if !strings.Contains(string(logData), "config_unusable") {
		t.Fatalf("away.log lacks config_unusable:\n%s", logData)
	}
}

func TestConfigHelpAndCompletion(t *testing.T) {
	state := t.TempDir()
	code, out, _ := logsCall(t, state, "config", "--help")
	if code != ExitOK || !strings.Contains(out, "away config") || !strings.Contains(out, "tools.sh") {
		t.Fatalf("config --help: code %d out %q", code, out)
	}
	// Stacked help mentions the command (task section).
	code, out, _ = logsCall(t, state, "-hhh")
	if code != ExitOK || !strings.Contains(out, "away config") {
		t.Fatalf("-hhh missing config: code %d", code)
	}
	// Completion: get/set and the tool keys are candidates.
	_, out, _ = logsCall(t, state, "__complete", "config", "")
	for _, want := range []string{"get", "set", "tools.sh", "tools.cmd"} {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if line == want {
				found = true
			}
		}
		if !found {
			t.Errorf("__complete config: %q not in %q", want, out)
		}
	}
}
