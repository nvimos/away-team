// Package cli implements the Away Team command-line surface
// (away-spec.md section 3): subcommand routing, admission (add), list,
// status, cancel (interactive and direct), resume, prune and logs.
//
// Routing (spec section 3): the first argument is a subcommand only when it
// is one of the known names; otherwise the whole invocation is treated as
// `away add`. Exit codes: 0 success, 1 rejected/failed/no match, 2 usage
// error, 3 timeout (including the interactive prompt and probe timeouts),
// 130 interrupted.
//
// Deferred seams (waves D/E, not built here): tick-all internals, enable,
// disable, stop (they need the scheduler and the supervisor). Their routing
// entries exist so the surface matches the spec; invoking one prints a
// clear "not implemented yet" line and exits 2. status prints TODO seams
// for the task/battery/sleep sections instead of fake data.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"away/internal/job"
	"away/internal/store"
)

// Exit codes (away-spec.md section 3).
const (
	ExitOK       = 0
	ExitRejected = 1 // rejected / failed / no match
	ExitUsage    = 2 // usage error, or a not-yet-implemented subcommand
	ExitTimeout  = 3 // timeout: probe cap, interactive prompt timeout
	ExitSignal   = 130
)

// subcommands is the exact routing set from spec section 3.
var subcommands = map[string]bool{
	"add": true, "list": true, "status": true, "enable": true,
	"disable": true, "cancel": true, "resume": true, "prune": true,
	"stop": true, "logs": true, "tick-all": true,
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
		fmt.Fprintln(errw, "usage: away <target> [VAR=value ...] | away <subcommand> (see away-spec.md section 3)")
		return ExitUsage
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
	case "logs":
		return runLogs(cfg, out, errw, rest)
	case "enable", "disable", "stop", "tick-all":
		// Wave D/E seam: routing exists; the implementation does not.
		fmt.Fprintf(errw, "away %s: not implemented yet (scheduled for a later wave)\n", cmd)
		return ExitUsage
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
	return &store.Store{Dir: dir, Logger: fileLogger(dir)}, nil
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

// fileLogger is the minimal job.Logger for this wave: one line per event to
// <state dir>/away.log. Rotation is owned by wave D (internal/log) — this
// seam is replaced there, never extended here.
type fileLogger string

func (dir fileLogger) Log(event, id string, kv ...job.KV) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", nowUTC().Format("2006-01-02T15:04:05.000Z"), event)
	if id != "" {
		fmt.Fprintf(&b, " id=%s", id)
	}
	for _, pair := range kv {
		fmt.Fprintf(&b, " %s=%s", pair.Key, pair.Value)
	}
	b.WriteByte('\n')
	f, err := os.OpenFile(filepath.Join(string(dir), "away.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return // best effort logging; never fail a command for it
	}
	defer f.Close()
	_, _ = f.WriteString(b.String())
}
