// Package envcap captures the environment at add time and replays it on later
// runs (away-spec.md section 5, D5/D7). Captures are content-addressed JSON
// sidecars under <state dir>/env and shared between jobs with the same
// environment; job.EnvRef holds the state-relative sidecar path.
package envcap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"away/internal/pathutil"
)

// Capture is one environment snapshot: the normalized PATH, the make
// executable resolved at add, and the captured environment with the make
// control variables stripped.
type Capture struct {
	Path string   `json:"path"`
	Make string   `json:"make"`
	Env  []string `json:"env"`
}

// strippedMakeVars are removed before storing and never replayed (D5/D7).
var strippedMakeVars = map[string]bool{
	"MAKEFLAGS":    true,
	"MFLAGS":       true,
	"MAKELEVEL":    true,
	"MAKE_TERMOUT": true,
	"MAKE_TERMERR": true,
}

// CaptureFrom builds a capture from environ (nil means os.Environ) and the
// resolved make path. Make control variables are removed (case-insensitive),
// PATH is converted to native form, and the result is canonical.
func CaptureFrom(environ []string, makePath string) Capture {
	if environ == nil {
		environ = os.Environ()
	}
	var pathVal, pathName string
	havePath := false
	env := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(name)
		if strippedMakeVars[upper] {
			continue
		}
		if upper == "PATH" {
			pathVal, pathName, havePath = value, name, true
			continue
		}
		env = append(env, entry)
	}
	if havePath {
		pathVal = normalizePath(pathVal)
		if pathName == "" {
			pathName = "PATH"
		}
		env = append(env, pathName+"="+pathVal)
	}
	sort.Strings(env)
	return Capture{Path: pathVal, Make: makePath, Env: env}
}

// normalizePath converts each non-empty PATH entry to native form when it is
// a path form pathutil recognizes; unrecognized entries stay verbatim.
func normalizePath(pathValue string) string {
	parts := filepath.SplitList(pathValue)
	for i, entry := range parts {
		if entry == "" {
			continue
		}
		if native, err := pathutil.Normalize(entry); err == nil {
			parts[i] = native
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

func canonical(c Capture) Capture {
	out := c
	out.Env = append([]string(nil), c.Env...)
	sort.Strings(out.Env)
	if out.Env == nil {
		out.Env = []string{}
	}
	return out
}

// Save writes c under <stateDir>/env and returns the state-relative ref
// ("env/<hash>.json"). Identical captures share one file.
func Save(stateDir string, c Capture) (string, error) {
	if stateDir == "" {
		return "", errors.New("envcap: empty state dir")
	}
	c = canonical(c)
	data, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("envcap: encode: %w", err)
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:16]) + ".json"
	ref := "env/" + name
	dir := filepath.Join(stateDir, "env")
	full := filepath.Join(dir, name)
	if _, err := os.Stat(full); err == nil {
		return ref, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("envcap: mkdir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".envcap-*.tmp")
	if err != nil {
		return "", fmt.Errorf("envcap: temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func(err error) (string, error) {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		return cleanup(fmt.Errorf("envcap: write: %w", err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("envcap: close: %w", err)
	}
	if err := os.Rename(tmpName, full); err != nil {
		_ = os.Remove(tmpName)
		if _, statErr := os.Stat(full); statErr == nil {
			return ref, nil
		}
		return "", fmt.Errorf("envcap: rename: %w", err)
	}
	return ref, nil
}

// Load reads the capture referenced by ref under stateDir.
func Load(stateDir, ref string) (Capture, error) {
	if stateDir == "" {
		return Capture{}, errors.New("envcap: empty state dir")
	}
	if ref == "" {
		return Capture{}, errors.New("envcap: empty ref")
	}
	full, err := pathutil.SafeRel(stateDir, ref)
	if err != nil {
		return Capture{}, fmt.Errorf("envcap: ref %q: %w", ref, err)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return Capture{}, fmt.Errorf("envcap: load %q: %w", ref, err)
	}
	var c Capture
	if err := json.Unmarshal(data, &c); err != nil {
		return Capture{}, fmt.Errorf("envcap: decode %q: %w", ref, err)
	}
	return c, nil
}
