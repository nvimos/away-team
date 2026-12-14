// Package config owns <state dir>/config.toml (away-config proposal,
// TASK-333): schema_version 1 with one search list per tool, plus the
// away behaviour knobs (idle gating, hang-around, restart interval). It
// is the tier-1 source for internal/toolpaths resolution, the backing
// store of `away config`, and the source of the idle/restart settings.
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

	"github.com/BurntSushi/toml"
	"away/internal/toolpaths"
)

// SchemaVersion is the only config schema this build reads and writes.
const SchemaVersion = 1

// DefaultRestartEveryMinutes is the scheduled-task repeat interval when
// the config omits it (or sets 0).
const DefaultRestartEveryMinutes = 15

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

// IdleConfig holds the idle-gating knobs.
type IdleConfig struct {
	// IdleOnly, when true (default), runs only while the machine is
	// idle; false disables the idle-only mode and runs regardless.
	IdleOnly *bool `toml:"idle_only"`
	// HangAround, when true, keeps the supervisor alive and re-checks
	// the queue every RestartEveryMinutes instead of exiting once it
	// drains; false (default) is the spec 6.2 exit-on-empty behaviour.
	HangAround *bool `toml:"hang_around"`
}

// TaskConfig holds the scheduling knobs.
type TaskConfig struct {
	// RestartEveryMinutes is the scheduled task's repeat interval.
	RestartEveryMinutes int `toml:"restart_every_minutes"`
}

// File is the on-disk config shape.
type File struct {
	SchemaVersion int                 `toml:"schema_version"`
	Tools         map[string][]string `toml:"tools"`
	Idle          IdleConfig          `toml:"idle"`
	Task          TaskConfig          `toml:"task"`
}

// Path returns the config file path for a state dir.
func Path(stateDir string) string { return filepath.Join(stateDir, "config.toml") }

// legacyJSONPath is the pre-TOML location, kept for one-shot migration.
func legacyJSONPath(stateDir string) string { return filepath.Join(stateDir, "config.json") }

// Defaults returns the seeded default config.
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
	idleOnly := true
	hangAround := false
	return &File{
		SchemaVersion: SchemaVersion,
		Tools:         tools,
		Idle:          IdleConfig{IdleOnly: &idleOnly, HangAround: &hangAround},
		Task:          TaskConfig{RestartEveryMinutes: DefaultRestartEveryMinutes},
	}
}

// Load reads and strictly validates the config file. A missing file is
// (nil, nil); anything else wrong is an error naming the cause. A legacy
// config.json is migrated to config.toml on first read.
func Load(stateDir string) (*File, error) {
	data, err := os.ReadFile(Path(stateDir))
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("config: read %s: %w", Path(stateDir), err)
		}
		// One-shot migration from the pre-TOML JSON file.
		if jdata, jerr := os.ReadFile(legacyJSONPath(stateDir)); jerr == nil {
			f, perr := parseLegacyJSON(jdata)
			if perr != nil {
				return nil, perr
			}
			if werr := Write(stateDir, f); werr != nil {
				return nil, werr
			}
			_ = os.Remove(legacyJSONPath(stateDir))
			return f, nil
		}
		return nil, nil
	}
	return Parse(data)
}

type legacyJSONFile struct {
	SchemaVersion int                 `json:"schema_version"`
	Tools         map[string][]string `json:"tools"`
}

func parseLegacyJSON(data []byte) (*File, error) {
	var lf legacyJSONFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&lf); err != nil {
		return nil, fmt.Errorf("config: parse legacy json: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("config: parse legacy json: trailing data after the config object")
		}
		return nil, fmt.Errorf("config: parse legacy json: %w", err)
	}
	if lf.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("config: schema_version %d, want %d", lf.SchemaVersion, SchemaVersion)
	}
	for k := range lf.Tools {
		if !knownTool(k) {
			return nil, fmt.Errorf("config: unknown tool key %q (want one of %v)", k, Tools)
		}
	}
	if lf.Tools == nil {
		lf.Tools = map[string][]string{}
	}
	for k, v := range lf.Tools {
		if v == nil {
			lf.Tools[k] = []string{}
		}
	}
	idleOnly := true
	hangAround := false
	return &File{
		SchemaVersion: SchemaVersion,
		Tools:         lf.Tools,
		Idle:          IdleConfig{IdleOnly: &idleOnly, HangAround: &hangAround},
		Task:          TaskConfig{RestartEveryMinutes: DefaultRestartEveryMinutes},
	}, nil
}

// Parse strictly decodes config bytes.
func Parse(data []byte) (*File, error) {
	var f File
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return nil, fmt.Errorf("config: parse: %w", err)
	}
	if len(md.Undecoded()) > 0 {
		keys := make([]string, 0, len(md.Undecoded()))
		for _, k := range md.Undecoded() {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		return nil, fmt.Errorf("config: unknown field %q", keys[0])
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

// Effective returns the dump view: missing tools filled from the built-in
// defaults, present lists kept verbatim; idle/task knobs filled with
// defaults when unset. The file itself is never rewritten by this.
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
	idleOnly := true
	hangAround := false
	if f.Idle.IdleOnly != nil {
		idleOnly = *f.Idle.IdleOnly
	}
	if f.Idle.HangAround != nil {
		hangAround = *f.Idle.HangAround
	}
	b1, b2 := idleOnly, hangAround
	out.Idle = IdleConfig{IdleOnly: &b1, HangAround: &b2}
	restart := f.Task.RestartEveryMinutes
	if restart <= 0 {
		restart = DefaultRestartEveryMinutes
	}
	out.Task = TaskConfig{RestartEveryMinutes: restart}
	return out
}

// Marshal renders the canonical config bytes (TOML).
func (f *File) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = "  "
	if err := enc.Encode(f); err != nil {
		return nil, fmt.Errorf("config: marshal: %w", err)
	}
	return buf.Bytes(), nil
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
	tmp, err := os.CreateTemp(stateDir, "config-*.toml.tmp")
	if err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("config: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: close: %w", err)
	}
	if err := os.Rename(tmp.Name(), Path(stateDir)); err != nil {
		return fmt.Errorf("config: write: %w", err)
	}
	return nil
}

// unusableOnce guards the once-per-process config_unusable report.
var unusableOnce sync.Once

// Resolution returns the tier-1 tool lists for resolution from the
// config file.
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
