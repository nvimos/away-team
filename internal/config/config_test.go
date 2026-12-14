package config

import (
	"os"
	"strings"
	"sync"
	"testing"
)

func resetOnce(t *testing.T) {
	t.Helper()
	unusableOnce = sync.Once{}
	t.Cleanup(func() { unusableOnce = sync.Once{} })
}

func TestLoadMissingAndDefaults(t *testing.T) {
	dir := t.TempDir()
	f, err := Load(dir)
	if err != nil || f != nil {
		t.Fatalf("Load(missing) = %v, %v; want nil, nil", f, err)
	}
	if got := Resolution(dir, nil); got != nil {
		t.Fatalf("Resolution(missing) = %v, want nil tier", got)
	}
	d := Defaults([]string{`ProgramFiles=C:\Program Files`, `SystemRoot=C:\Windows`})
	for _, tool := range Tools {
		if _, ok := d.Tools[tool]; !ok {
			t.Fatalf("Defaults missing tool %q: %v", tool, d.Tools)
		}
	}
	if got := d.Tools["cmd"]; len(got) != 1 || got[0] != `C:\Windows\System32` {
		t.Fatalf("Defaults cmd = %v", got)
	}
	if err := Write(dir, d); err != nil {
		t.Fatal(err)
	}
	back, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.SchemaVersion != SchemaVersion {
		t.Fatalf("roundtrip schema = %d", back.SchemaVersion)
	}
	b, err := back.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	onDisk, _ := os.ReadFile(Path(dir))
	if string(b) != string(onDisk) {
		t.Fatalf("canonical bytes differ:\n%s\nvs\n%s", b, onDisk)
	}
}

func TestParseStrict(t *testing.T) {
	bad := []struct{ name, doc string }{
		{"unknown top field", "schema_version = 1\ntools = {}\nbogus = 1\n"},
		{"unknown tool", "schema_version = 1\n\n[tools]\nzzz = []\n"},
		{"wrong version", "schema_version = 2\ntools = {}\n"},
		{"zero version", "tools = {}\n"},
		{"not toml", "nope"},
		{"list not strings", "schema_version = 1\n\n[tools]\nsh = [1]\n"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.doc)); err == nil {
				t.Fatalf("Parse(%s) succeeded, want error", tc.doc)
			}
		})
	}
	f, err := Parse([]byte("schema_version = 1\n\n[tools]\nsh = [\"%ProgramFiles%\\\\Git\\\\usr\\\\bin\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ToolList("sh"); len(got) != 1 || !strings.Contains(got[0], "%ProgramFiles%") {
		t.Fatalf("verbatim %%VAR%% entry lost: %v", got)
	}
}

func TestEffectiveFillsWithoutWriteBack(t *testing.T) {
	dir := t.TempDir()
	partial := &File{SchemaVersion: 1, Tools: map[string][]string{"sh": {`C:\mine`}}}
	if err := Write(dir, partial); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	eff := f.Effective([]string{`SystemRoot=C:\Windows`})
	if got := eff.ToolList("sh"); len(got) != 1 || got[0] != `C:\mine` {
		t.Fatalf("effective sh = %v, want the stored list", got)
	}
	if got := eff.ToolList("cmd"); len(got) != 1 || got[0] != `C:\Windows\System32` {
		t.Fatalf("effective cmd = %v, want built-in fill", got)
	}
	again, _ := Load(dir)
	if _, ok := again.Tools["cmd"]; ok {
		t.Fatal("effective fill leaked into the file's stored lists")
	}
	res := Resolution(dir, nil)
	if got := res["sh"]; len(got) != 1 || got[0] != `C:\mine` {
		t.Fatalf("Resolution sh = %v", got)
	}
	if _, ok := res["cmd"]; ok {
		t.Fatal("Resolution filled cmd from built-ins; tier 1 must stay file-only")
	}
}

func TestResolutionCorruptReportsOnce(t *testing.T) {
	resetOnce(t)
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("schema_version = 9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reports := 0
	report := func(error) { reports++ }
	for i := 0; i < 3; i++ {
		if got := Resolution(dir, report); got != nil {
			t.Fatalf("Resolution(corrupt) = %v, want nil fallback", got)
		}
	}
	if reports != 1 {
		t.Fatalf("reports = %d, want exactly once per process", reports)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("Load(corrupt) succeeded")
	}
	data, _ := os.ReadFile(Path(dir))
	if string(data) != "schema_version = 9\n" {
		t.Fatalf("corrupt file rewritten: %s", data)
	}
}

func TestConfigIdleAndTaskKnobs(t *testing.T) {
	dir := t.TempDir()
	f := Defaults(nil)
	if err := Write(dir, f); err != nil {
		t.Fatal(err)
	}
	back, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.Idle.IdleOnly == nil || !*back.Idle.IdleOnly {
		t.Fatalf("default idle_only = %v, want true", back.Idle.IdleOnly)
	}
	if back.Idle.HangAround == nil || *back.Idle.HangAround {
		t.Fatalf("default hang_around = %v, want false", back.Idle.HangAround)
	}
	if back.Task.RestartEveryMinutes != DefaultRestartEveryMinutes {
		t.Fatalf("default restart = %d", back.Task.RestartEveryMinutes)
	}
	// Effective fills unset knobs with defaults.
	partial := &File{SchemaVersion: 1, Tools: map[string][]string{}}
	if err := Write(dir, partial); err != nil {
		t.Fatal(err)
	}
	p, _ := Load(dir)
	pe := p.Effective(nil)
	if pe.Idle.IdleOnly == nil || !*pe.Idle.IdleOnly {
		t.Fatalf("effective idle_only = %v", pe.Idle.IdleOnly)
	}
	if pe.Task.RestartEveryMinutes != DefaultRestartEveryMinutes {
		t.Fatalf("effective restart = %d", pe.Task.RestartEveryMinutes)
	}
}
