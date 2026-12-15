// Directory color coding for `away list` (owner decision D41): the job
// id is colorized with its directory's colour so jobs from the same
// folder group visually (TASK-348: only the id is coloured). The color
// index is a hash of the dir string (FNV-1a 32-bit
// over the stored normalized dir — stable across runs and machines,
// same dir = same color). Degradation ladder: truecolor (or 256-color)
// when the terminal supports it, else the 16-color ANSI set, else a
// monochrome alternating attribute (bold/reverse by hash). NO_COLOR
// disables all color; a non-TTY stdout disables all color.
package cli

import (
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"runtime"
)

// colorLevel is the selected rung of the degradation ladder.
type colorLevel int

const (
	colorNone      colorLevel = iota // no escapes at all
	colorMono                        // bold/reverse alternating
	color16                          // 8+8 ANSI colors
	color256                         // xterm 256-color codes
	colorTruecolor                   // 24-bit RGB
)

// dirPalette has 12 visually distinct colors. The same entry serves all
// three ladder rungs: RGB for truecolor, the nearest xterm-256 code,
// and a 16-color ANSI code. No red and no green (Project Director,
// 2026-12-15, TASK-348): they read as failure/success. The 16-color
// codes avoid SGR 31/32 and 91/92 for the same reason.
type dirColor struct {
	name    string
	r, g, b uint8
	code256 int
	code16  int // SGR parameter
}

var dirPalette = []dirColor{
	{"yellow", 214, 180, 20, 220, 93},
	{"blue", 40, 110, 210, 33, 34},
	{"magenta", 160, 60, 180, 129, 35},
	{"cyan", 30, 150, 160, 44, 36},
	{"orange", 220, 120, 20, 208, 33},
	{"purple", 120, 80, 210, 99, 94},
	{"sky", 60, 170, 230, 39, 96},
	{"pink", 220, 90, 150, 205, 95},
	{"brown", 170, 110, 40, 130, 33},
	{"violet", 170, 130, 240, 141, 94},
	{"gold", 230, 200, 60, 184, 93},
	{"steel", 120, 140, 160, 67, 90},
}

// dirHash is the stable color index source: FNV-1a 32-bit over the dir
// string (documented, deterministic, no randomness, stdlib-only).
func dirHash(dir string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(dir))
	return h.Sum32()
}

// dirColorIndex maps a dir to a palette slot (same dir = same color).
func dirColorIndex(dir string) int {
	return int(dirHash(dir) % uint32(len(dirPalette)))
}

// detectColorLevel walks the ladder (D41). env reads one environment
// variable (injected for tests); outTTY reports whether stdout is an
// interactive terminal. Rules:
//
//   - stdout not a TTY (piped): no color.
//   - NO_COLOR set (any value): no color (https://no-color.org).
//   - WT_SESSION (Windows Terminal) or TERM_PROGRAM=vscode or
//     COLORTERM=truecolor: truecolor.
//   - COLORTERM set to anything else, or TERM containing "256color":
//     256-color.
//   - TERM naming an ANSI-capable terminal (non-empty): 16-color.
//   - Windows with none of those signals: conservative — fall back to
//     monochrome rather than trusting a legacy console with VT escapes.
//   - Anything else unsure: monochrome.
func detectColorLevel(env func(string) string, outTTY bool, goos string) colorLevel {
	if !outTTY {
		return colorNone
	}
	if env("NO_COLOR") != "" {
		return colorNone
	}
	if env("WT_SESSION") != "" || env("TERM_PROGRAM") == "vscode" || env("COLORTERM") == "truecolor" {
		return colorTruecolor
	}
	if env("COLORTERM") != "" {
		return color256
	}
	term := env("TERM")
	switch {
	case term == "":
		if goos == "windows" {
			// No signal that the console understands VT sequences.
			return colorMono
		}
		return colorMono
	case contains256(term):
		return color256
	default:
		// A named TERM on a POSIX system is ANSI-capable; on Windows a
		// TERM value alone is rare enough that 16 colors stay safe
		// (mintty/git-bash set both TERM and WT_SESSION or COLORTERM).
		return color16
	}
}

func contains256(term string) bool {
	for i := 0; i+8 <= len(term); i++ {
		if term[i:i+8] == "256color" {
			return true
		}
	}
	return false
}

// colorizeDir wraps text in the escape sequence for dir's stable color,
// per the ladder level. colorNone returns text unchanged; colorMono
// alternates bold/reverse by a hash bit (no hue information, still
// distinguishes neighbours).
func colorizeDir(level colorLevel, dir, text string) string {
	idx := dirColorIndex(dir)
	switch level {
	case colorNone:
		return text
	case colorMono:
		if dirHash(dir)&1 == 0 {
			return "\x1b[1m" + text + "\x1b[0m"
		}
		return "\x1b[7m" + text + "\x1b[0m"
	case color16:
		return fmt.Sprintf("\x1b[%dm%s\x1b[0m", dirPalette[idx].code16, text)
	case color256:
		return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m", dirPalette[idx].code256, text)
	default:
		c := dirPalette[idx]
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", c.r, c.g, c.b, text)
	}
}

// listColorLevel resolves the color level for one `away list` run.
// A var seam so tests can drive both TTY and env combinations without
// a real terminal.
var listColorLevel = func(w io.Writer) colorLevel {
	return detectColorLevel(os.Getenv, isWriterTTY(w), runtime.GOOS)
}

// isWriterTTY reports whether w is an interactive terminal.
func isWriterTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
