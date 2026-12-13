// Package config owns <state dir>/config.json (away-config proposal,
// TASK-333): schema_version 1 with one search list per tool. It is the
// tier-1 source for internal/toolpaths resolution and the backing store
// of `away config`.
//
// Strictness (in the store's quarantine spirit): an unparseable file,
// unknown fields (top-level or tool keys), or a wrong schema_version is
// unusable — never silently reset. `away config` itself exits 1 on an
// unusable file; every other command falls back to PATH + built-ins
// (Resolution) and logs config_unusable once per process.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"away/internal/toolpaths"
)

// SchemaVersion is the only config schema this build reads and writes.
const SchemaVersion = 1

// Tools are the config keys, in canonical (alphabetical) order: the
// resolver treats each as its own tool (TASK-332).
var Tools = []string{"cmd", "make", "powershell", "pwsh", "sh"}

func knownTool(name string) bool {
	for _, t := range Tools {
		if t == name {
			return true
		}
	}
	return false
}

// File is the on-disk config shape.
type File struct {
	SchemaVersion int                 `json:"schema_version"`
	Tools         map[string][]string `json:"tools"`
}

// Path returns the config file path for a state dir.
func Path(stateDir string) string { return filepath.Join(stateDir, "config.json") }

// Defaults returns the seeded default config: the built-in known
// locations per tool (TASK-332), as directories; entries are tried as a
// file first, then as a directory holding the tool. Lists are never nil
// so the written file always carries every key.
func Defaults(env []string) *File {
	tools := map[string][]string{}
	r := toolpaths.Resolver{Env: env}
	for _, t := range Tools {
		dirs := r.BuiltinDirs(t)
		if dirs == nil {
			dirs = []string{}
		}
		tools[t] = dirs
	}
	return &File{SchemaVersion: SchemaVersion, Tools: tools}
}

// Load reads and strictly validates the config file. A missing file is
// (nil, nil); anything else wrong is an error naming the cause.
func Load(stateDir string) (*File, error) {
	data, err := os.ReadFile(Path(stateDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("config: read %s: %w", Path(stateDir), err)
	}
	return Parse(data)
}

// Parse strictly decodes config bytes: unknown fields, trailing data,
// a wrong schema_version, and unknown tool keys are all errors.
func Parse(data []byte) (*File, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("config: parse: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("config: parse: trailing data after the config object")
		}
		return nil, fmt.Errorf("config: parse: %w", err)
	}
	if f.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("config: schema_version %d, want %d", f.SchemaVersion, SchemaVersion)
	}
	for k := range f.Tools {
		if !knownTool(k) {
			return nil, fmt.Errorf("config: unknown tool key %q (want one of %v)", k, Tools)
		}
	}
	if f.Tools == nil {
		f.Tools = map[string][]string{}
	}
	for k, v := range f.Tools {
		if v == nil {
			f.Tools[k] = []string{}
		}
	}
	return &f, nil
}

// ToolList returns the stored list for tool (nil when absent).
func (f *File) ToolList(tool string) []string {
	if f == nil {
		return nil
	}
	return f.Tools[tool]
}

// Effective returns the dump view: missing tools filled from the
// built-in defaults, present lists kept verbatim. The file itself is
// never rewritten by this: a partial file stays partial on disk.
func (f *File) Effective(env []string) *File {
	out := &File{SchemaVersion: SchemaVersion, Tools: map[string][]string{}}
	def := Defaults(env).Tools
	keys := append([]string(nil), Tools...)
	for _, t := range keys {
		if v, ok := f.Tools[t]; ok {
			out.Tools[t] = append([]string{}, v...)
		} else {
			out.Tools[t] = append([]string{}, def[t]...)
		}
	}
	return out
}

// Marshal renders the canonical config bytes: indented JSON with
// sorted tool keys and a trailing newline, so a hand-edited file stays
// diffable and a second dump-without-rewrite is byte-observable.
func (f *File) Marshal() ([]byte, error) {
	// Rebuild with sorted keys and non-nil lists for stable bytes.
	norm := &File{SchemaVersion: f.SchemaVersion, Tools: map[string][]string{}}
	keys := make([]string, 0, len(f.Tools))
	for k := range f.Tools {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := f.Tools[k]
		if v == nil {
			v = []string{}
		}
		norm.Tools[k] = v
	}
	b, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("config: marshal: %w", err)
	}
	return append(b, '\n'), nil
}

// Write stores f at the canonical bytes, creating the state dir when
// needed, via a temp file + rename in the same directory.
func Write(stateDir string, f *File) error {
	b, err := f.Marshal()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return fmt.Errorf("config: create state dir: %w", err)
	}
	tmp, err := os.CreateTemp(stateDir, "config-*.json.tmp")
	if err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("config: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	if err := os.Rename(tmp.Name(), Path(stateDir)); err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	return nil
}

// unusableOnce guards the once-per-process config_unusable report: tick
// resolves tools per job per cycle and must not spam away.log.
var unusableOnce sync.Once

// Resolution returns the tier-1 tool lists for resolution from the
// config file: the file's own lists (absent tools stay absent — the
// effective-view fill is dump-only, built-ins remain tier 3). A missing
// file is an empty tier 1. An unusable file falls back to an empty tier
// 1 and reports through report at most once per process.
func Resolution(stateDir string, report func(error)) map[string][]string {
	f, err := Load(stateDir)
	if err != nil {
		if report != nil {
			unusableOnce.Do(func() { report(err) })
		}
		return nil
	}
	if f == nil {
		return nil
	}
	out := make(map[string][]string, len(f.Tools))
	for k, v := range f.Tools {
		out[k] = append([]string{}, v...)
	}
	return out
}
