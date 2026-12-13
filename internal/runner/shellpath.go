package runner

import (
	"os"
	"path/filepath"
	"strings"

	"away/internal/toolpaths"
)

// withPOSIXShell makes sh reachable for make on Windows. Task Scheduler
// starts away with the registry PATH, which has Git's cmd folder but not
// its usr\bin: make then finds no sh, falls back to cmd.exe, and recipes
// that work in the user's Git Bash fail (D54). When no PATH entry holds
// sh.exe, the usr\bin of the first Git on PATH, then the built-in known
// locations from toolpaths (TASK-332: per-user Git, Shuttlecraft,
// A:\bin, ...), goes first, ahead of the WSL bash.exe alias in
// WindowsApps. An environment that already has sh, or a machine with no
// sh anywhere, is returned unchanged. Only the PATH make runs with is
// adjusted: make owns the recipe-shell choice (SHELL := is respected).
func withPOSIXShell(env []string, toolConfig map[string][]string) []string {
	// Config tier first (TASK-333): a configured sh puts its directory
	// ahead of every other candidate — even ahead of a sh already on
	// PATH. That precedence is what "config beats PATH" means here.
	if hit := (toolpaths.Resolver{Config: toolConfig, Env: env, Exists: isFile}).LookupInConfig("sh"); hit != "" {
		return prependPATHDir(env, filepath.Dir(hit))
	}
	at, path := -1, ""
	programFiles := ""
	for i, e := range env {
		name, v, _ := strings.Cut(e, "=")
		switch strings.ToUpper(name) {
		case "PATH":
			at, path = i, v
		case "PROGRAMFILES":
			programFiles = v
		}
	}
	var candidates []string
	for _, d := range filepath.SplitList(path) {
		if d == "" {
			continue
		}
		if isFile(filepath.Join(d, "sh.exe")) {
			return env
		}
		if isFile(filepath.Join(d, "git.exe")) {
			candidates = append(candidates,
				filepath.Join(d, "..", "usr", "bin"),       // Git\cmd, Git\bin
				filepath.Join(d, "..", "..", "usr", "bin")) // Git\mingw64\bin
		}
	}
	if programFiles != "" {
		candidates = append(candidates, filepath.Join(programFiles, "Git", "usr", "bin"))
	}
	// Built-in known locations (TASK-332), %VAR% expanded from this
	// environment at lookup time. The config-file tier (TASK-333)
	// slots in ahead of PATH here when it lands.
	candidates = append(candidates, toolpaths.Resolver{Env: env, Exists: isFile}.BuiltinDirs("sh")...)
	for _, c := range candidates {
		if !isFile(filepath.Join(c, "sh.exe")) {
			continue
		}
		if at < 0 {
			return append(env, "PATH="+c)
		}
		out := append([]string(nil), env...)
		name, _, _ := strings.Cut(env[at], "=")
		out[at] = name + "=" + c + string(filepath.ListSeparator) + path
		return out
	}
	return env
}

// prependPATHDir returns env with dir first on its PATH entry (the
// entry's original name spelling is kept), or with a new PATH entry
// appended when env has none.
func prependPATHDir(env []string, dir string) []string {
	for i, e := range env {
		name, v, hasEq := strings.Cut(e, "=")
		if hasEq && strings.EqualFold(name, "PATH") {
			out := append([]string(nil), env...)
			out[i] = name + "=" + dir + string(filepath.ListSeparator) + v
			return out
		}
	}
	return append(append([]string(nil), env...), "PATH="+dir)
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
