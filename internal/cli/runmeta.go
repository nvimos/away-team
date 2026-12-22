package cli

import (
	"path/filepath"
	"sort"
	"strings"

	"away/internal/job"
	"away/internal/runlogs"
)

// runMeta is what a run-log line shows about its job: the colour key,
// the dir basename, the target and the vars ("k=v ..."), each "-" when
// unknown.
type runMeta struct {
	dirKey, base, target, vars string
}

// runMetaFor takes dir/target/vars from the store when the job still
// exists, otherwise from the log file's header record (removed jobs),
// and falls back to "-" only when neither knows.
func runMetaFor(jobID string, f runlogs.File, jobs map[string]job.Job) runMeta {
	m := runMeta{dirKey: jobID, base: "-", target: "-", vars: "-"}
	var dir, target string
	var vars map[string]string
	if j, ok := jobs[jobID]; ok {
		dir, target, vars = j.Shown(), j.Target, j.Vars
	} else if f.Path != "" {
		if h, err := runlogs.ReadHeader(f.Path); err == nil {
			dir, target, vars = h.Dir, h.Target, h.Vars
		}
	}
	if dir != "" {
		m.dirKey = dir
		if j, ok := jobs[jobID]; ok {
			m.dirKey = j.Dir // one colour per real folder, as in away list
		}
		if b := filepath.Base(filepath.Clean(dir)); b != "" && b != "." && b != string(filepath.Separator) {
			m.base = b
		}
	}
	if target != "" {
		m.target = target
	}
	if s := formatVars(vars); s != "" {
		m.vars = s
	}
	return m
}

// formatVars renders vars as sorted "k=v" pairs separated by spaces.
func formatVars(vars map[string]string) string {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+vars[k])
	}
	return strings.Join(parts, " ")
}
