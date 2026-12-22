// The stacked help (owner, 2026-12-13, D53). Help is asked for in levels:
// every h, every -v and the word `help` count as one.
//
//	away -h              level 1: just enough to get started
//	away -hh             level 2: every section but completion, all commands
//	away -hhh            level 3: every section, with notes and exit codes
//	away schedule -h     that section at level 2: its commands and notes
//	away schedule -hh    that section at level 3: the full documentation
//
// Naming a section is one level deeper than the main help, so
// `away help schedule -h` equals `away schedule -hh`.
package cli

import (
	"fmt"
	"io"
	"strings"

	"away/internal/args"
)

const (
	helpBasic = 1
	helpMore  = 2
	helpFull  = 3
)

// helpSection is one section of the help, documented in three levels.
type helpSection struct {
	name  string // what the user types: away <name> -h
	title string
	from  int    // the main help level at which the section appears
	basic string // level 1: the essential commands (sections with from == 1)
	cmds  string // level 2: every command, one line each
	notes string // level 2 of the section, level 3 of the main help
	full  string // level 3 of the section
	// detailed names the commands whose commandHelp completes level 3.
	detailed []string
}

const helpIntro = `away — run make targets while the machine is idle
Usage:
  away                            overview (same as: away info)
  away <subcommand> [flags and arguments]
`

const helpBasicPointer = `
Stack the h for more help: -hh, -hhh. One section: away schedule -h
(or state, control), then -hh. One command: away <command> -h
`

const helpExitCodes = `
Exit codes: 0 success, 1 rejected/failed/no match, 2 usage error,
3 timeout (probe, interactive prompt), 130 interrupted (Ctrl-C),
143 aborted (away terminate / away stop).
`

// helpSections is the print order. Section names must not be prefixes
// that the subcommands claim, except where a section is one command
// (completion, contract): there the command's own help answers.
var helpSections = []helpSection{
	{
		name: "schedule", title: "Scheduling jobs", from: helpBasic,
		basic: `  away add <target> [VAR=value ...]   run it when the machine is idle
  away targets                        list make targets this folder can add
`,
		cmds: `  away add <target> [VAR=value ...]     schedule a make target in this folder
               --timeout <N(h|m|s)>   per-run cap (default 45m; 0 = no cap)
  away targets                          list make targets this folder can add
               --checker <target>     fallback target that prints the status line
               --ui                   UI job; also enables the input hook while it runs
  away resume <id>|.                  make a stopped job active again
  away reschedule <id> --vars '<k=v ...>'
                                      replace the job's variables
  away prune [--older-than <d>]       forget old finished jobs
               --older-than <duration>  age since finished (default 30d)
               --dry-run                show what would be removed
`,
		notes: ``,
		full: `
  add      flags may go before or after the target. Prints the job id. The same
           folder, target and variables are one job: adding it again
           revives it.
    --timeout  time cap of one run, default 45m; 0 = no cap
    --checker  target run after a run whose output has no status line
               (make <checker> <same vars>, 2m cap, output appended to the
               run log); with no line from either, the job stays scheduled
    --ui       mark the job as one that needs the desktop; also enables the
               input hook while the job runs
  targets  lists the schedulable make targets of the current folder,
           one per line, including rules from included makefiles
  resume   takes a job in any state back to active
  reschedule  replaces the job's make variables; --vars is required
           ('VAR=value ...' in one quoted argument, '' clears them);
           a bad value is a usage error and changes nothing
  prune    removes finished jobs, active ones are never touched
    --older-than  age since the job finished, default 30 days
    --dry-run     show what would be removed

  Durations: s, m, h, d, w, mo, y; combined forms work (1h30m).
`,
	},
	{
		name: "state", title: "Checking state", from: helpBasic,
		basic: `  away list                           all jobs, grouped by state
  away jobs                           alias of list (same flags and output)
  away logs <id>|.                    the newest run log
  away tail [<id>|.]                  follow the latest run log
  away runs [.]                       recent runs, newest at bottom
`,
		cmds: `  away list [.] [<state>]            all jobs, grouped by state
  away jobs [.] [<state>]            alias of list (same flags and output)
               --id <id>              only that job (exact id or unique prefix)
               -v, --verbose          add a stats block to each job
               --json                 machine-readable, with full paths
               --logs                 list available run logs
               -t, --table            one aligned row per job
  away status                       job counts and scheduled task state
  away logs <id>|.                  newest run log (details: away logs --help)
  away logs -l [<id>|.]             list retained log files
  away tail [<id>|.]                follow the latest run log (details: away tail --help)
  away runs [.]                     recent runs with exit code (details: away runs --help)
  away info                         one-screen overview (details: away info --help)
  away ps                           running jobs and their processes (details: away ps --help)
               -k                     print kill commands instead
`,
		notes: `      . = only the jobs of the current folder. The home folder shows as ~.
      For logs, one folder job shows its log; several show the grouped
      listing.
      <state>: running, scheduled, active, done, rejected, cancelled,
      failed, stalled, blocked. 'active' shows running and scheduled.
`,
		full: `
  list / jobs  (jobs is an alias of list: same flags, output, exit codes)
    running    active and currently executing (run marker set)
    scheduled  active, waiting for the next idle window
    --id <id>  only that job (exact id or unique prefix)
    -v         adds a stats block to each job
    --json     machine-readable, with full paths
    --logs     list the available run logs instead of the jobs
    -t         table: state, id, dir, target, vars; one row per job
  status       job counts and the state of the scheduled task
  info         runs per job, runner, recent runs
  ps           the process tree of each running job; -k prints kill commands

`,
		detailed: []string{"logs", "tail", "runs", "info", "ps"},
	},
	{
		name: "control", title: "Controlling runs", from: helpBasic,
		basic: `  away run <id>                       run a job now
  away cancel <id>                    take a job off the schedule
  away stop <id>|.                    stop the run of one job
  away terminate                      stop every away process
`,
		cmds: `  away run <id>|.                   run a job now (no idle/battery gate); . = this folder's jobs
               --wait                 block until the run ends
  away cancel <id>                  take a job off the schedule
  away cancel <dir> <target>        cancel by folder and target
  away cancel -i [-t <duration>]    pick from a list; -t wait (default 3m)
  away remove [.]                 delete jobs by id, state, or folder (details: away remove --help)
               --id <id> --rejected --failed --cancelled --stalled --active --running --scheduled --all
  away stop <id>|.                stop the process running that job
  away terminate                  stop every other away process
`,
		notes: `      run works in the background; --wait blocks until the run ends.
      cancel keeps the job in the list, remove deletes it.
      stop and terminate ask gracefully; an aborted run stays
      scheduled and its log ends with the abort cause.
`,
		full: `
  run      one run at a time per folder; a busy folder refuses
  cancel
    -i     pick the jobs from a list
    -t     how long -i waits for an answer, default 3 minutes
  stop     needs a job id; signals only the process running that
           job (supervisor or background/--wait run)
  terminate  no id, ever: signals every other live away process
           and prints "signaled: N" on stderr; exits 0 even at 0

`,
		detailed: []string{"remove"},
	},
	{
		name: "task", title: "Task Scheduler", from: helpMore,
		cmds: `  away enable                     register and enable the scheduled task
  away disable                    disable the task and stop tick supervisors
  away tick-all                   process the queue (called by the task)
  away config --list, -l          list config keys and values
  away config get <key>           print one config value
  away config <key> [get]         same as get <key> (bare key prints it)
  away config set <key> <value>   set one config value
  away config <key> <value> set   same as set <key> <value>
`,
		notes: ``,
		full: `
  enable    the task starts at logon and every 15 minutes. Registering
            needs administrator rights, so Windows may ask. Wake-to-run
            is set the first time and kept as you left it after that;
            a disable stop request is cleared.
  disable   the task stays registered; a target already running is not
            interrupted (its supervisor records it, starts no further
            run and exits), an idle or hang-around supervisor exits at
            once, and manual away run is unaffected. enable turns it on
            again. status and info show the ticker while it is finishing.
  tick-all  works through the queue, then exits
  config    tool locations and idle/task knobs in <state dir>/config.toml;
            bare dumps the effective config, get/set manage its keys
`,
	},
	{
		name: "contract", title: "Resume contract", from: helpMore,
		cmds: `  away contract                   print the resume-contract template
`,
		notes:    ``,
		detailed: []string{"contract"},
	},
	{
		name: "completion", title: "Shell completion", from: helpFull,
		cmds: `  away completion [bash|zsh|pwsh]  print completion code
               -i                     install into ~/.profile.d/
               -y                     assume yes (only with -i)
`,
		notes:    ``,
		detailed: []string{"completion"},
	},
	{
		name: "options", title: "Options", from: helpMore,
		cmds: `  -h, --help, help   help; stack it for more: -hh, -hhh (or -h -v, -h -vv)
  -V, --version      print "away <version>"
`,
		notes: `      away <section> -h documents one section, -hh documents it fully.
      Sections: schedule, state, control, task, contract, completion, options.
`,
	},
}

// printHelp writes the bare-bones main help.
func printHelp(w io.Writer) {
	printHelpLevel(w, helpBasic)
}

// printHelpLevel writes the main help; levels above helpFull show helpFull.
func printHelpLevel(w io.Writer, level int) {
	fmt.Fprint(w, helpIntro)
	for _, s := range helpSections {
		if level < s.from {
			continue
		}
		fmt.Fprintf(w, "\n%s:\n", s.title)
		if level <= helpBasic {
			fmt.Fprint(w, s.basic)
			continue
		}
		fmt.Fprint(w, s.cmds)
		if level >= helpFull {
			fmt.Fprint(w, s.notes)
		}
	}
	if level <= helpBasic {
		fmt.Fprint(w, helpBasicPointer)
	}
	if level >= helpFull {
		fmt.Fprint(w, helpExitCodes)
	}
}

// printSection writes one section: its commands and notes, and from
// helpFull on its full documentation.
func printSection(w io.Writer, s helpSection, level int) {
	fmt.Fprintf(w, "%s:\n%s%s", s.title, s.cmds, s.notes)
	if level < helpFull {
		if s.full != "" || len(s.detailed) > 0 {
			fmt.Fprintf(w, "\nMore: away %s -hh\n", s.name)
		}
		return
	}
	fmt.Fprint(w, s.full)
	for i, c := range s.detailed {
		if i > 0 || s.full == "" {
			fmt.Fprintln(w)
		}
		fmt.Fprint(w, commandHelp[c])
	}
}

// findSection resolves a section name or a unique prefix of one.
func findSection(name string) (helpSection, bool) {
	names := make([]string, len(helpSections))
	for i, s := range helpSections {
		names[i] = s.name
	}
	resolved, _, ok := args.ResolveCommand(name, names)
	for _, s := range helpSections {
		if ok && s.name == resolved {
			return s, true
		}
	}
	return helpSection{}, false
}

// printCommandHelp writes a command's detailed help, or else the full
// help of the section that lists it (what `away <section> -hh` shows, at
// every help level). Only a command in no section gets the short line.
func printCommandHelp(w io.Writer, cmd string) {
	if txt, ok := commandHelp[cmd]; ok {
		fmt.Fprint(w, txt)
		return
	}
	for _, s := range helpSections {
		if strings.Contains(s.cmds, "  away "+cmd+" ") || strings.Contains(s.cmds, "  away "+cmd+"\n") {
			printSection(w, s, helpFull)
			return
		}
	}
	fmt.Fprintf(w, "no more help for %q (see away -h for the general help)\n", cmd)
}

// helpWeight counts the help and verbose flags in one argument: -hh is
// (2, 0), -hvv is (1, 2), --verbose is (0, 1). ok is false for anything
// that is not purely help and verbose flags. A long form may be a
// unique case-insensitive prefix of --help/--verbose (--hel counts in
// every position, not just at the top level); an ambiguous prefix
// (--ver, between --verbose and --version) counts as neither, and
// --version itself never counts.
func helpWeight(arg string) (h, v int, ok bool) {
	if strings.HasPrefix(arg, "--") {
		name := strings.ToLower(arg[2:])
		var matches []string
		for _, cand := range []string{"help", "verbose", "version"} {
			if cand == name {
				matches = []string{cand}
				break
			}
			if name != "" && strings.HasPrefix(cand, name) {
				matches = append(matches, cand)
			}
		}
		switch {
		case len(matches) != 1:
			return 0, 0, false
		case matches[0] == "help":
			return 1, 0, true
		case matches[0] == "verbose":
			return 0, 1, true
		default: // version
			return 0, 0, false
		}
	}
	if len(arg) < 2 || arg[0] != '-' {
		return 0, 0, false
	}
	for _, c := range arg[1:] {
		switch c {
		case 'h':
			h++
		case 'v':
			v++
		default:
			return 0, 0, false
		}
	}
	return h, v, true
}

// asksHelp reports whether any of argv (before a `--` terminator) is a
// help flag (-h, -hh, -hv, --help or a unique prefix of it). After `--`
// a -h is a positional, not a help request (GNU terminator).
func asksHelp(argv ...string) bool {
	for _, a := range argv {
		if a == "--" {
			break
		}
		if h, _, ok := helpWeight(a); ok && h > 0 {
			return true
		}
	}
	return false
}

// splitHelp separates the level (sum of all help and verbose flags, plus
// one per further `help` word) from the other arguments. `--` ends
// flag counting: everything after it is a name, verbatim.
func splitHelp(argv []string) (level int, names []string) {
	pastTerminator := false
	for _, a := range argv {
		switch {
		case !pastTerminator && a == "--":
			pastTerminator = true
		case !pastTerminator && a == "help":
			level++
		case !pastTerminator:
			if h, v, ok := helpWeight(a); ok {
				level += h + v
			} else {
				names = append(names, a)
			}
		default:
			names = append(names, a)
		}
	}
	return level, names
}

// runHelp prints the main help, or with a name the help of that command
// or section. Commands and sections resolve by prefix, commands first;
// an ambiguous command prefix refuses with candidates, exit 2.
func runHelp(level int, names []string, out, errw io.Writer) int {
	if len(names) == 0 {
		printHelpLevel(out, level)
		return ExitOK
	}
	// A flag-like name in a help invocation is a usage error naming the
	// flag, never a "command" (`-h --wat`, `-h -V`); help has no other
	// flags of its own to swallow.
	for _, n := range names {
		if strings.HasPrefix(n, "-") {
			fmt.Fprintf(errw, "away: %s: unknown option\n", n)
			return ExitUsage
		}
	}
	resolved, cands, ok := args.ResolveCommand(names[0], subcommandOrder)
	switch {
	case ok && resolved == "help":
		printHelpLevel(out, level)
	case ok:
		printCommandHelp(out, resolved)
	case len(cands) > 1:
		fmt.Fprintf(errw, "away: ambiguous command %q, could be: %s\n",
			names[0], strings.Join(cands, ", "))
		return ExitUsage
	default:
		if s, found := findSection(names[0]); found {
			printSection(out, s, level+1)
		} else {
			printCommandHelp(out, names[0])
		}
	}
	return ExitOK
}
