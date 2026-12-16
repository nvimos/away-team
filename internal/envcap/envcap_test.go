package envcap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureFromStripsMakeVarsAndNormalizesPath(t *testing.T) {
	pathEntries := []string{
		"C:/tools/bin",
		"/c/msys/bin",
		"relative-dir",
	}
	rawPath := strings.Join(pathEntries, string(os.PathListSeparator))
	env := []string{
		"MAKEFLAGS=-n",
		"MFLAGS=-j8",
		"MAKELEVEL=2",
		"MAKE_TERMOUT=1",
		"MAKE_TERMERR=1",
		"KEEP=yes",
		"Path=" + rawPath,
	}
	c := CaptureFrom(env, `C:\tools\make.exe`)
	wantPath := strings.Join(
		[]string{`C:\tools\bin`, `C:\msys\bin`, "relative-dir"},
		string(os.PathListSeparator))
	if c.Path != wantPath {
		t.Fatalf("Path = %q, want %q", c.Path, wantPath)
	}
	if c.Make != `C:\tools\make.exe` {
		t.Fatalf("Make = %q", c.Make)
	}
	joined := strings.Join(c.Env, "\n")
	for _, want := range []string{"KEEP=yes", "Path=" + wantPath} {
		if !strings.Contains(joined, want) {
			t.Fatalf("captured env missing %q:\n%s", want, joined)
		}
	}
	for _, banned := range []string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKE_TERMOUT", "MAKE_TERMERR"} {
		if strings.Contains(strings.ToUpper(joined), banned) {
			t.Fatalf("captured env still contains %s:\n%s", banned, joined)
		}
	}
}

func TestSaveSharedRefAndLoad(t *testing.T) {
	dir := t.TempDir()
	c1 := CaptureFrom([]string{"PATH=/a:/b", "X=1"}, `C:\bin\make.exe`)
	c2 := CaptureFrom([]string{"X=1", "PATH=/a:/b"}, `C:\bin\make.exe`)
	ref1, err := Save(dir, c1)
	if err != nil {
		t.Fatalf("Save c1: %v", err)
	}
	ref2, err := Save(dir, c2)
	if err != nil {
		t.Fatalf("Save c2: %v", err)
	}
	if ref1 != ref2 {
		t.Fatalf("identical captures got different refs: %q vs %q", ref1, ref2)
	}
	if !strings.HasPrefix(ref1, "env/") || !strings.HasSuffix(ref1, ".json") {
		t.Fatalf("ref = %q, want env/<hash>.json", ref1)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(ref1))); err != nil {
		t.Fatalf("sidecar file missing: %v", err)
	}
	got, err := Load(dir, ref1)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Path != c1.Path || got.Make != c1.Make {
		t.Fatalf("loaded = %+v, want Path=%q Make=%q", got, c1.Path, c1.Make)
	}
	if strings.Join(got.Env, "\n") != strings.Join(canonical(c1).Env, "\n") {
		t.Fatalf("loaded Env = %v, want %v", got.Env, canonical(c1).Env)
	}

	c3 := CaptureFrom([]string{"PATH=/other", "X=1"}, `C:\bin\make.exe`)
	ref3, err := Save(dir, c3)
	if err != nil {
		t.Fatalf("Save c3: %v", err)
	}
	if ref3 == ref1 {
		t.Fatalf("different capture reused ref %q", ref1)
	}
}

func TestLoadRejectsUnsafeRef(t *testing.T) {
	dir := t.TempDir()
	for _, ref := range []string{"", "../jobs.json", `..\jobs.json`, "C:/Windows/win.ini"} {
		if _, err := Load(dir, ref); err == nil {
			t.Errorf("Load(%q) succeeded, want error", ref)
		}
	}
}
