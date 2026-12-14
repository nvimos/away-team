// Tests for `away config` (TASK-333): seeded defaults, get/set grammar
// and exit codes, corrupt-file behaviour (exit 1 here, config_unusable
// elsewhere), behaviour knobs, and completion candidates.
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
	t.Parallel()
	state := t.TempDir()
	code, out, errw := configCall(t, state)
	if code != ExitOK {
		t.Fatalf("dump code %d err %q", code, errw)
	}
	data, err := os.ReadFile(filepath.Join(state, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if out != string(data) {
		t.Fatalf("printed dump != written file:\n%q\nvs\n%q", out, data)
	}
	for _, tool := range awayconfig.Tools {
		if !strings.Contains(out, tool+" = [") {
			t.Fatalf("dump missing tool %q:\n%s", tool, out)
		}
	}
	if !strings.Contains(out, "schema_version = 1") {
		t.Fatalf("dump missing schema_version:\n%s", out)
	}
	for _, want := range []string{"idle_only = true", "hang_around = false", "restart_every_minutes = 15"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dump missing %q:\n%s", want, out)
		}
	}
	// Second run prints without rewriting (bytes and mtime stable).
	before, _ := os.Stat(filepath.Join(state, "config.toml"))
	code, out2, _ := configCall(t, state)
	after, _ := os.Stat(filepath.Join(state, "config.toml"))
	if code != ExitOK || out2 != out {
		t.Fatalf("second dump code %d, same=%v", code, out2 == out)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("second dump rewrote the file")
	}
}

func TestConfigGetSet(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	// get on a missing file prints the effective defaults, writes nothing.
	code, out, errw := configCall(t, state, "get", "tools.cmd")
	if code != ExitOK {
		t.Fatalf("get code %d err %q", code, errw)
	}
	if _, err := os.Stat(filepath.Join(state, "config.toml")); !os.IsNotExist(err) {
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
	data, _ := os.ReadFile(filepath.Join(state, "config.toml"))
	if !strings.Contains(string(data), `%ProgramFiles%`) {
		t.Fatalf("file lost verbatim %%VAR%% entry:\n%s", data)
	}
}

func TestConfigBehaviorKnobs(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	for _, tc := range []struct{ key, val, want string }{
		{"idle.idle_only", "false", "false"},
		{"idle.hang_around", "true", "true"},
		{"task.restart_every_minutes", "30", "30"},
	} {
		code, out, errw := configCall(t, state, "set", tc.key, tc.val)
		if code != ExitOK || strings.TrimSpace(out) != tc.want {
			t.Fatalf("set %s %s: code %d out %q err %q", tc.key, tc.val, code, out, errw)
		}
		code, out, errw = configCall(t, state, "get", tc.key)
		if code != ExitOK || strings.TrimSpace(out) != tc.want {
			t.Fatalf("get %s: code %d out %q err %q", tc.key, code, out, errw)
		}
	}
	data, _ := os.ReadFile(filepath.Join(state, "config.toml"))
	for _, want := range []string{"idle_only = false", "hang_around = true", "restart_every_minutes = 30"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("config.toml missing %q:\n%s", want, data)
		}
	}
	// Defaults when the file is absent.
	empty := t.TempDir()
	for key, want := range map[string]string{
		"idle.idle_only":             "true",
		"idle.hang_around":           "false",
		"task.restart_every_minutes": "15",
	} {
		code, out, _ := configCall(t, empty, "get", key)
		if code != ExitOK || strings.TrimSpace(out) != want {
			t.Fatalf("default get %s = %q (code %d), want %q", key, out, code, want)
		}
	}
}

func TestConfigUsageErrors(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	cases := [][]string{
		{"get"},
		{"get", "tools.sh", "extra"},
		{"get", "sh"},
		{"get", "tools.nope"},
		{"get", "idle.nope"},
		{"set", "tools.sh"},
		{"set", "tools.sh", "+"},
		{"set", "tools.sh", `C:\x`, "extra"},
		{"set", "bogus", `C:\x`},
		{"set", "idle.idle_only", "maybe"},
		{"set", "task.restart_every_minutes", "0"},
		{"set", "task.restart_every_minutes", "abc"},
		{"frobnicate"},
		{"--wat"},
	}
	for _, args := range cases {
		code, _, errw := configCall(t, state, args...)
		if code != ExitUsage {
			t.Errorf("config %v: code %d, want 2 (err %q)", args, code, errw)
		}
	}
	if _, err := os.Stat(filepath.Join(state, "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("usage errors created a file (err %v)", err)
	}
}

func TestConfigCorruptExits1AndListLogs(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	bad := "schema_version = 9\n"
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "config.toml"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"get", "tools.sh"}, {"set", "tools.sh", `C:\x`}} {
		code, _, errw := configCall(t, state, args...)
		if code != ExitRejected {
			t.Errorf("config %v on corrupt file: code %d, want 1 (err %q)", args, code, errw)
		}
	}
	data, _ := os.ReadFile(filepath.Join(state, "config.toml"))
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
	t.Parallel()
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
	// Completion: get/set and the key names are candidates.
	_, out, _ = logsCall(t, state, "__complete", "config", "")
	for _, want := range []string{"get", "set", "tools.sh", "tools.cmd", "idle.idle_only", "idle.hang_around", "task.restart_every_minutes"} {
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
