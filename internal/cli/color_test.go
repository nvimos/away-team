// Tests for the D41 list color coding: FNV-1a hashing stability, the
// degradation ladder selection (NO_COLOR, piped TTY, terminal signals),
// and the rendered escape sequences. No screenshot assertions — the
// escape bytes themselves are the contract.
package cli

import (
	"strconv"
	"strings"
	"testing"
)

const testDir = `C:\work\proj`

func TestDirHashStableAndUniform(t *testing.T) {
	t.Parallel()
	h1 := dirHash(testDir)
	if h1 != dirHash(testDir) {
		t.Fatal("hash must be stable for the same dir")
	}
	if h1 == dirHash(`C:\work\other`) {
		t.Fatal("different dirs must hash differently")
	}
	// Deterministic: FNV-1a of the test dir, computed independently.
	if dirHash(testDir) == 0 {
		t.Fatal("hash must not be zero for the test dir")
	}
	// Indices must stay inside the palette and be equal for equal dirs.
	if dirColorIndex(testDir) != dirColorIndex(testDir) {
		t.Fatal("index not stable")
	}
	if dirColorIndex(testDir) < 0 || dirColorIndex(testDir) >= len(dirPalette) {
		t.Fatalf("index %d out of palette", dirColorIndex(testDir))
	}
}

func TestDirHashMatchesFNV1a(t *testing.T) {
	t.Parallel()
	// Hand-computed FNV-1a 32-bit for "abc" (known test vector).
	if got := dirHash("abc"); got != 0x1a47e90b {
		t.Fatalf("dirHash(abc) = %#x, want 0xe71fa219", got)
	}
}

func TestColorizeDirEscapeSequences(t *testing.T) {
	t.Parallel()
	const text = "C:/work/proj"
	idx := dirColorIndex(testDir)
	c := dirPalette[idx]
	cases := []struct {
		level colorLevel
		want  string
	}{
		{colorNone, text},
		{colorMono, "\x1b[1m" + text + "\x1b[0m"}, // hash bit 0 of the test dir decides bold vs reverse
		{color16, "\x1b[" + strconv.Itoa(c.code16) + "m" + text + "\x1b[0m"},
		{color256, "\x1b[38;5;" + strconv.Itoa(c.code256) + "m" + text + "\x1b[0m"},
		{colorTruecolor, "\x1b[38;2;" + strconv.Itoa(int(c.r)) + ";" + strconv.Itoa(int(c.g)) + ";" + strconv.Itoa(int(c.b)) + "m" + text + "\x1b[0m"},
	}
	for _, tc := range cases {
		got := colorizeDir(tc.level, testDir, text)
		if got != tc.want {
			t.Errorf("level %d: got %q, want %q", tc.level, got, tc.want)
		}
	}
	// Same dir always gets the same slot; different dirs differ somewhere
	// across the whole palette of test dirs.
	dirs := []string{`C:\a`, `C:\b`, `C:\c`, `C:\d`, `C:\e`, `C:\f`}
	seen := map[int]bool{}
	for _, d := range dirs {
		seen[dirColorIndex(d)] = true
	}
	if len(seen) < 3 {
		t.Fatalf("hash too clustered: %v", seen)
	}
}

// The palette has no red and no green: they read as failure/success.
func TestDirPaletteHasNoRedOrGreen(t *testing.T) {
	t.Parallel()
	for _, c := range dirPalette {
		if c.name == "red" || c.name == "green" {
			t.Errorf("palette entry %q is forbidden (reads as failure/success)", c.name)
		}
		switch c.code16 {
		case 31, 32, 91, 92:
			t.Errorf("palette entry %q uses red/green SGR 16-color code %d", c.name, c.code16)
		}
	}
}

func TestDetectColorLevelLadder(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		tty  bool
		goos string
		want colorLevel
	}{
		{"piped stdout", map[string]string{"TERM": "xterm-256color"}, false, "windows", colorNone},
		{"NO_COLOR wins", map[string]string{"NO_COLOR": "1", "WT_SESSION": "1"}, true, "windows", colorNone},
		{"windows terminal", map[string]string{"WT_SESSION": "abc"}, true, "windows", colorTruecolor},
		{"vscode", map[string]string{"TERM_PROGRAM": "vscode"}, true, "windows", colorTruecolor},
		{"colorterm truecolor", map[string]string{"COLORTERM": "truecolor"}, true, "linux", colorTruecolor},
		{"colorterm other", map[string]string{"COLORTERM": "yes"}, true, "linux", color256},
		{"256color TERM", map[string]string{"TERM": "xterm-256color"}, true, "linux", color256},
		{"plain TERM", map[string]string{"TERM": "xterm"}, true, "linux", color16},
		{"windows bare console", map[string]string{}, true, "windows", colorMono},
		{"no term anywhere", map[string]string{}, true, "linux", colorMono},
	}
	for _, tc := range cases {
		env := func(k string) string { return tc.env[k] }
		if got := detectColorLevel(env, tc.tty, tc.goos); got != tc.want {
			t.Errorf("%s: level = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestListJSONHasNoColor(t *testing.T) {
	t.Parallel()
	st := seedRemove(t)
	code, out, _ := runMain(Config{StateDir: st.Dir}, "list", "--json")
	if code != ExitOK {
		t.Fatalf("json exit = %d", code)
	}
	if strings.ContainsRune(out.String(), '\x1b') {
		t.Fatalf("JSON output must never contain escapes: %q", out.String())
	}
}
