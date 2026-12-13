// Usage text, help and version output for the away CLI (owner request,
// 2026-12-12): -h, --help and the `help` subcommand all print the same
// help and exit 0; -V and --version print the version line and exit 0.
package cli

import (
	"fmt"
	"io"
)

// VersionFallback is the version used when the binary was built without
// the Makefile's -ldflags injection (plain `go build`); cmd/away passes
// its injected value through Config.Version.
const VersionFallback = "v1.0.0-dev"

const helpText = `away — run make targets while the machine is idle (away-spec.md section 3)

Usage:
  away <target> [VAR=value ...]   same as: away add <target> [VAR=value ...]
  away <subcommand> [flags and arguments]

Scheduling jobs:
  away add [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...]
  away resume <id>
  away prune [--older-than <duration>] [--dry-run]

Checking state:
  away list [-v|--verbose] [running|scheduled|active|done|rejected|cancelled|failed|stalled|blocked] [--json]
      running = active and currently executing (run marker set);
      scheduled = active, waiting for the next idle window; the
      'active' filter shows both groups. -v appends a stats block.
  away status
  away logs <id>

Controlling runs:
  away run <id>                   run a job now (no idle or battery gate)
  away cancel <id> | <dir> <target> | -i [-t <duration>]
  away remove [--rejected] [--cancelled] [--active | --running | --scheduled | --all]   (details: away remove --help)
  away stop

Task Scheduler:            General:                    Options:
  away enable                away -h | --help | help     -h, --help, help   this help text (exit 0)
  away disable               away -V | --version         -V, --version      print "away <version>" and exit 0
  away tick-all

Exit codes: 0 success, 1 rejected/failed/no match, 2 usage error,
3 timeout (probe, interactive prompt), 130 interrupted (Ctrl-C).
`

// printHelp writes the full help text.
func printHelp(w io.Writer) {
	fmt.Fprint(w, helpText)
}

// printVersion writes the `away <version>` line.
func printVersion(w io.Writer, version string) {
	if version == "" {
		version = VersionFallback
	}
	fmt.Fprintf(w, "away %s\n", version)
}

// commandHelp holds the per-command detailed help shown by
// `away <command> --help` (owner request, 2026-12-13). Commands without
// an entry answer "no more help for <command>".
var commandHelp = map[string]string{
	"remove": `away remove [--rejected] [--cancelled] [--active | --running | --scheduled | --all]

Removes tasks from the list by state; without flags nothing is
removed (a plain summary is printed). --help is a general flag:
every command accepts it.

  --running     removes active jobs with a run marker whose PID is
                dead (stale markers after a crash); a marker with a
                live PID is refused — cancel the run first.
  --scheduled   removes active jobs without a marker.
  --active      means both of the above.
  --rejected / --cancelled / --all
                remove tasks in those terminal states; --all covers
                every state.
`,
}
