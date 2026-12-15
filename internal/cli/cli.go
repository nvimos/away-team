// Package cli implements the Away Team command-line surface
// (away-spec.md section 3): subcommand routing, admission (add), list,
// status, cancel (interactive and direct), resume, prune and logs.
//
// Routing (spec section 3): the first argument is a subcommand only when it
// is one of the known names; otherwise the whole invocation is treated as
// `away add`. Exit codes: 0 success, 1 rejected/failed/no match, 2 usage
// error, 3 timeout (including the interactive prompt and probe timeouts),
// 130 interrupted (Ctrl-C), 143 aborted by `away terminate`/`away stop`.
//
// Seams implemented by wave D (this package): tick-all runs the internal/tick
// supervisor with the real store and runner (AWAY_FAKE_IDLE=1 selects the
// always-idle fake, D32); enable/disable/status drive the scheduled task
// through the Scheduler seam (internal/sched, D29). terminate/stop
// (TASK-317) signal live away processes over the internal/terminate
// registry. Battery/sleep sections of status stay wave E TODOs.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"away/internal/args"
	"away/internal/job"
	"away/internal/log"
	"away/internal/makefile"
	"away/internal/store"
)

// Exit codes (away-spec.md section 3).
const (
	ExitOK       = 0
	ExitRejected = 1 // rejected / failed / no match
	ExitUsage    = 2 // usage error, or a not-yet-implemented subcommand
	ExitTimeout  = 3 // timeout: probe cap, interactive prompt timeout
	ExitSignal   = 130
	ExitAborted  = 143 // deliberate named-event abort (terminate/stop), TASK-317
)

// subcommands is the exact routing set from spec section 3.
var subcommands = map[string]bool{
	"add": true, "list": true, "status": true, "enable": true,
	"disable": true, "cancel": true, "resume": true, "prune": true,
	"stop": true, "terminate": true, "logs": true, "tick-all": true, "remove": true,
	"run":        true, "runs": true, "info": true,
	"completion": true, "__complete": true, "contract": true,
	"config": true,
}

// subcommandOrder is the spec section 3 declaration order (it matches
// the help output's grouping): the display order for prefix-matching
// candidates and for `away help <prefix>` resolution. `help` sits with
// the global synonyms at the end.
var subcommandOrder = []string{
	"add", "resume", "prune", "list", "status", "logs", "runs", "info",
	"run", "cancel", "remove", "stop", "terminate", "enable", "disable",
	"tick-all", "help", "completion", "contract", "config",
}

// Config carries the injectable seams for tests. The zero value is the
// production configuration.
type Config struct {
	// StateDir overrides the state directory (tests). Empty means
	// %LOCALAPPDATA%\away on Windows, else the user state dir + /away.
	StateDir string
	// Stdin, Stdout, Stderr default to the os equivalents.
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Args are the arguments after the program name.
	Args []string
	// Context, when set, is the invocation context (the binary wires
	// Ctrl-C cancellation into it). Nil means context.Background().
	Context context.Context
	// Scheduler is the injectable job.Scheduler seam for enable/disable
	// (and the task section of status). Nil means the real
	// PowerShell-cmdlet scheduler (internal/sched).
	Scheduler job.Scheduler
	// Version is the binary version string (cmd/away injects it; empty
	// falls back to VersionFallback for `away -V`/`--version`).
	Version string
	// Alive overrides the store's PID-liveness probe (tests). Nil uses
	// the store default (internal/store pidAlive). Used by remove's
	// live-run guard (D42).
	Alive func(pid int, created int64) bool
	// BackgroundRun overrides the detached re-exec for `away run`
	// (tests). Nil spawns the real child; the return is the child pid.
	BackgroundRun func(id string) (pid int, err error)
	// MakeRunner, when set, replaces the real exec runner used by the
	// bare listing's admission-parity target check (tests). Nil uses
	// makefile.CheckTarget's real process runner.
	MakeRunner makefile.Runner
	// toolConfig is the tier-1 tool search lists loaded once per
	// invocation (TASK-333); nil for direct/library calls.
	toolConfig map[string][]string
}

// Main runs one CLI invocation and returns the process exit code.
func Main(cfg Config) int {
	out := cfg.Stdout
	if out == nil {
		out = os.Stdout
	}
	errw := cfg.Stderr
	if errw == nil {
		errw = os.Stderr
	}
	if cfg.Stdin == nil {
		cfg.Stdin = os.Stdin
	}
	if len(cfg.Args) == 0 {
		// Bare invocation (owner, 2026-12-13): context-aware. With
		// compatible make targets in the current directory it lists them
		// with one-liner commands that would schedule each (printing
		// only, never scheduling); without them it prints the brief
		// help. Full help stays at -h.
		return runBare(cfg, out, errw)
	}
	// Make-program prefix (owner request, 2026-12-13): `away make
	// <target> ...` and `away gmake <target> ...` drop the leading make
	// program name and route the rest as if it were typed directly, so
	// pasted make invocations schedule without hand-editing.
	if a := cfg.Args[0]; a == "make" || a == "gmake" {
		cfg.Args = cfg.Args[1:]
		if len(cfg.Args) == 0 {
			return runBare(cfg, out, errw)
		}
	}
	// Help flags stack (D53, help.go); the word `help` counts as one h.
	// A leading pure -v/--verbose stacks too when a later argument asks
	// for help (`away -v -h` is level 2, like -vh); `-v` alone still
	// prints the version via the synonym below.
	if h, _, ok := helpWeight(cfg.Args[0]); ok && (h > 0 || asksHelp(cfg.Args[1:]...)) {
		level, names := splitHelp(cfg.Args)
		return runHelp(level, names, out, errw)
	}
	// Prefix matching at the command position (openspec:
	// away-prefix-matching): an exact or unique case-insensitive prefix
	// routes to its subcommand; an ambiguous prefix refuses with the
	// candidates in declaration order and runs nothing. A prefix that
	// matches nothing falls through to `add` below (bare make target).
	if resolved, cands, ok := args.ResolveCommand(cfg.Args[0], subcommandOrder); ok {
		if resolved == "help" {
			level, names := splitHelp(cfg.Args[1:])
			return runHelp(level+1, names, out, errw)
		}
		cfg.Args = append([]string{resolved}, cfg.Args[1:]...)
	} else if len(cands) > 1 {
		fmt.Fprintf(errw, "away: ambiguous command %q, could be: %s\n",
			cfg.Args[0], strings.Join(cands, ", "))
		return ExitUsage
	} else if syn := versionSynonym(cfg.Args[0]); syn != "" {
		// Version-synonym exception (rule 7): the global help and
		// version synonyms never fall through to add; a prefix of
		// either resolves (`away v`, `away -ver`).
		if syn == "help" {
			level, names := splitHelp(cfg.Args[1:])
			return runHelp(level+1, names, out, errw)
		}
		printVersion(out, cfg.Version)
		return ExitOK
	} else if _, found := findSection(cfg.Args[0]); found && asksHelp(cfg.Args[1:]...) {
		// `away schedule -h`: a section name only counts together with a
		// help flag; without one it stays a make target.
		level, names := splitHelp(cfg.Args)
		return runHelp(level, names, out, errw)
	}
	cmd := cfg.Args[0]
	rest := cfg.Args[1:]
	if !subcommands[cmd] {
		// Bare make target: the whole invocation is an add.
		cmd, rest = "add", cfg.Args
	}
	ctx := cfg.Context
	if ctx == nil {
		ctx = context.Background()
	}
	// Per-command --help (owner request, 2026-12-13): a general flag on
	// every subcommand. Commands with detailed help print it; the rest
	// answer "no more help for <command>".
	if asksHelp(rest...) {
		printCommandHelp(out, cmd)
		return ExitOK
	}
	// Tier-1 tool lists (TASK-333): loaded once per invocation so a
	// corrupt config logs config_unusable here (once per process) and
	// every consumer below resolves against the same lists. `config`
	// itself manages the file (exit 1 on corruption); `__complete`
	// stays strictly read-only.
	if cmd != "config" && cmd != "__complete" {
		cfg.toolConfig = loadToolConfig(cfg)
	}
	switch cmd {
	case "add":
		return runAdd(ctx, cfg, out, errw, rest)
	case "list":
		return runList(cfg, out, errw, rest)
	case "status":
		return runStatus(cfg, out, errw, rest)
	case "cancel":
		return runCancel(ctx, cfg, out, errw, rest)
	case "resume":
		return runResume(cfg, out, errw, rest)
	case "prune":
		return runPrune(cfg, out, errw, rest)
	case "remove":
		return runRemove(cfg, out, errw, rest)
	case "logs":
		return runLogs(cfg, out, errw, rest)
	case "runs":
		return runRuns(cfg, out, errw, rest)
	case "info":
		return runInfo(cfg, out, errw, rest)
	case "enable":
		return runEnable(cfg, out, errw, rest)
	case "disable":
		return runDisable(cfg, out, errw, rest)
	case "run":
		return runRun(ctx, cfg, out, errw, rest)
	case "tick-all":
		return runTickAll(ctx, cfg, out, errw, rest)
	case "completion":
		return runCompletion(cfg, out, errw, rest)
	case "__complete":
		return runComplete(cfg, out, errw, rest)
	case "contract":
		return runContract(out, errw, rest)
	case "config":
		return runConfig(cfg, out, errw, rest)
	case "stop":
		return runStop(cfg, out, errw, rest)
	case "terminate":
		return runTerminate(cfg, out, errw, rest)
	}
	// Unreachable: every subcommands[] entry is handled above.
	fmt.Fprintf(errw, "away: unknown subcommand %q\n", cmd)
	return ExitUsage
}

// openStore returns the store rooted at the configured state directory.
func openStore(cfg Config) (*store.Store, error) {
	dir, err := stateDir(cfg)
	if err != nil {
		return nil, err
	}
	return &store.Store{Dir: dir, Logger: fileLogger(dir), Alive: cfg.Alive}, nil
}

// stateDir resolves the state directory (spec section 10:
// %LOCALAPPDATA%\away; portable fallback per D30 on other systems).
func stateDir(cfg Config) (string, error) {
	if cfg.StateDir != "" {
		return cfg.StateDir, nil
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "away"), nil
	}
	if runtime.GOOS != "windows" {
		// No LOCALAPPDATA off Windows: XDG_STATE_HOME or ~/.local/state.
		base := os.Getenv("XDG_STATE_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("cli: cannot locate a state directory: %w", err)
			}
			base = filepath.Join(home, ".local", "state")
		}
		return filepath.Join(base, "away"), nil
	}
	return "", fmt.Errorf("cli: LOCALAPPDATA is not set; cannot locate the state directory")
}

// fileLogger is the rotating away.log appender (internal/log, D13): wave D
// replaced the original single-file seam with the rotating implementation.
func fileLogger(dir string) job.Logger {
	return log.New(dir)
}
