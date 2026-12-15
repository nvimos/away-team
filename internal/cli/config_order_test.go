// Tests for `away config` verb order (TASK-352): trailing set/get and
// bare key get are equivalent to the verb-first forms.
package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigTrailingSetAndBareKeyGet(t *testing.T) {
	t.Parallel()
	// Trailing set gives the same output and exit as set first.
	stateA, stateB := t.TempDir(), t.TempDir()
	codeA, outA, errA := configCall(t, stateA, "set", "task.restart_every_minutes", "5")
	codeB, outB, errB := configCall(t, stateB, "task.restart_every_minutes", "5", "set")
	if codeA != ExitOK || codeB != codeA || outA != outB || errA != errB {
		t.Fatalf("trailing set differs: set-first (%d,%q,%q) vs trailing (%d,%q,%q)",
			codeA, outA, errA, codeB, outB, errB)
	}
	dataA, _ := os.ReadFile(filepath.Join(stateA, "config.toml"))
	dataB, _ := os.ReadFile(filepath.Join(stateB, "config.toml"))
	if string(dataA) != string(dataB) || !strings.Contains(string(dataB), "restart_every_minutes = 5") {
		t.Fatalf("stored config differs after trailing set:\n%s\nvs\n%s", dataA, dataB)
	}
	// Trailing set for a tool list too.
	code, out, _ := configCall(t, stateB, "tools.sh", `C:\mine\sh.exe`, "set")
	if code != ExitOK || strings.TrimSpace(out) != `["C:\\mine\\sh.exe"]` {
		t.Fatalf("trailing tools.sh set: code %d out %q", code, out)
	}

	// trailing get and bare key equal get first.
	codeGet, outGet, _ := configCall(t, stateB, "get", "task.restart_every_minutes")
	codeTrail, outTrail, _ := configCall(t, stateB, "task.restart_every_minutes", "get")
	codeBare, outBare, _ := configCall(t, stateB, "task.restart_every_minutes")
	if codeGet != ExitOK || codeTrail != codeGet || outTrail != outGet || codeBare != codeGet || outBare != outGet {
		t.Fatalf("get forms differ: get (%d,%q) trailing (%d,%q) bare (%d,%q)",
			codeGet, outGet, codeTrail, outTrail, codeBare, outBare)
	}
	codeGet, outGet, _ = configCall(t, stateB, "get", "tools.sh")
	codeTrail, outTrail, _ = configCall(t, stateB, "tools.sh", "get")
	codeBare, outBare, _ = configCall(t, stateB, "tools.sh")
	if codeGet != ExitOK || codeTrail != codeGet || outTrail != outGet || codeBare != codeGet || outBare != outGet {
		t.Fatalf("tool get forms differ: get (%d,%q) trailing (%d,%q) bare (%d,%q)",
			codeGet, outGet, codeTrail, outTrail, codeBare, outBare)
	}
}

func TestConfigVerbOrderUsageErrors(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	cases := [][]string{
		{"task.restart_every_minutes", "5"},
		{"task.restart_every_minutes", "5", "get"},
		{"task.restart_every_minutes", "get", "extra"},
		{"task.restart_every_minutes", "get", "set"},
		{"task.restart_every_minutes", "5", "set", "extra"},
		{"task.restart_every_minutes", "set"},
		{"get", "task.restart_every_minutes", "set"},
		{"set", "task.restart_every_minutes", "5", "set"},
		{"frobnicate"},
		{"frobnicate", "get"},
		{"task.restart_every_minutes", "0", "set"},
		{"idle.idle_only", "maybe", "set"},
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

func TestConfigVerbOrderHelp(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	code, out, _ := logsCall(t, state, "config", "--help")
	if code != ExitOK || !strings.Contains(out, "<key> [get]") || !strings.Contains(out, "<key> <value> set") {
		t.Fatalf("config help missing trailing verb forms: code %d\n%s", code, out)
	}
	code, out, _ = logsCall(t, state, "-hhh")
	if code != ExitOK || !strings.Contains(out, "away config <key> [get]") {
		t.Fatalf("-hhh missing config trailing forms: code %d out %q", code, out)
	}
}
