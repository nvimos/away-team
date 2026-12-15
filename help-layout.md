# Help output layout (Project Director, 2026-12-14)

Rules for away's help output (`away -h` / `-hh` / `-hhh`, section help, and per-command
`--help`):

- Commands form the first text column, indented 2 spaces.
- Flags sit about 4 columns to the right of the first argument of their command.
- Descriptions after the command/flags align vertically in their section: description
  column = longest line in that section + a small gap (3-5 spaces), computed in code.
- Plain text with spaces; no table borders. Blank line between sections.
- Every command that is defined and every flag that is currently defined must appear in
  the help output (main help or the command's own `--help`).
- Tests cover command/flag presence, not layout/column snapshots (too brittle to maintain).

Usage forms (Project Director, 2026-12-15, TASK-369):

- Never join forms with ` | `; one form per line under `usage:` in usage errors
  and `<cmd> --help`.
- `away <cmd>` aligns under the first form; order forms by likeness (single id
  or `.`, list form, maintenance last).
- Each shared flag gets its own column; a missing flag leaves a gap.
- Forms sharing no flags are not aligned.
- Lay out by computing columns (`stackUsage` in `internal/cli/parse.go`), not
  hand-padded strings.
- Tests check that every form is present, not column positions.

Canonical layout sketch:

```
Scheduling jobs:
  away add <target> [VAR=value …]     schedule a make target in this folder
               --timeout <duration>   per-run cap (default 45m; 0 = no cap)
               --ui                   UI job
  away resume <id>                    make a stopped job active again
  away prune  [--older-than <d>]      forget old finished jobs
               --dry-run              show what would be removed

Task Scheduler:
  away enable                     register and enable the scheduled task
  away disable                    disable the scheduled task
  away tick-all                   process the queue (called by the task)
  away config --list, -l          list config keys and values
  away config get <key>           print one config value
  away config set <key> <value>   set one config value
```
