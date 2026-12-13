// Per-command help and version output for the away CLI (owner request,
// 2026-12-12); the stacked main help is in help.go. -V and --version
// print the version line and exit 0.
package cli

import (
	"fmt"
	"io"
	"strings"
)

// VersionFallback is the version used when the binary was built without
// the Makefile's -ldflags injection (plain `go build`); cmd/away passes
// its injected value through Config.Version.
const VersionFallback = "v1.0.0-dev"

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
(exit 1). A job that ran without a log shows that run's outcome, and
names the scheduled task's away when it is not this one.

  --prune --keep N   keep the N newest log files of every job (removed
                     jobs included) and delete the rest; prints one
                     line per job that lost files. --keep 0 deletes
                     all. Pruning a running job's log loses that log,
                     never the run. Usage errors exit 2 and touch
                     nothing.
`,
	"config": `away config
away config get tools.sh
away config set tools.sh <path>
away config set tools.sh +<path>

Manages the tool search lists in <state dir>/config.json (schema 1):
one list per tool — tools.sh, tools.make, tools.pwsh,
tools.powershell, tools.cmd. Entries are executable paths or
directories, stored verbatim (%VAR% expands at lookup time). Search
order per tool: this config list, then PATH, then the built-in known
locations; first existing executable wins.

Bare away config writes the file seeded with the built-in defaults
when it is missing, then prints the effective config JSON. get prints
one tool's effective list. set replaces the list with one path; a
+path value appends. Output is exactly what was stored. Unknown keys
and malformed invocations exit 2. A corrupt config file exits 1 here
and is never reset; every other command then falls back to PATH +
built-ins and logs config_unusable once.
`,
	"completion": `away completion [bash|zsh|pwsh] [-i] [-y]

Prints completion code for the detected shell; the argument overrides
detection. Profiles are never edited.

  -i   install into ~/.profile.d/, asking first
  -y   assume yes (only together with -i)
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
