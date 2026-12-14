// away config (TASK-333, openspec away-config): dump and manage the
// tier-1 tool search lists in <state dir>/config.json. No-arg dumps the
// effective config (writing the seeded defaults first when the file is
// missing) and prints it; get prints one tool's effective list; set
// replaces a list, or appends with a +path value. Unknown keys and
// malformed invocations are usage errors (exit 2); an unusable config
// file is exit 1 here and is never reset.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"away/internal/args"
	awayconfig "away/internal/config"
	"away/internal/job"
	"away/internal/log"
)

const configUsage = "away config [get <key> | set <key> <path> | set <key> +<path>]"

// configKeys are the accepted key spellings, tools.<name> for each tool.
var configKeys = func() []string {
	keys := make([]string, 0, len(awayconfig.Tools))
	for _, t := range awayconfig.Tools {
		keys = append(keys, "tools."+t)
	}
	return keys
}()

func configKeyTool(key string) (string, bool) {
	for _, t := range awayconfig.Tools {
		if key == "tools."+t {
			return t, true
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

func runConfig(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("config", withHelp(args.Spec{}), argv, configUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	dir, err := stateDir(cfg)
	if err != nil {
		fmt.Fprintln(errw, err)
		return ExitRejected
	}
	usageErr := func() int {
		fmt.Fprintf(errw, "usage: %s (keys: %s)\n", configUsage, strings.Join(configKeys, ", "))
		return ExitUsage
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
	switch res.Args[0] {
	case "get":
		if len(res.Args) != 2 {
			return usageErr()
		}
		tool, ok := configKeyTool(res.Args[1])
		if !ok {
			return usageErr()
		}
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
		}
		printConfigList(out, f.Effective(nil).ToolList(tool))
		return ExitOK
	case "set":
		if len(res.Args) != 3 {
			return usageErr()
		}
		tool, ok := configKeyTool(res.Args[1])
		if !ok {
			return usageErr()
		}
		value := res.Args[2]
		appendMode := strings.HasPrefix(value, "+")
		path := strings.TrimPrefix(value, "+")
		if path == "" {
			return usageErr()
		}
		f, err := awayconfig.Load(dir)
		if err != nil {
			fmt.Fprintf(errw, "away config: %v\n", err)
			return ExitRejected
		}
		if f == nil {
			f = awayconfig.Defaults(nil)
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
	return usageErr()
}

func printConfigList(out io.Writer, list []string) {
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list)
	fmt.Fprintln(out, string(b))
}
