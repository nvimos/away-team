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
// an entry print the full help of the section that lists them.
var commandHelp = map[string]string{
	"info": `away info

One-screen overview, read-only, three sections:
  runs per job   the 3 newest runs of each job
  runner         scheduled task state, trigger (idle or schedule), interval
  recent runs    the 3 newest runs across all jobs, newest at bottom
Columns: exit  id  start  age  dir  target  vars, as away runs; recent runs
adds bytes (log size: bytes below 1024 KiB, else whole KiB with k) and path.
An empty section prints -. A nonzero task last result is explained when the
code is in away's code table (e.g. 0x80070002: file not found).
Colours follow away logs -l; none on a non-TTY or with NO_COLOR.
`,
	"ps": `away ps [-k]

The running jobs and the processes each run started, oldest run first:
  id  dir  target  pid  ppid  process
A process is indented under its parent; the first one is the away process
that runs the job. Nothing running: no output, exit 0. away ps itself and
the processes it was started from are never listed.
  -k   print only kill commands, one per process and line:
       taskkill /T /F /PID <pid> on Windows, kill <pid> elsewhere.
       away runs none of them; away stop <id> ends a run gracefully.
On Linux and macOS only the run process is shown, not its children.
`,
	"runs": `away runs [.]

Lists the runs away has executed, one line per retained run log,
oldest first (newest at the bottom):
  <id>  <YYYY-MM-DD-HHMM UTC start>  <exit>  <dir-basename>  <target>
<exit> is the footer's exit code, or - when the log has no footer (still
running, or its supervisor died). Removed jobs print - for dir-basename
and target. id, timestamp and dir-basename take the job folder's colour;
no colour on a non-TTY or with NO_COLOR.

"." lists only the runs of jobs registered to the current folder (exact
folder, no subfolders). No runs: "no runs found", exit 0.
`,
	"logs": `away logs <id>          [-N] [-v] [-r]
away logs .             [-N] [-v] [-r]
away logs -l [<id>|.]        [-v] [-r]
away logs --prune --keep N

Every run of a job writes one log file under <state dir>/logs/<job id>/
(the UTC start of the run), holding make's combined output, capped at
8 MiB with the last 64 KiB kept after the cut. ` + "`away logs <id>`" + `
prints the newest log file by name order (not necessarily the file
recorded in the job's last_run_log): a run without a footer is still
in progress, or its supervisor died; with no log files at all and no
index, a pruned or missing recorded file says so (exit 0); anything
else unreadable is an error (exit 1). A job that ran without a log
shows that run's outcome, and names the scheduled task's away when
it is not this one.

"." as the id means the store job(s) defined in the current folder
(exactly this folder, no subfolders; only the literal "." counts).
With exactly one such job, the log forms are exactly "away logs <id>"
(including -N). With several, "away logs ." prints the grouped
listing for those jobs (the same stdout as "away list --logs .")
plus a hint on stderr naming how many jobs the folder holds, and
"-N" is a usage error (exit 2): name one job instead. With -v,
several folder jobs stream every matched log instead of listing.
With none it prints "no jobs in this folder" (exit 0).

  -N                 show the Nth log back from the newest (-1 is
                     the one before it, -200 works as one number);
                     -0 or no index is the newest, and an offset
                     past the oldest clamps to the oldest. When an
                     index is given, the effective index used is
                     printed to stderr after the log as
                     "away logs: showing -<k>" ("showing 0" for the
                     newest). Selection is by recency order, not
                     by last_run_log. A -N before the id, several
                     -N, or -N with -l/-v/-r is a usage error
                     (exit 2).
  -l, --list         list the retained log files, oldest start first
                     across all jobs (newest last), one
                     line per file as "<id>  <timestamp>  <age>  <bytes>
                     <dir-basename>  <target>  <path>", with the log
                     path last (home shown as ~). The timestamp is the
                     UTC start stamp shown as YYYY-MM-DD-HHMM (e.g.
                     2026-12-14-2351), never the raw filename;
                     same-minute files keep their own lines in raw
                     recency order. Removed jobs show "-" for
                     dir-basename and target. Only the id is coloured
                     by the job's directory colour. With an id, that
                     job's files only; with ".", the listing of the
                     current folder's jobs, exactly as
                     "away list --logs ." (jobs without files are
                     omitted, no hint line); without one, every job
                     directory with logs under logs/ (removed jobs
                     included; directories without logs are omitted).
                     A known job with no files says so (exit 0); an
                     unknown id is an error (exit 1). -l with
                     --prune/--keep is a usage error (exit 2).
  -v, --verbose      stream the contents of every matched retained
                     log (all of a job's logs, or all filtered jobs')
                     in the existing raw log format, oldest first with
                     the newest at the bottom; -r reverses the stream
                     to newest first. Works with and without -l: with
                     -l the matched listing selection applies;
                     without -l, "away logs <id> -v" and "away logs
                     . -v" stream the job's (or folder jobs') logs.
                     -v cannot be combined with -N or --prune (exit 2).
  -r, --reverse      reverse the order: newest first for -v streams,
                     and the reverse of the whole line order for -l
                     listings. Requires -l or -v; cannot be combined
                     with -N or --prune (exit 2).
  --prune --keep N   keep the N newest log files of every job (removed
                     jobs included) and delete the rest; prints one
                     line per job that lost files. --keep 0 deletes
                     all. Pruning a running job's log loses that log,
                     never the run. An id or "." with --prune is a
                     usage error. Usage errors exit 2 and touch
                     nothing.
`,
	"tail": `away tail
away tail <id>
away tail .

Follows the latest run log, like tail -f: prints the log path (home as ~)
on stderr first, then streams the content to stdout. Without an argument it
picks the newest retained run log across all jobs (removed jobs included);
<id> picks that job's newest log (exact id or unique prefix); "." picks the
newest log of the single job registered to the current folder and is a
usage error (exit 2) listing the ids when that folder has several jobs.
Stops when the run's footer is written (exit 0) or on Ctrl-C (exit 130).
Unknown id, no job in the folder, or no log found: message on stderr,
exit 1.
`,
	"config": `away config
away config --list|-l
away config get <key>
away config <key> [get]
away config set <key> <value>
away config <key> <value> set

Manages <state dir>/config.toml (schema 1): one tool search list per
tool (tools.sh, tools.make, tools.pwsh, tools.powershell, tools.cmd)
and the behaviour knobs (idle.idle_only, idle.hang_around,
task.restart_every_minutes). Entries are executable paths or
directories, stored verbatim (%VAR% expands at lookup time). Search
order per tool: this config list, then PATH, then the built-in
known locations; first existing executable wins.

Accepted keys and defaults:
  tools.sh, tools.make, tools.pwsh, tools.powershell, tools.cmd
      executable paths or directories; default: built-in locations
  idle.idle_only             true or false; default true
  idle.hang_around           true or false; default false
  task.restart_every_minutes  positive integer; default 15

Commands:
  away config --list, -l       list every accepted key and its effective value
  away config (bare)           dump the effective config as TOML (writes the
                               seeded defaults when the file is missing)
  away config get <key>        print one effective value
  away config <key>            same as get <key>
  away config <key> get        same as get <key>
  away config set <key> <value>
  away config <key> <value> set  same as set <key> <value>
      tools.<tool> <path>    replace the list with one path
      tools.<tool> +<path>   append a path
      idle.idle_only         true or false
      idle.hang_around       true or false
      task.restart_every_minutes  positive integer

Exit codes: 0 success; 1 unusable or corrupt config file (never reset);
            2 usage error (unknown key or malformed invocation).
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
	"stop": `away stop <id>|.

"." stops every job registered to the current folder (exact folder);
exit 1 when no job is registered there.

Signals only the away process running that job — the tick
supervisor while it runs the job, or that job's background/--wait
run — and nothing else. The job id is required (no id is a usage
error, exit 2). Prints "signaled: N" on stderr. The aborted run
stays active (scheduled again), its run log ends with
"aborted: <cause>", and the process exits 143. Use terminate to
stop everything; use cancel to take a job off the schedule.
`,
	"terminate": `away terminate

Signals every other live away process for this state directory
(background run, --wait run, tick supervisor) and prints
"signaled: N" on stderr, exiting 0 even when N is 0. It never
signals itself or its ancestors, force-kills nothing, changes no
job, and does not disable the scheduled task — a later tick can
start a new supervisor. Taking an id is a usage error (exit 2);
use stop <id> for one job. Each process still alive after the
30-second wait gets a "still running: <pid>" line on stderr.
`,
	"targets": `away targets

Lists the make targets away add accepts in the current folder, one per
line in sorted order. Rules from included makefiles (include, -include,
sinclude) are included; pattern rules, dot targets, variables and
non-rule lines are not. No Makefile in the folder is an error (exit 1).
`,
	"reschedule": `away reschedule <id> --vars '<k=v ...>'

Replaces the stored make variables of one job (exact id or unique prefix).
--vars takes one quoted, space-separated list of VAR=value pairs; the
whole list replaces the old variables, and an empty value clears them.
Same variable rules as away add (DRY is never stored). Bad variable
syntax, a missing or repeated --vars, or extra arguments is a usage error
(exit 2) and leaves the job unchanged. Unknown or ambiguous id exits 1.
Prints "rescheduled <id>".
`,
	"remove": `away remove [--id <id>] [--rejected] [--failed] [--cancelled] [--stalled] [--active|--running|--scheduled|--all]
away remove .

Removes tasks from the list by id, state, or current folder; without
a selector nothing is removed (a plain summary is printed). --help is
a general flag: every command accepts it.

  .             removes every job tied to the current folder (exact
                folder, no subfolders); cannot be combined with
                other selection flags.
  --id <id>     removes the job with that id (exact id or unique
                prefix); --id may repeat and cannot be combined with
                state flags.
  --running     removes active jobs with a run marker whose PID is
                dead (stale markers after a crash); a marker with a
                live PID is refused - cancel the run first.
  --scheduled   removes active jobs without a marker.
  --active      means both of the above.
  --rejected / --failed / --cancelled / --stalled / --all
                remove tasks in those states; --all covers every
                state.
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
