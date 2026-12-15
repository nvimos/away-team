package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"away/internal/log"
	"away/internal/store"
)

// driftTaskProbe is the fast schtasks XML probe used by `away list` and
// `away info` drift checks. It never invokes PowerShell. Cached per process
// so repeated calls in tests and helpers stay fast.
var driftTaskProbe = sync.OnceValue(func() quickTask { return quickTaskProbe() })

// driftWarnings returns one warning line per disagreement between the
// installed binary/task, the away.log tick version and the job store/locks.
// Empty when everything agrees or cannot be determined.
func driftWarnings(cfg Config) []string {
	dir, err := stateDir(cfg)
	if err != nil {
		return nil
	}
	var warnings []string

	// 1. Job store schema newer than this binary.
	if v, ok := jobsSchemaVersion(dir); ok && v > store.SchemaVersion {
		warnings = append(warnings,
			fmt.Sprintf("warning: job store schema_version %d is newer than this away (supports %d): upgrade away before it can read jobs", v, store.SchemaVersion))
	}

	// 2. Registered task action binary: missing exe, or another binary
	// than this one.
	if task := driftTaskInfo(cfg); task.known && task.exists {
		action := task.actionExe
		if action == "" {
			action = task.exe
		}
		self, selfErr := os.Executable()
		switch {
		case action != "" && !fileExists(action):
			warnings = append(warnings,
				fmt.Sprintf("warning: task action exe does not exist: %s (the task cannot start; run: away enable)", filepath.ToSlash(action)))
		case task.exe != "" && selfErr == nil && !sameFile(self, task.exe):
			warnings = append(warnings,
				fmt.Sprintf("warning: task runs another away: %s (this one: %s); run: away enable",
					filepath.ToSlash(task.exe), filepath.ToSlash(self)))
		}
	}

	// 3. Last tick came from an older/newer build.
	if tickVer, found := log.TickVersion(dir); found {
		self := cfg.Version
		if self == "" {
			self = VersionFallback
		}
		if tickVer != self {
			if tickVer == "" {
				warnings = append(warnings, "warning: the last tick ran away that records no version (older build): run make install")
			} else {
				warnings = append(warnings,
					fmt.Sprintf("warning: the last tick ran away %s (this build is %s): run make install", tickVer, self))
			}
		}
	}

	// 4. Leftover lock sidecars/claims owned by dead pids.
	warnings = append(warnings, lockDriftWarnings(cfg, dir)...)
	return warnings
}

func printDriftWarnings(out io.Writer, warnings []string) {
	for _, w := range warnings {
		fmt.Fprintln(out, w)
	}
}

// jobsSchemaVersion reads only the wrapper's schema_version without
// loading or changing the store. ok=false when the file is missing,
// unreadable or not a JSON object with a numeric schema_version.
func jobsSchemaVersion(dir string) (int, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "jobs.json"))
	if err != nil {
		return 0, false
	}
	var probe struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || probe.SchemaVersion == nil {
		return 0, false
	}
	return *probe.SchemaVersion, true
}

// driftTaskInfo describes the scheduled task action using the injected
// Scheduler seam when present, else the fast schtasks XML probe (never
// PowerShell). known=false when the task state could not be read.
type driftTask struct {
	exe       string // away binary the tick runs (legacy launcher unwrapped)
	actionExe string // raw action executable (before unwrapping)
	exists    bool
	known     bool
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func driftTaskInfo(cfg Config) driftTask {
	if cfg.Scheduler != nil {
		ts, err := cfg.Scheduler.Status()
		if err != nil {
			return driftTask{}
		}
		t := driftTask{exists: ts.Exists, known: true}
		if !ts.Exists {
			return t
		}
		if r, ok := cfg.Scheduler.(interface{ RegisteredExe() string }); ok {
			t.exe = r.RegisteredExe()
		}
		if a, ok := cfg.Scheduler.(interface{ ActionExe() string }); ok {
			t.actionExe = a.ActionExe()
		}
		if t.exe == "" {
			t.exe = t.actionExe
		}
		return t
	}
	// Library/test calls with neither an injected scheduler nor a binary
	// version do not probe the host Task Scheduler (tests never want
	// warnings from the machine's real installed task); the real CLI
	// always carries a version string.
	if cfg.Version == "" {
		return driftTask{}
	}
	q := driftTaskProbe()
	if !q.ok {
		return driftTask{}
	}
	if q.state == "not registered (run: away enable)" {
		return driftTask{known: true}
	}
	return driftTask{exe: q.exe, actionExe: q.exe, exists: true, known: true}
}

// lockDriftWarnings flags leftover holder sidecars (.lock.pid) and
// single-flight claims (.claim) whose recorded pid is no longer alive.
// The .lock files themselves stay after a clean release by design and are
// not flagged.
func lockDriftWarnings(cfg Config, dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	st := &store.Store{Dir: dir, Alive: cfg.Alive}
	var warnings []string
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".lock.pid") || strings.HasSuffix(name, ".claim") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(dir, name)
		pid := 0
		if strings.HasSuffix(name, ".lock.pid") {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var c struct {
				PID int `json:"pid"`
			}
			if err := json.Unmarshal(data, &c); err != nil {
				continue
			}
			pid = c.PID
		}
		if pid <= 0 || st.PIDAlive(pid, 0) {
			continue
		}
		if strings.HasSuffix(name, ".lock.pid") {
			lockName := strings.TrimSuffix(name, ".pid")
			warnings = append(warnings,
				fmt.Sprintf("warning: leftover lock file %s from dead pid %d (safe to ignore; the OS lock is free)", lockName, pid))
		} else {
			warnings = append(warnings,
				fmt.Sprintf("warning: leftover run claim %s from dead pid %d (stale, will be reaped)", name, pid))
		}
	}
	return warnings
}
