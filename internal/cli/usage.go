// Usage text, help and version output for the away CLI (owner request,
// 2026-12-12): -h, --help and the `help` subcommand all print the same
// help and exit 0; -V and --version print the version line and exit 0.
package cli

import (
	"fmt"
	"io"
	"strings"

	"away/internal/args"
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
  away list [-v|--verbose] [.] [running|scheduled|active|done|rejected|cancelled|failed|stalled|blocked] [--json]
      . = only the jobs of the current folder. The home folder shows as ~.
      running = active and currently executing (run marker set);
      scheduled = active, waiting for the next idle window; the
      'active' filter shows both groups. -v appends a stats block.
  away status
  away logs <id>                  show the last run's log (away logs --help)

Controlling runs:
  away run <id>                   run a job now (no idle or battery gate)
  away cancel <id> | <dir> <target> | -i [-t <duration>]
  away remove [--rejected] [--cancelled] [--active | --running | --scheduled | --all]   (details: away remove --help)
  away stop

Task Scheduler:            General:                    Options:
  away enable                away -h | --help | help     -h, --help, help   this help text (exit 0)
  away disable               away -V | --version         -V, --version      print "away <version>" and exit 0
  away tick-all

Shell completion:
  away completion [bash|zsh|pwsh] [-i] [-y]
      prints completion code for the detected shell (the argument
      overrides detection); -i installs into ~/.profile.d/ (asking
      first, -y assumes yes); profiles are never edited.

Resume contract:
  away contract
      prints the away-resume/away-remaining template (Makefile,
      away-prompt.md, away-tasks.md) to copy into the project;
      writes no files.

General:
  away -h | --help | help
  away -V | --version

Options:
  -h, --help, help   this help text (exit 0)
  -V, --version      print "away <version>" and exit 0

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
	"logs": `away logs <id>
away logs --prune --keep N

Every run of a job writes one log file under <state dir>/logs/<job id>/
(the UTC start of the run), holding make's combined output, capped at
8 MiB with the last 64 KiB kept after the cut. ` + "`away logs <id>`" + `
prints the file recorded in the job's last_run_log: a run without a
footer is still in progress, or its supervisor died; a pruned or
missing file says so (exit 0); anything else unreadable is an error
(exit 1).

  --prune --keep N   keep the N newest log files of every job (removed
                     jobs included) and delete the rest; prints one
                     line per job that lost files. --keep 0 deletes
                     all. Pruning a running job's log loses that log,
                     never the run. Usage errors exit 2 and touch
                     nothing.
`,
	"contract": `away contract

Prints the resume-contract template to stdout in three labelled parts
(Makefile, away-prompt.md, away-tasks.md); copy the parts into the
project, write your tasks as checkboxes, then schedule with
"away add away-resume agent=<agent>". Writes no files.
`,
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

// versionSynonym matches a command-position argument against the global
// help/version synonyms, ignoring leading dashes and case (rule 7 of
// the prefix proposal): a case-insensitive prefix of either synonym
// resolves; "" when nothing matches, else "help" or "version".
func versionSynonym(arg string) string {
	switch norm := strings.ToLower(strings.TrimLeft(arg, "-")); {
	case norm == "":
		return ""
	case strings.HasPrefix("help", norm):
		return "help"
	case strings.HasPrefix("version", norm):
		return "version"
	}
	return ""
}

// runHelpCommand implements `away help [prefix]`: no argument prints the
// main help; an argument resolves per the command prefix rules and
// prints that command's detailed help ("no more help" when the command
// has none). Ambiguous prefixes refuse with candidates, exit 2.
func runHelpCommand(cfg Config, out, errw io.Writer) int {
	rest := cfg.Args[1:]
	if len(rest) == 0 {
		printHelp(out)
		return ExitOK
	}
	resolved, cands, ok := args.ResolveCommand(rest[0], subcommandOrder)
	if !ok && len(cands) > 1 {
		fmt.Fprintf(errw, "away: ambiguous command %q, could be: %s\n",
			rest[0], strings.Join(cands, ", "))
		return ExitUsage
	}
	if !ok {
		fmt.Fprintf(out, "no more help for %q (see away -h for the general help)\n", rest[0])
		return ExitOK
	}
	if resolved == "help" {
		printHelp(out)
		return ExitOK
	}
	if txt, ok := commandHelp[resolved]; ok {
		fmt.Fprint(out, txt)
	} else {
		fmt.Fprintf(out, "no more help for %q (see away -h for the general help)\n", resolved)
	}
	return ExitOK
}
