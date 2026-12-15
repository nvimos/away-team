package cli

import (
	"os"
	"path/filepath"
	"testing"

	"away/internal/job"
	"away/internal/runlogs"
)

// runMetaFor prefers the store, falls back to the log header for removed
// jobs, and prints "-" only when neither knows.
func TestRunMetaFor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	withHeader := filepath.Join(dir, "a.log")
	header := "# away run log v1\n# {\"job\":\"4b\",\"target\":\"away-resume\",\"vars\":{\"wet\":\"1\",\"n\":\"2\"},\"dir\":\"C:\\\\ws\\\\team\"}\n--- output ---\nbody\n"
	if err := os.WriteFile(withHeader, []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}
	noHeader := filepath.Join(dir, "b.log")
	if err := os.WriteFile(noHeader, []byte("body only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	jobs := map[string]job.Job{"st": {ID: "st", Dir: `C:\ws\store`, Target: "build"}}
	cases := []struct {
		name, id, path                 string
		wantBase, wantTarget, wantVars string
	}{
		{"store job", "st", withHeader, "store", "build", "-"},
		{"removed job uses header", "4b", withHeader, "team", "away-resume", "n=2 wet=1"},
		{"removed job no header", "zz", noHeader, "-", "-", "-"},
		{"removed job no file", "zz", "", "-", "-", "-"},
	}
	for _, c := range cases {
		m := runMetaFor(c.id, runlogs.File{Path: c.path}, jobs)
		if m.base != c.wantBase || m.target != c.wantTarget || m.vars != c.wantVars {
			t.Errorf("%s: got base=%q target=%q vars=%q, want %q %q %q",
				c.name, m.base, m.target, m.vars, c.wantBase, c.wantTarget, c.wantVars)
		}
	}
}
