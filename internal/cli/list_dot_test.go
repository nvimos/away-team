package cli

import (
	"os"
	"strings"
	"testing"
)

func TestListDotShowsOnlyThisFolder(t *testing.T) {
	st, idA, _, idC := seedJobs(t)
	jobs, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	for _, j := range jobs {
		dirs[j.ID] = j.Dir
	}
	if dirs[idA] == dirs[idC] {
		t.Fatalf("seed jobs share a folder: %q", dirs[idA])
	}
	if err := os.MkdirAll(dirs[idA], 0o755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(dirs[idA]); err != nil {
		t.Fatal(err)
	}
	cfg := Config{StateDir: st.Dir}

	for _, argv := range [][]string{{"list", "."}, {"list", "-v", "."}, {"list", ".", "--json"}} {
		code, out, errw := runMain(cfg, argv...)
		if code != ExitOK {
			t.Fatalf("%v: exit = %d (stderr: %s)", argv, code, errw.String())
		}
		if !strings.Contains(out.String(), idA) || strings.Contains(out.String(), idC) {
			t.Fatalf("%v: out = %q, want %s without %s", argv, out.String(), idA, idC)
		}
	}
	if code, _, _ := runMain(cfg, "list", ".", "."); code != ExitUsage {
		t.Fatalf("list . . exit = %d, want usage", code)
	}

	if err := os.Chdir(st.Dir); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runMain(cfg, "list", ".")
	if code != ExitOK || !strings.Contains(out.String(), "no jobs in this folder") {
		t.Fatalf("empty folder: exit = %d out = %q", code, out.String())
	}
	_, out, _ = runMain(cfg, "list", ".", "--json")
	if strings.TrimSpace(out.String()) != "[]" {
		t.Fatalf("empty folder json = %q", out.String())
	}
}
