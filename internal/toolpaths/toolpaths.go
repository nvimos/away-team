// Package toolpaths resolves the external tools away launches or relies
// on (sh, make, pwsh, powershell, cmd) to one executable path: first hit
// wins across (1) the config file's per-tool list (TASK-333; entries are
// executable paths or directories, expanded at lookup time), (2) PATH,
// and (3) built-in known locations. Locating a tool never makes it the
// recipe shell: sh stays the POSIX default and a Makefile's SHELL :=
// choice is respected (away-config proposal, TASK-332).
//
// Resolution is pure: the caller injects the environment ("KEY=value"
// entries, nil meaning os.Environ) and an existence probe, so tests run
// against fake filesystems. No hit anywhere returns "" and callers keep
// their previous behaviour (make's own error, an unchanged PATH).
package toolpaths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Resolver carries Lookup's inputs. Config maps a tool name to its
// configured candidate entries in search order. Exists reports whether
// a candidate path is an executable file; nil means StatExecutable.
type Resolver struct {
	Config map[string][]string
	Env    []string
	Exists func(string) bool
	// GOOS selects the built-in known locations and executable
	// extensions; "" means runtime.GOOS. PATH splitting follows the
	// host separator (filepath.SplitList).
	GOOS string
}

func (r Resolver) goos() string {
	if r.GOOS != "" {
		return r.GOOS
	}
	return runtime.GOOS
}

func (r Resolver) exists() func(string) bool {
	if r.Exists != nil {
		return r.Exists
	}
	return StatExecutable
}

func (r Resolver) envList() []string {
	if r.Env != nil {
		return r.Env
	}
	return os.Environ()
}

// envValue returns the last value for name (case-insensitive) in env.
func envValue(env []string, name string) string {
	v := ""
	for _, e := range env {
		k, val, _ := strings.Cut(e, "=")
		if strings.EqualFold(k, name) {
			v = val
		}
	}
	return v
}

// ExpandVars expands %NAME% references (case-insensitive) from env.
// ok is false when a referenced variable is unset or empty: such a
// candidate cannot be located and is skipped, never expanded halfway.
func ExpandVars(s string, env []string) (string, bool) {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			b.WriteString(s)
			return b.String(), true
		}
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			b.WriteString(s)
			return b.String(), true
		}
		j += i + 1
		b.WriteString(s[:i])
		name := s[i+1 : j]
		v := envValue(env, name)
		if v == "" {
			return "", false
		}
		b.WriteString(v)
		s = s[j+1:]
	}
}

// StatExecutable is the default probe: a regular file, plus the
// executable bit when the host has one (unix).
func StatExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o111 == 0 {
		return false
	}
	return true
}

// extensions returns the executable suffixes tried for tool under this
// resolver's GOOS: on Windows ".exe" (plus PATHEXT entries when the
// environment sets it) and the bare name; elsewhere the bare name.
func (r Resolver) extensions(tool string) []string {
	if r.goos() != "windows" {
		return []string{""}
	}
	if filepath.Ext(tool) != "" {
		return []string{""}
	}
	exts := []string{".exe"}
	if pe := envValue(r.envList(), "PATHEXT"); pe != "" {
		for _, e := range strings.Split(pe, ";") {
			e = strings.TrimSpace(e)
			if e != "" && !strings.EqualFold(e, ".exe") {
				exts = append(exts, e)
			}
		}
	}
	return append(exts, "")
}

// BuiltinDirs returns the built-in known directories for tool on this
// resolver's GOOS (Windows only; empty elsewhere), with %VAR% entries
// expanded from the resolver environment and unexpandable ones dropped.
func (r Resolver) BuiltinDirs(tool string) []string {
	if r.goos() != "windows" {
		return nil
	}
	env := r.envList()
	expand := func(dirs []string) []string {
		var out []string
		for _, d := range dirs {
			if v, ok := ExpandVars(d, env); ok && v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	switch tool {
	case "sh", "make":
		return expand([]string{
			`%ProgramFiles%\Git\usr\bin`,
			`%ProgramFiles(x86)%\Git\usr\bin`,
			`%LOCALAPPDATA%\Programs\Git\usr\bin`,
			`C:\tools\Shuttlecraft\usr\bin`,
			`A:\bin`,
		})
	case "pwsh":
		return expand([]string{
			`C:\Program Files\PowerShell\7`,
			`%LOCALAPPDATA%\Microsoft\WindowsApps`,
		})
	case "powershell":
		return expand([]string{
			`%SystemRoot%\System32\WindowsPowerShell\v1.0`,
		})
	case "cmd":
		return expand([]string{
			`%SystemRoot%\System32`,
		})
	}
	return nil
}

// Builtins returns the built-in candidate executable paths for tool, in
// search order.
func (r Resolver) Builtins(tool string) []string {
	var out []string
	for _, d := range r.BuiltinDirs(tool) {
		for _, ext := range r.extensions(tool) {
			out = append(out, filepath.Join(d, tool+ext))
		}
	}
	return out
}

// Lookup returns the first existing executable for tool, or "" when no
// tier hits: config entries first (an entry is tried as a file, then as
// a directory holding the tool), then PATH, then — for sh/make on
// Windows — the usr\bin directories relative to a git.exe found on
// PATH (the same candidates the runner's POSIX-shell shim uses, so
// provenance and the actually-used shell agree), then built-in
// locations.
func (r Resolver) Lookup(tool string) string {
	env := r.envList()
	exists := r.exists()
	exts := r.extensions(tool)

	tryName := func(dir string) string {
		for _, ext := range exts {
			p := filepath.Join(dir, tool+ext)
			if exists(p) {
				return p
			}
		}
		return ""
	}

	for _, entry := range r.Config[tool] {
		p, ok := ExpandVars(entry, env)
		if !ok || p == "" {
			continue
		}
		if exists(p) {
			return p
		}
		if hit := tryName(p); hit != "" {
			return hit
		}
	}
	if hit := tryNameInPATH(tool, exts, envValue(env, "PATH"), exists); hit != "" {
		return hit
	}
	if r.goos() == "windows" && (tool == "sh" || tool == "make") {
		for _, d := range filepath.SplitList(envValue(env, "PATH")) {
			if d == "" || !exists(filepath.Join(d, "git.exe")) {
				continue
			}
			for _, cand := range []string{
				filepath.Join(d, "..", "usr", "bin"),
				filepath.Join(d, "..", "..", "usr", "bin"),
			} {
				if hit := tryName(cand); hit != "" {
					return hit
				}
			}
		}
	}
	for _, p := range r.Builtins(tool) {
		if exists(p) {
			return p
		}
	}
	return ""
}

func tryNameInPATH(tool string, exts []string, pathVal string, exists func(string) bool) string {
	for _, d := range filepath.SplitList(pathVal) {
		if d == "" {
			continue
		}
		for _, ext := range exts {
			p := filepath.Join(d, tool+ext)
			if exists(p) {
				return p
			}
		}
	}
	return ""
}

// LookupInConfig returns the first hit in the config tier alone (tier
// 1), or "" when no configured entry exists. The runner uses it for the
// config-beats-PATH sh preference (TASK-333 review pin 3).
func (r Resolver) LookupInConfig(tool string) string {
	env := r.envList()
	exists := r.exists()
	exts := r.extensions(tool)
	for _, entry := range r.Config[tool] {
		p, ok := ExpandVars(entry, env)
		if !ok || p == "" {
			continue
		}
		if exists(p) {
			return p
		}
		for _, ext := range exts {
			cand := filepath.Join(p, tool+ext)
			if exists(cand) {
				return cand
			}
		}
	}
	return ""
}

// Lookup is the package-level convenience over a default Resolver.
func Lookup(tool string, config map[string][]string, env []string) string {
	return Resolver{Config: config, Env: env}.Lookup(tool)
}
