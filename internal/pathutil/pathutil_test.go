// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package pathutil

import (
	"strings"
	"testing"
)

func TestNormalizeValid(t *testing.T) {
	cases := []struct{ in, want string }{
		{`C:\foo\bar`, `C:\foo\bar`},
		{`c:\Foo`, `C:\Foo`}, // drive upper-cased, rest preserved
		{`C:/foo/bar`, `C:\foo\bar`},
		{`C:\`, `C:\`},
		{`C:`, `C:\`},
		{`D:/`, `D:\`},
		{`C:\foo\..\bar`, `C:\bar`},
		{`C:\foo\.\bar`, `C:\foo\bar`},
		{`C:\foo\..\..\/x`, `C:\x`}, // .. at root collapses
		{`C:\foo\`, `C:\foo`},       // trailing separator removed
		{`C:\My Documents\a b`, `C:\My Documents\a b`},
		{`\\server\share\foo`, `\\server\share\foo`},
		{`//server/share/foo`, `\\server\share\foo`},
		{`\\Server\Share`, `\\Server\Share`}, // casing preserved
		{`\\server\share\`, `\\server\share`},
		{`/c/foo/bar`, `C:\foo\bar`},
		{`/C/Foo`, `C:\Foo`},
		{`/c`, `C:\`},
		{`/c/`, `C:\`},
		{`/cygdrive/d/work`, `D:\work`},
		{`\\?\C:\foo`, `C:\foo`},
		{`\\?\UNC\server\share\foo`, `\\server\share\foo`},
		{`  C:\foo  `, `C:\foo`},             // surrounding whitespace trimmed
		{`C:\foo/bar\baz`, `C:\foo\bar\baz`}, // mixed separators
	}
	for _, c := range cases {
		got, err := Normalize(c.in)
		if err != nil {
			t.Errorf("Normalize(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
		// Idempotent and already-native.
		again, err := Normalize(got)
		if err != nil || again != got {
			t.Errorf("Normalize not idempotent: Normalize(%q) = %q, %v", got, again, err)
		}
	}
}

func TestNormalizeInvalid(t *testing.T) {
	cases := []string{
		"",
		"   ",
		`foo\bar`,    // relative
		`.\foo`,      // relative
		`../foo`,     // relative
		`C:foo`,      // drive-relative
		`c:foo\bar`,  // drive-relative
		`\foo\bar`,   // rooted, no drive
		`/tmp/foo`,   // MSYS non-drive rooted
		`/cc/foo`,    // first component longer than one letter
		`/1/foo`,     // digit is not a drive letter
		`//server`,   // UNC without share
		`\\server`,   // UNC without share
		`\\server\`,  // UNC empty share
		`C:\foo:bar`, // ':' beyond drive (ADS) rejected
		`C:\foo<bar`, // illegal chars
		`C:\foo"bar`,
		`C:\foo|bar`,
		`C:\foo?bar`,
		`C:\foo*bar`,
		"C:\\foo\x01bar", // control char
		`\\..\share\foo`, // dot server rejected
	}
	for _, in := range cases {
		if got, err := Normalize(in); err == nil {
			t.Errorf("Normalize(%q) = %q, want error", in, got)
		}
	}
}

func TestFoldReportWindows(t *testing.T) {
	if got := Fold(`C:\Foo\Bar`); got != `c:\foo\bar` {
		t.Errorf("Fold = %q", got)
	}
	if got := Fold(`C:/Foo`); got != `c:\foo` {
		t.Errorf("Fold forward = %q", got)
	}
	if !EqualFold(`C:\Foo`, `c:/foo`) {
		t.Error("EqualFold should match across case and separators")
	}
	if EqualFold(`C:\foo`, `C:\bar`) {
		t.Error("EqualFold false positive")
	}
	if got := ToReport(`C:\foo\bar`); got != "C:/foo/bar" {
		t.Errorf("ToReport = %q", got)
	}
	if got := ToWindows("C:/foo/bar"); got != `C:\foo\bar` {
		t.Errorf("ToWindows = %q", got)
	}
	// Fold is for comparisons/ids only; stored form keeps casing.
	n, _ := Normalize(`c:\Foo\BAR`)
	if n != `C:\Foo\BAR` {
		t.Errorf("stored casing lost: %q", n)
	}
}

func TestSafeRel(t *testing.T) {
	ok := []struct{ base, rel, want string }{
		{`C:\base`, "sub", `C:\base\sub`},
		{`C:\base`, "sub/deep", `C:\base\sub\deep`},
		{`C:\base`, "", `C:\base`},
		{`C:\base`, ".", `C:\base`},
		{`C:\base`, "a/../b", `C:\base\b`},
		{`C:\base`, "a/..", `C:\base`},
		{`C:\Base`, "Sub", `C:\Base\Sub`}, // casing preserved
		{"/c/base", `sub`, `C:\base\sub`}, // MSYS base normalized
		{`C:\`, "x", `C:\x`},
		{`\\srv\share`, "x", `\\srv\share\x`},
	}
	for _, c := range ok {
		got, err := SafeRel(c.base, c.rel)
		if err != nil {
			t.Errorf("SafeRel(%q,%q): %v", c.base, c.rel, err)
			continue
		}
		if got != c.want {
			t.Errorf("SafeRel(%q,%q) = %q, want %q", c.base, c.rel, got, c.want)
		}
	}
	bad := []struct{ base, rel string }{
		{`C:\base`, "../escape"},
		{`C:\base`, "a/../../escape"},
		{`C:\base`, `..\escape`},
		{`C:\base`, `/absolute`},
		{`C:\base`, `\absolute`},
		{`C:\base`, `C:\evil`},
		{`C:\base`, `\\srv\share\evil`},
		{`C:\base`, "/c/evil"}, // MSYS absolute
		{`relative`, "x"},      // base must normalize
		{`C:\base`, "a:b"},
	}
	for _, c := range bad {
		if got, err := SafeRel(c.base, c.rel); err == nil {
			t.Errorf("SafeRel(%q,%q) = %q, want error", c.base, c.rel, got)
		}
	}
	// Case-insensitive containment: base C:\Base, rel with .. that
	// lands back inside under different casing must still pass, and
	// escaping under different casing must fail.
	if _, err := SafeRel(`C:\Base`, "Sub/../../Base2"); err == nil {
		t.Error("SafeRel case-variant escape not rejected")
	}
}

func TestUTF16LenAndLongPathWarning(t *testing.T) {
	if UTF16Len("") != 0 || UTF16Len("abc") != 3 {
		t.Error("UTF16Len basic wrong")
	}
	if UTF16Len("😀") != 2 {
		t.Errorf("astral char should be 2 units, got %d", UTF16Len("😀"))
	}
	// 259 units: no warning. 260 units: warning (and never an error
	// from Normalize).
	p259 := `C:\` + strings.Repeat("a", 256) // 3 + 256 = 259
	p260 := `C:\` + strings.Repeat("a", 257) // 260
	if UTF16Len(p259) != 259 || UTF16Len(p260) != 260 {
		t.Fatalf("fixture lengths wrong: %d %d", UTF16Len(p259), UTF16Len(p260))
	}
	if msg, warn := LongPathWarning(p259); warn || msg != "" {
		t.Errorf("259 units warned: %q %v", msg, warn)
	}
	if msg, warn := LongPathWarning(p260); !warn || !strings.Contains(msg, "260") {
		t.Errorf("260 units should warn mentioning 260: %q %v", msg, warn)
	}
	// Astral boundary: 257 ascii + emoji(2) = 259 (quiet),
	// 258 ascii + emoji = 260 (warn), though rune counts are 258/259.
	quiet := strings.Repeat("a", 257) + "😀"
	loud := strings.Repeat("a", 258) + "😀"
	if _, warn := LongPathWarning(quiet); warn {
		t.Error("259 UTF-16 units (with astral) warned")
	}
	if _, warn := LongPathWarning(loud); !warn {
		t.Error("260 UTF-16 units (with astral) did not warn")
	}
	// Normalize accepts long paths fine (warning is separate).
	if _, err := Normalize(p260); err != nil {
		t.Errorf("Normalize rejected long path: %v", err)
	}
}
