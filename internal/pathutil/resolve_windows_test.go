package pathutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
}

func TestResolveLinks(t *testing.T) {
	t.Parallel()
	base := Resolve(t.TempDir())
	real := filepath.Join(base, "Real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "junction")
	junction(t, link, real)
	for _, p := range []string{real, link, filepath.Join(base, "JUNCTION"), ToReport(link)} {
		if got := Resolve(p); got != real {
			t.Errorf("Resolve(%s) = %s, want %s", p, got, real)
		}
	}
	sym := filepath.Join(base, "sym")
	if err := os.Symlink(real, sym); err != nil {
		t.Logf("no symlink checked (needs developer mode): %v", err)
	} else if got := Resolve(sym); got != real {
		t.Errorf("Resolve(symlink) = %s, want %s", got, real)
	}
	gone := filepath.Join(base, "gone")
	if got := Resolve(gone); got != gone {
		t.Errorf("Resolve(gone) = %s, want it unchanged", got)
	}
	if got := Resolve("not/absolute"); got != "not/absolute" {
		t.Errorf("Resolve(relative) = %s", got)
	}
}

func TestResolveSubstDrive(t *testing.T) {
	base := Resolve(t.TempDir())
	for letter := 'Z'; letter >= 'M'; letter-- {
		drive := string(letter) + ":"
		if _, err := os.Stat(drive + `\`); err == nil {
			continue
		}
		if exec.Command("subst", drive, base).Run() != nil {
			continue
		}
		t.Cleanup(func() { _ = exec.Command("subst", drive, "/D").Run() })
		if got := Resolve(drive + `\`); got != base {
			t.Errorf("Resolve(%s\\) = %s, want %s", drive, got, base)
		}
		return
	}
	t.Skip("no free drive letter")
}
