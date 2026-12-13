package sched

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func shortPath(t *testing.T, p string) string {
	t.Helper()
	in, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Skipf("no short name for %s: %v", p, err)
	}
	return syscall.UTF16ToString(buf[:n])
}

// TEMP and the binary may be spelled differently: short (8.3) against
// long, in either direction, and in another case.
func TestUnderTempSpellings(t *testing.T) {
	root := t.TempDir()
	long := filepath.Join(root, "a long temp folder")
	sibling := filepath.Join(root, "a long temp folder 2")
	for _, d := range []string{long, sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "away.exe"), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	short := shortPath(t, long)
	if strings.EqualFold(filepath.Base(short), filepath.Base(long)) {
		t.Skip("8.3 names are off on this volume")
	}
	for _, tc := range []struct {
		name, temp, dir string
		want            bool
	}{
		{"same", long, long, true},
		{"short temp", short, long, true},
		{"short exe", long, short, true},
		{"other case", strings.ToUpper(long), long, true},
		{"sibling prefix", long, sibling, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TMP", tc.temp)
			t.Setenv("TEMP", tc.temp)
			if got := underTemp(filepath.Join(tc.dir, "away.exe")); got != tc.want {
				t.Fatalf("temp %s, dir %s: got %v, want %v", tc.temp, tc.dir, got, tc.want)
			}
		})
	}
}
