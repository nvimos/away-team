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
  away <target> [VAR=value ...]      same as: away add <target> [VAR=value ...]
  away add [--ui] [--max-run <duration>] <target> [VAR=value ...]
  away list [active|done|rejected|cancelled|failed|stalled|blocked] [--json]
  away status
  away enable
  away disable
  away cancel <id> | <dir> <target> | -i [-t <duration>]
  away resume <id>
  away prune [--older-than <duration>] [--dry-run]
  away stop
  away logs <id>
  away tick-all
  away -h | --help | help
  away -V | --version

Options:
  -h, --help, help   this help text (exit 0)
  -V, --version      print "away <version>" and exit 0

Forms:
  Short options bundle: -ab == -a -b. A value-taking short takes the
  rest of its bundle (-t5s) or, when it ends the bundle, the next
  argument (-t 5s). Long options take --name value or --name=value.
  Every boolean long option --name also accepts --no-name (long-only,
  e.g. --no-json). -- ends option parsing: everything after it is
  positional, so flags and VAR=value arguments can be passed through
  verbatim. VAR=value arguments are stored exactly as written.
  Unknown options are usage errors (exit 2).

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
