package config

import (
	"os"
	"strings"
	"testing"
)

// A legacy config.json migrates to config.toml on first Load and is
// removed, keeping the stored tool lists.
func TestLegacyJSONMigratesToTOML(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"schema_version":1,"tools":{"sh":["C:\\mine\\sh.exe"]}}`
	if err := os.WriteFile(legacyJSONPath(dir), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f == nil || len(f.Tools["sh"]) != 1 || f.Tools["sh"][0] != `C:\mine\sh.exe` {
		t.Fatalf("migrated file = %+v", f)
	}
	if _, err := os.Stat(Path(dir)); err != nil {
		t.Fatalf("config.toml not written: %v", err)
	}
	if _, err := os.Stat(legacyJSONPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("legacy config.json still present (err %v)", err)
	}
	b, _ := os.ReadFile(Path(dir))
	if !strings.Contains(string(b), "schema_version = 1") {
		t.Fatalf("migrated file not TOML:\n%s", b)
	}
}
