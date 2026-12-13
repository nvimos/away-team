package runner

import (
	"os"
	"path/filepath"
	"strings"
)

// withPOSIXShell makes sh reachable for make on Windows. Task Scheduler
// starts away with the registry PATH, which has Git's cmd folder but not
// its usr\bin: make then finds no sh, falls back to cmd.exe, and recipes
// that work in the user's Git Bash fail (D53). When no PATH entry holds
// sh.exe, the usr\bin of the first Git on PATH (else of the default
// install folder) goes first, ahead of the WSL bash.exe alias in
// WindowsApps. An environment that already has sh, or a machine without
// Git, is returned unchanged.
func withPOSIXShell(env []string) []string {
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

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}
