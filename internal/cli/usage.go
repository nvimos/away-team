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
  away cancel <id> | <dir> <target> | -i [-t <duration>]
  away remove [--rejected] [--cancelled] [--active | --running | --scheduled | --all]
      --running removes active jobs with a run marker whose PID is
      dead (stale markers after a crash); a marker with a live PID is
      refused — cancel the run first. --scheduled removes active jobs
      without a marker; --active means both.
  away stop

Task Scheduler:
  away enable
  away disable
  away tick-all

Shell completion:
  away completion [bash|zsh|pwsh] [-i] [-y]
      prints completion code for the detected shell (the argument
      overrides detection); -i installs into ~/.profile.d/ (asking
      first, -y assumes yes); profiles are never edited.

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
