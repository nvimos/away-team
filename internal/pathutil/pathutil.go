// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Package pathutil is the single owner of Windows path conversion (brief
// §2.4): internal storage uses absolute, cleaned native (backslash)
// paths; case is preserved for storage/display and folded only for
// comparisons and job ids; terminal/report output uses forward slashes.
//
// Normalize accepts:
//   - Windows drive paths: C:\foo, c:/foo, bare C: (treated as C:\ root)
//   - UNC paths: \\server\share\foo, //server/share/foo
//   - MSYS paths: /c/foo (single-letter first component), incl.
//     /cygdrive/c/foo
//   - Extended-length forms: \\?\C:\foo, \\?\UNC\server\share\foo
//
// Normalize rejects (with an error, never a guess): empty input,
// relative paths ("foo\bar", ".\foo"), drive-relative paths ("C:foo"),
// rooted-but-driveless paths ("\foo", "/tmp/foo"), UNC without a share,
// and Windows-illegal characters (<>"|?*, control chars, ':' beyond the
// drive colon, e.g. alternate data streams). Surrounding whitespace is
// trimmed. The result is absolute and cleaned (".." above the root
// collapses at the root, per Windows semantics); component casing is
// preserved except the drive letter, which is upper-cased; a trailing
// separator is removed except at the root. Resolving a relative input
// against a base directory is the caller's job (see SafeRel).
package pathutil

import (
	"fmt"
	"path/filepath"
	"strings"
)

// WarnAboveUTF16 is the long-path warning threshold: paths with more
// UTF-16 code units than this (>= 260) warn but are never rejected.
const WarnAboveUTF16 = 259

// Normalize converts an accepted input form to a cleaned absolute
// native Windows path. See package documentation.
func Normalize(p string) (string, error) {
	s := strings.TrimSpace(p)
	if s == "" {
		return "", fmt.Errorf("pathutil: empty path")
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return "", fmt.Errorf("pathutil: path %q contains a control character", p)
		}
	}
	native := strings.ReplaceAll(s, "/", `\`)

	// Extended-length prefix: \\?\C:\foo or \\?\UNC\srv\share\foo.
	if strings.HasPrefix(native, `\\?\`) {
		rest := native[len(`\\?\`):]
		if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
			native = `\\` + rest[4:]
		} else {
			native = rest
		}
	}

	var out string
	switch {
	case strings.HasPrefix(native, `\\`):
		// UNC: \\server\share[\rest...]
		parts := strings.Split(native[2:], `\`)
		if len(parts) < 2 || parts[0] == "" || parts[1] == "" ||
			parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
			return "", fmt.Errorf("pathutil: UNC path %q needs a server and a share", p)
		}
		out = `\\` + strings.Join(parts, `\`)
	case isDrivePath(native):
		// X:\..., X:/... already slash-folded, or bare "X:".
		letter := upperByte(native[0])
		rest := native[1:]
		if rest == "" {
			out = string(letter) + `:\`
		} else if rest[0] == ':' {
			after := rest[1:]
			if after != "" && after[0] != '\\' {
				return "", fmt.Errorf("pathutil: drive-relative path %q is not absolute (use %s:\\)", p, string(letter))
			}
			out = string(letter) + `:` + after
			if after == "" {
				out = string(letter) + `:\`
			}
		} else {
			return "", fmt.Errorf("pathutil: path %q is not absolute in a recognized form", p)
		}
	case strings.HasPrefix(native, `\cygdrive\`):
		rest := native[len(`\cygdrive\`):]
		if !isDriveForm(rest) {
			return "", fmt.Errorf("pathutil: cygdrive path %q needs a drive letter", p)
		}
		out = string(upperByte(rest[0])) + ":" + rest[1:]
		if rest[1:] == "" {
			out = string(upperByte(rest[0])) + `:\`
		}
	case strings.HasPrefix(native, `\`):
		// Single leading separator: MSYS /c/... or an error.
		parts := strings.Split(native[1:], `\`)
		if len(parts) == 0 || !isSingleLetter(parts[0]) {
			return "", fmt.Errorf("pathutil: rooted path %q has no drive (MSYS form needs /<drive-letter>/..., e.g. /c/foo)", p)
		}
		letter := upperByte(parts[0][0])
		if len(parts) == 1 || (len(parts) == 2 && parts[1] == "") {
			out = string(letter) + `:\`
		} else {
			out = string(letter) + `:\` + strings.Join(parts[1:], `\`)
		}
	default:
		return "", fmt.Errorf("pathutil: relative path %q is not absolute (resolve it against a base first; see SafeRel)", p)
	}

	if err := checkIllegal(out); err != nil {
		return "", fmt.Errorf("pathutil: %v in path %q", err, p)
	}
	cleaned := filepath.Clean(out)
	// filepath.Clean leaves a trailing separator on UNC share roots
	// (\\srv\share\); strip it, but never below the root itself.
	rootLen := 1
	switch {
	case strings.HasPrefix(cleaned, `\\`):
		rest := cleaned[2:]
		if i := strings.Index(rest, `\`); i >= 0 {
			rest = rest[i+1:]
			if j := strings.Index(rest, `\`); j >= 0 {
				rest = rest[:j]
			}
			rootLen = len(cleaned) - len(rest)
		}
	case isDrivePath(cleaned):
		rootLen = 3
	}
	for len(cleaned) > rootLen && strings.HasSuffix(cleaned, `\`) {
		cleaned = cleaned[:len(cleaned)-1]
	}
	return cleaned, nil
}

func isDrivePath(s string) bool {
	return len(s) >= 2 && isLetter(s[0]) && s[1] == ':'
}

// isDriveForm reports "c:\..." or bare "c:"-style drive starts.
func isDriveForm(s string) bool {
	return len(s) >= 1 && isLetter(s[0]) && (len(s) == 1 || s[1] == '\\')
}

func isLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isSingleLetter(s string) bool {
	return len(s) == 1 && isLetter(s[0])
}

func upperByte(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - ('a' - 'A')
	}
	return b
}

// checkIllegal rejects Windows-illegal characters anywhere except the
// drive colon at position 1, and backslash separators / UNC prefix.
func checkIllegal(p string) error {
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '<', '>', '"', '|', '?', '*':
			return fmt.Errorf("illegal character %q", string(p[i]))
		case ':':
			if !(i == 1 && isLetter(p[0])) {
				return fmt.Errorf("illegal ':' (alternate data streams are not accepted)")
			}
		}
	}
	return nil
}

// Fold returns the case-folded comparison key for a path: native
// separators and lower case. It does not validate or clean; pass
// Normalize output for identity use (job ids, comparisons).
func Fold(p string) string {
	return strings.ToLower(strings.ReplaceAll(p, "/", `\`))
}

// EqualFold reports whether two (normalized) paths are the same path
// under Windows case-insensitive comparison.
func EqualFold(a, b string) bool {
	return Fold(a) == Fold(b)
}

// ToWindows converts forward slashes to native backslashes.
func ToWindows(p string) string {
	return strings.ReplaceAll(p, "/", `\`)
}

// ToReport converts a native path to forward-slash report form.
func ToReport(p string) string {
	return strings.ReplaceAll(p, `\`, "/")
}

// SafeRel joins rel onto base and guarantees the cleaned result stays
// inside base (base itself allowed). rel must be relative: rooted,
// drive, UNC and MSYS-absolute forms, and ".." escapes, are errors.
// Empty rel returns base. The result preserves casing and uses native
// separators.
func SafeRel(base, rel string) (string, error) {
	nb, err := Normalize(base)
	if err != nil {
		return "", fmt.Errorf("pathutil: base: %w", err)
	}
	r := strings.TrimSpace(rel)
	if r == "" {
		return nb, nil
	}
	nr := strings.ReplaceAll(r, "/", `\`)
	if strings.HasPrefix(nr, `\`) || isDrivePath(nr) {
		return "", fmt.Errorf("pathutil: relative path %q must not be rooted or absolute", rel)
	}
	if strings.ContainsRune(nr, ':') {
		return "", fmt.Errorf("pathutil: relative path %q contains ':'", rel)
	}
	joined := filepath.Clean(nb + `\` + nr)
	fb, fj := Fold(nb), Fold(joined)
	if fj != fb && !strings.HasPrefix(fj, fb+`\`) {
		// Root bases (C:\) already end in '\'; nb itself is the prefix.
		if !(strings.HasSuffix(fb, `\`) && strings.HasPrefix(fj, fb)) {
			return "", fmt.Errorf("pathutil: relative path %q escapes base %q", rel, base)
		}
	}
	if err := checkIllegal(joined); err != nil {
		return "", fmt.Errorf("pathutil: %v in path %q", err, rel)
	}
	return joined, nil
}

// UTF16Len counts UTF-16 code units (astral runes count 2), matching
// the Windows MAX_PATH measure, not bytes or runes.
func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// LongPathWarning reports a warning (never an error) when p exceeds
// WarnAboveUTF16 UTF-16 code units (astral characters count double).
func LongPathWarning(p string) (string, bool) {
	n := UTF16Len(p)
	if n <= WarnAboveUTF16 {
		return "", false
	}
	return fmt.Sprintf("path is %d UTF-16 code units (>= 260): may fail without long paths enabled: %s", n, p), true
}
