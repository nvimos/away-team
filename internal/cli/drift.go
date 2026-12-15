package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	awayconfig "away/internal/config"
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
		if task.known && task.exists && !task.enabled {
			warnings = append(warnings, "warning: scheduled task is disabled: run away enable")
		}
		if task.triggerKnown && task.exists {
			every := configuredIntervalMinutes(dir)
			if task.args != "" && task.args != "tick-all" {
				warnings = append(warnings, fmt.Sprintf("warning: task action arguments are %q, want \"tick-all\": run away enable", task.args))
			}
			if task.interval > 0 && every > 0 && int(task.interval/time.Minute) != every {
				warnings = append(warnings,
					fmt.Sprintf("warning: task repeat interval is %dm, config says %dm: run away enable", int(task.interval/time.Minute), every))
			}
			if me := currentUserName(); task.user != "" && me != "" && !sameTaskUser(task.user, me) {
				warnings = append(warnings,
					fmt.Sprintf("warning: task runs under user %s, want %s: run away enable", task.user, me))
			}
			// Active jobs whose last tick is older than the interval.
			if old, ok := lastTickTime(dir); ok && len(activeJobs(dir)) > 0 {
				if age := cfgNow(cfg).Sub(old); age > time.Duration(every)*time.Minute {
					verb := "have"
					if n := len(activeJobs(dir)); n == 1 {
						verb = "has"
					}
					warnings = append(warnings, fmt.Sprintf("warning: %s %s not been ticked for %s (interval %dm): check the scheduled task (run: away enable)",
						jobCountLabel(len(activeJobs(dir))), verb, roundAge(age), every))
				}
			}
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
	exe          string // away binary the tick runs (legacy launcher unwrapped)
	actionExe    string // raw action executable (before unwrapping)
	exists       bool
	known        bool
	enabled      bool
	args         string
	user         string
	interval     time.Duration
	triggerKnown bool
}

// triggerInfoProvider is the optional scheduler extension describing the
// registered trigger/action details beyond the frozen TaskStatus.
type triggerInfoProvider interface {
	TriggerInfo() (interval time.Duration, args, user string, ok bool)
}

func configuredIntervalMinutes(dir string) int {
	every := awayconfig.DefaultRestartEveryMinutes
	if cf, err := awayconfig.Load(dir); err == nil && cf != nil && cf.Task.RestartEveryMinutes > 0 {
		every = cf.Task.RestartEveryMinutes
	}
	return every
}

func currentUserName() string {
	if v := os.Getenv("USERNAME"); v != "" {
		return v
	}
	return os.Getenv("USER")
}

func sameTaskUser(taskUser, me string) bool {
	u := taskUser
	if i := strings.LastIndexAny(u, `/\`); i >= 0 {
		u = u[i+1:]
	}
	return strings.EqualFold(u, me)
}

func jobCountLabel(n int) string {
	if n == 1 {
		return "1 active job"
	}
	return fmt.Sprintf("%d active jobs", n)
}

func roundAge(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dm", int(d/time.Minute))
}

// activeJobs reads active/blocked job ids; a newer/unreadable store
// returns none (the schema drift warning already explains it).
func activeJobs(dir string) []string {
	jobs, err := (&store.Store{Dir: dir}).Load()
	if err != nil {
		return nil
	}
	var ids []string
	for _, j := range jobs {
		if j.State == "active" || j.State == "blocked" {
			ids = append(ids, j.ID)
		}
	}
	return ids
}

// lastTickTime reads the newest tick_start timestamp from away.log.
func lastTickTime(dir string) (time.Time, bool) {
	names := []string{
		filepath.Join(dir, "away.log.3"),
		filepath.Join(dir, "away.log.2"),
		filepath.Join(dir, "away.log.1"),
		filepath.Join(dir, "away.log"),
	}
	var latest time.Time
	found := false
	for _, name := range names {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			if len(parts) < 2 || parts[1] != "tick_start" {
				continue
			}
			if t, err := time.Parse(time.RFC3339Nano, parts[0]); err == nil {
				if !found || t.After(latest) {
					latest, found = t, true
				}
			}
		}
		f.Close()
	}
	return latest, found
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
		t := driftTask{exists: ts.Exists, known: true, enabled: ts.Enabled}
		if !ts.Exists {
			return t
		}
		if r, ok := cfg.Scheduler.(interface{ RegisteredExe() string }); ok {
			t.exe = r.RegisteredExe()
		}
		if a, ok := cfg.Scheduler.(interface{ ActionExe() string }); ok {
			t.actionExe = a.ActionExe()
		}
		if p, ok := cfg.Scheduler.(triggerInfoProvider); ok {
			if iv, args, user, ok := p.TriggerInfo(); ok {
				t.triggerKnown = true
				t.interval, t.args, t.user = iv, args, user
			}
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
