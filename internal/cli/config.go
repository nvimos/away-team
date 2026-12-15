// away config (TASK-333, openspec away-config): dump and manage the
// behaviour knobs and tier-1 tool search lists in <state dir>/config.toml.
// No-arg dumps the effective config (writing the seeded defaults first
// when the file is missing) and prints it as TOML; get prints one key's
// effective value; set stores a tool list (replacing, or appending with a
// +path value) or one of the behaviour keys (idle.idle_only,
// idle.hang_around, task.restart_every_minutes). Unknown keys and
// malformed invocations are usage errors (exit 2); an unusable config
// file is exit 1 here and is never reset.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"away/internal/args"
	awayconfig "away/internal/config"
	"away/internal/job"
	"away/internal/log"
)

var configUsage = stackUsage(
	usageForm{head: "away config"},
	usageForm{head: "away config --list|-l"},
	usageForm{head: "away config get <key>"},
	usageForm{head: "away config <key> [get]"},
	usageForm{head: "away config set <key> <value>"},
	usageForm{head: "away config <key> <value> set"},
)

// Behavior key spellings, separate from the per-tool list keys.
const (
	keyIdleOnly     = "idle.idle_only"
	keyHangAround   = "idle.hang_around"
	keyRestartEvery = "task.restart_every_minutes"
)

// configKeys are the accepted key spellings: every tools.<name> list key
// plus the behaviour keys.
var configKeys = func() []string {
	keys := make([]string, 0, len(awayconfig.Tools)+3)
	for _, t := range awayconfig.Tools {
		keys = append(keys, "tools."+t)
	}
	keys = append(keys, keyIdleOnly, keyHangAround, keyRestartEvery)
	return keys
}()

func configKeyTool(key string) (string, bool) {
	if !strings.HasPrefix(key, "tools.") {
		return "", false
	}
	tool := strings.TrimPrefix(key, "tools.")
	for _, t := range awayconfig.Tools {
		if tool == t {
			return tool, true
		}
	}
	return "", false
}

// loadToolConfig loads the tier-1 resolution lists for one invocation.
// A corrupt file falls back to no tier 1 and logs config_unusable once
// per process (away.log); unrelated commands never fail on it.
func loadToolConfig(cfg Config) map[string][]string {
	dir, err := stateDir(cfg)
	if err != nil {
		return nil
	}
	return awayconfig.Resolution(dir, func(err error) {
		log.New(dir).Log("config_unusable", "", job.KV{Key: "reason", Value: err.Error()})
	})
}

func truthy(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

func runConfig(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("config", withHelp(args.Spec{
		Shorts:    map[byte]args.Arity{'l': args.NoArg},
		ShortLong: map[byte]string{'l': "list"},
		Longs:     map[string]args.Arity{"list": args.NoArg},
	}), argv, configUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printCommandHelp(out, "config")
		return ExitOK
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	usageErr := func() int {
		printUsage(errw, configUsage)
		fmt.Fprintf(errw, "keys: %s\n", strings.Join(configKeys, ", "))
		return ExitUsage
	}
	listMode := res.Bool("list")
	if listMode && len(res.Args) > 0 {
		return usageErr()
	}
	if listMode {
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
		}
		eff := f.Effective(nil)
		for _, t := range awayconfig.Tools {
			b, _ := json.Marshal(eff.ToolList(t))
			fmt.Fprintf(out, "tools.%s = %s\n", t, string(b))
		}
		fmt.Fprintf(out, "%s = %v\n", keyIdleOnly, truthy(eff.Idle.IdleOnly, true))
		fmt.Fprintf(out, "%s = %v\n", keyHangAround, truthy(eff.Idle.HangAround, false))
		fmt.Fprintf(out, "%s = %d\n", keyRestartEvery, eff.Task.RestartEveryMinutes)
		return ExitOK
	}
	if len(res.Args) == 0 {
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
			if err := awayconfig.Write(dir, f); err != nil {
				fmt.Fprintf(errw, "away config: %v\n", err)
				return ExitRejected
			}
		}
		b, err := f.Effective(nil).Marshal()
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		fmt.Fprint(out, string(b))
		return ExitOK
	}
	// Verb order (TASK-352): `get <key>` and `<key> [get]` are the same
	// get; `set <key> <value>` and `<key> <value> set` are the same set.
	// Anything else is a usage error.
	verb, key, value := "", "", ""
	args := res.Args
	switch {
	case args[0] == "get":
		if len(args) != 2 {
			return usageErr()
		}
		verb, key = "get", args[1]
	case args[0] == "set":
		if len(args) != 3 {
			return usageErr()
		}
		verb, key, value = "set", args[1], args[2]
	default:
		key = args[0]
		switch len(args) {
		case 1:
			verb = "get"
		case 2:
			if args[1] != "get" {
				return usageErr()
			}
			verb = "get"
		case 3:
			if args[2] != "set" {
				return usageErr()
			}
			verb, value = "set", args[1]
		default:
			return usageErr()
		}
	}
	switch verb {
	case "get":
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
		}
		eff := f.Effective(nil)
		if tool, ok := configKeyTool(key); ok {
			printConfigList(out, eff.ToolList(tool))
			return ExitOK
		}
		switch key {
		case keyIdleOnly:
			fmt.Fprintln(out, truthy(eff.Idle.IdleOnly, true))
		case keyHangAround:
			fmt.Fprintln(out, truthy(eff.Idle.HangAround, false))
		case keyRestartEvery:
			fmt.Fprintln(out, eff.Task.RestartEveryMinutes)
		default:
			return usageErr()
		}
		return ExitOK
	case "set":
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
		}
		if tool, ok := configKeyTool(key); ok {
			if value == "+" {
				return usageErr()
			}
			appendMode := strings.HasPrefix(value, "+")
			path := strings.TrimPrefix(value, "+")
			if path == "" {
				return usageErr()
			}
			if appendMode {
				f.Tools[tool] = append(f.Tools[tool], path)
			} else {
				f.Tools[tool] = []string{path}
			}
			if err := awayconfig.Write(dir, f); err != nil {
				fmt.Fprintf(errw, "away config: %v\n", err)
				return ExitRejected
			}
			printConfigList(out, f.Tools[tool])
			return ExitOK
		}
		switch key {
		case keyIdleOnly, keyHangAround:
			var b bool
			switch value {
			case "true":
				b = true
			case "false":
				b = false
			default:
				return usageErr()
			}
			if key == keyIdleOnly {
				f.Idle.IdleOnly = &b
			} else {
				f.Idle.HangAround = &b
			}
			if err := awayconfig.Write(dir, f); err != nil {
				fmt.Fprintf(errw, "away config: %v\n", err)
				return ExitRejected
			}
			fmt.Fprintln(out, b)
			return ExitOK
		case keyRestartEvery:
			n, perr := strconv.Atoi(value)
			if perr != nil || n <= 0 {
				return usageErr()
			}
			f.Task.RestartEveryMinutes = n
			if err := awayconfig.Write(dir, f); err != nil {
				fmt.Fprintf(errw, "away config: %v\n", err)
				return ExitRejected
			}
			fmt.Fprintln(out, n)
			return ExitOK
		default:
			return usageErr()
		}
	}
	return usageErr()
}

func printConfigList(out io.Writer, list []string) {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list)
	fmt.Fprintln(out, string(b))
}
