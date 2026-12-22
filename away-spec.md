# Away Team: build specification (v2)

Written by: google/gemini-3.5-flash-lite, 2026-12-12
Repaired by: opencode/deepseek-v4.1-flash-free, 2026-12-12
Synced by: opencode/deepseek-v4.1-flash-free, 2026-12-12

Project name: **Away Team**. Binary name: **away** (`away.exe`). Earlier drafts used the working name `batchy`; every reference below is now `away`.

Status: design agreed in discussion, not yet implemented.

---

## Roster (ops, OP, 2026-12-14)

The agent roster is the ops record of which agents exist, which are in use, and how they perform. Source of truth: the away repo's `roster.md`.

- `roster.md` is plain bullet lists, one dated entry per fact; the former table form was dropped.
- Per-model capability notes live in the section for that model (Available, Suspended, Poor work, Quota incidents, Evaluation notes); notes are sourced from `~/Notez26/roster-free.strengths.txt`, with the `-free` suffix treated as a tier label, not a capability.
- A Transcript section is appended as a dated log of suspend/resume/ok/test events (mirrored in `roster-events.tsv`).
- Spawns use only `opencode-go/*` models (paid OpenCode Go subscription); other providers (`deepseek/*`, `google/*`, `xai/*`, `github-copilot/*`) and the free-tier `opencode/*` models are not used directly (OP, 2026-12-14, D58).
- The strengths list guides role choice: only strong builders build; review/second-opinion/reflection work rotates among capable models rather than one model or family (some randomness until refined) (OP, 2026-12-14, D58).
- Free-tier quota failures remain in the transcript as history; they no longer gate spawns.

---

## Amendments from v1
- Status line `remaining work = yes|no [count=N]` is printed by EVERY run (dry and real) and parsed with a count-optional regex; runs are NOT re-probed after the fact; killed run prints no line and is stall-neutral; a run killed at its cap increments `consecutive_timeouts`, and 3 consecutive cap-kills with no completed run in between mark a job stalled with reason `cap-loop`; canonical Makefile pattern evaluates count AFTER recipe work.
- Tick-all is a long-lived supervisor for the logon session (logon to logoff, or until the queue is empty or a stop condition is hit), holding `jobs.lock` only around state mutations; a second instance refuses with `already running (pid N)`.
- Added the `blocked` state for unreachable folder or make (consumes no stall ticks, not failed).
- Battery hysteresis: start >=35%, stop <30%, charging exempt, two consecutive low readings, unknown 255 = no restriction.
- `SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED)` during runs.
- Task creation via the PowerShell `ScheduledTasks` cmdlets (`Register-ScheduledTask`, `Get-ScheduledTask`, `Enable-ScheduledTask`, `Disable-ScheduledTask`), **no XML files anywhere**. The protective settings go through `New-ScheduledTaskSettingsSet` cmdlet parameters — these are the verified PS 5.1 names (D34, from sched review F1, empirically enumerated on this machine): `-AllowStartIfOnBatteries`, `-DontStopIfGoingOnBatteries`, `-MultipleInstances IgnoreNew`, `-WakeToRun`, `-StartWhenAvailable`, `-ExecutionTimeLimit (PT0S / unlimited)` (no `-Hidden`, TASK-374). The XML/CIM property names (`DisallowStartIfOnBatteries`, `StopIfGoingOnBatteries`, `MultipleInstancesPolicy`) are **not** valid cmdlet parameters. Triggers: logon + repeat every 15 minutes by default (`task.restart_every_minutes` overrides the repeat when `away enable` registers the task; `ONIDLE` dropped). Task path `\nvimos-away-team\<username>\`, task name `away-tick` (full `\nvimos-away-team\<username>\away-tick`), visible in Task Scheduler (no `-Hidden`) (TASK-374). On re-register, read the existing task (new path first, then legacy root names) and carry the user's `WakeToRun` value over instead of resetting it; after registering, delete legacy root tasks `\away-tick-<username>` and `\away-tick`.
- Cap-kills are stall-neutral; a run killed for hitting its cap increments `consecutive_timeouts`, and 3 consecutive cap-kills with no completed run in between mark the job `stalled` with reason `cap-loop`.
- Crash recovery: `running_since` and `run_pid` are persisted before a run starts and cleared after; tick and `away list`/`info` detect a dead run at once (pid gone or reused, or no pid and footerless log) and mark it `failed` with a died footer; a marker older than `max_run + margin` without that evidence is cleared and the stall guard decides from completed runs.
- Store hardening: `schema_version` in `jobs.json`, a last-good `.bak`, quarantine-and-restore on parse failure with a loud log; a `Finished` timestamp anchors `prune` age (falling back to `Created`).
- Battery: `HIBERNATEIDLE` is queried too; `BatteryLifePercent` 255 or unknown means no restriction, warned once.
- Injected-bit caveat: RDP, pen/touch, the on-screen keyboard and some touchpad drivers set the injected bit, so an RDP user may be counted idle; a sustained non-away injected stream counts as activity (open design point, noted).
- Low-level hook watchdog: a hook can be silently unhooked after the 300 ms timeout; the watchdog reinstalls it and logs.
- Portability scope: the core (store, probe, runner, CLI, parsers) stays OS-agnostic behind interfaces; Windows-specific pieces (input hooks, job objects, power, scheduler integration) live behind platform adapters.
- Dropped separate `make -n <target>` check; variable discovery via `make -pq` (never bare `-p`) with a file-regex fallback.
- Long paths WARN not reject.
- Kill via Windows Job Object (`KILL_ON_JOB_CLOSE`, `TerminateJobObject`) as the primary (TASK-317), with a `taskkill /T /F` fallback verifying PID + creation time; on an abort the tree kill runs first and the 10 s fallback is not waited out; `killed_by` tracked in job record, never inferred from exit codes.
- Commands added: `away stop <id>`, `away terminate`, `away logs`, `away list --json`; exit codes 0/1/2/3/130/143 (130 Ctrl-C, 143 the named-event abort path — D56, TASK-317).
- UI jobs remain `v1.1, probe-gated`; low-level input hooks are implemented (TASK-338, see §7.3) with `GetLastInputInfo` fallback and remain subject to the §12 live probe checks; v1 uses `GetLastInputInfo` + 5-minute grace for CPU jobs.
- Fixed stray `Batchy` references.

---

## 1. Purpose

`away` is a Go CLI that targets Windows 11 first but is built to run on several systems (section 2; the core is OS-agnostic behind interfaces). The user runs it in a folder that contains a Makefile, passes a make target and parameters, and away:

1. Verifies that the job has remaining work and can be probed safely.
2. Accepts the job (stores it) or rejects it with a reason.
3. Runs accepted jobs unattended later, when the machine is idle, on AC power or above the battery floor, and not while the user is actively working.
4. Stops and removes work automatically when it is done, stalled, blocked, or unsafe to continue.

away does not know what a job does. It only knows the probe contract (section 4) and the run contract (section 5).

---

## 2. Platform and scope

- Windows 11, primary target. Built with Go, single binary `away.exe`.
- **Portability scope (D30):** away targets Windows first but will run on several systems. The core (store, probe, runner, CLI, parsers) stays OS-agnostic behind interfaces; Windows-specific pieces (input hooks, job objects, power, scheduler integration) live behind platform adapters.
- Runs as the logged-on user. No Windows service, no supervisor process.
- Commands are invoked from PowerShell.
- GNU make (Git Bash / Git for Windows distribution) is required on PATH. Invoked directly without shell wrappers.

---

## 3. Commands

```
away                               same as: away info
away add [--checker <target>] [--ui] [--timeout <N(h|m|s)>] <target> [VAR=value ...]
away targets                        (list compatible make targets of ./Makefile, one per line)
away list [--id <id>] [.] [active|done|rejected|cancelled|failed|stalled|blocked] [--logs] [-t|--table]   (default: all, grouped; --id <id> shows only that job, exact id or unique prefix, unknown/ambiguous id is an error exit 1; . = this folder only; the home folder shows as ~, not in --json; --logs lists retained run logs instead of jobs; -t/--table prints one header row `state  id  dir  target  vars` then one row per job in display-group order, columns padded to the longest value and two spaces apart, vars `-` if none, only the id in the job directory's palette colour, dir and the other cells plain (none on a non-TTY or with NO_COLOR; TASK-348); combines with `.` and a state; with --json, -v or --logs it is a usage error, exit 2)
away jobs [same flags and arguments as list]   (synonym of `away list`: same flags, output and exit codes; TASK-349)
away status
away enable
away disable
away cancel <id>
away cancel <dir> <target>
away cancel -i [-t <duration>]
away resume <id> | .
away reschedule <id> --vars '<k=v ...>'
away prune [--older-than <duration>] [--dry-run]
away stop <id> | .
away terminate
away logs <id> [-N | -v] [-r]
away logs . [-N | -v] [-r]
away logs -l [<id>|.] [-v] [-r]
away logs --prune --keep N
away tail [<id>|.]
away runs [.]
away info
away ps [-k]
away run <id> | . [--wait]
away remove --id <id> | [--rejected] [--failed] [--cancelled] [--stalled] [--active | --running | --scheduled | --all] | .
away list --json
away tick-all                       (internal, called by the scheduled task)
```

List output format (owner, 2026-12-13):
- Jobs print as blank-line-separated blocks under the state group headers
  (`running:N`, `scheduled:N`, ... one header per non-empty group, counts in
  display order).
- Each block is a key/value list with a right-aligned key column, the width
  being the longest key in the whole listing; the whole key column is indented
  so the keys' colons align with the colon of the widest group header (owner,
  2026-12-13): `id` (the only color-coded cell, per D41 with its directory's
  palette colour; TASK-348), then `dir` (the dir value plain, followed inline
  by `target: <t> vars: <vars>` - `:`
  as the key/value separator everywhere; the make variables themselves keep
  their literal `NAME=value` spelling — and ` ui` when set), then — when
  present — `reason`, `finished`, `last run`, `created` (with `age:`),
  `remaining`, `stall ticks`, `cap-timeouts`, `killed by`, `last error`,
  `last run duration`, `runs in away.log`. Free-text values (`reason`,
  `last error`) never contain escape sequences: they print plain when
  unambiguous, otherwise wrapped in the first quote style that does not
  collide with the value (`«...»`, then `[[...]]`), with `"...")` escaping
  only as a last resort. The
  verbose-only fields appear only with `-v`; absent data is omitted, never
  zeroed. Timestamps are
  local with a `(local)` marker; `--json` output is unchanged and never
  contains color escapes.

Rules:
- The first argument is a subcommand if it is one of: `add`, `targets`, `list`, `jobs`, `status`, `enable`, `disable`, `cancel`, `resume`, `reschedule`, `prune`, `stop`, `terminate`, `logs`, `tail`, `tick-all`, `remove`, `run`, `runs`, `info`, `config` (or a unique prefix of one). Otherwise it is a usage error (exit 2): there is no implicit add, scheduling always needs `away add <target>` (Project Director, 2026-12-15).
- Make-program prefix: removed (Project Director, 2026-12-15) with the implicit add; `away make ...` and `away gmake ...` are unknown commands. `away add make foo` keeps `make` as a positional.
- Exit codes: `0` (success), `1` (rejected / failed / no match), `2` (usage error), `3` (timeout / interactive prompt timeout / probe timeout), `130` (Ctrl-C / console interrupt), `143` (the `away terminate`/`stop` named-event abort path, including an idle supervisor signalled with no job running — D56).
- One `away.exe` on Windows (TASK-342): the installed binary is a GUI-subsystem executable (`-H=windowsgui`). For terminal commands it attaches to the parent console only when a standard handle is missing, reopens only the missing `CONIN$`/`CONOUT$` handles, and preserves inherited pipes, file redirects and NUL; it never allocates a console. `away tick-all` never attaches to or allocates a console, so the scheduled task stays windowless (section 8). The background `away run` child keeps `CREATE_NO_WINDOW` with NUL std handles and stays windowless. `go run`, `go test` and non-Windows builds remain console-subsystem binaries.

GNU option semantics (owner, 2026-12-12) for every subcommand's flags:
- Short options bundle: `-jwf` == `-j -w -f`. A bundled short option that takes a value consumes the rest of the bundle as the value (`-j5`), or the next argv element when it ends the bundle (`-j 5`).
- Long options take `--name=value` and `--name value`.
- Negation: for every boolean (no-argument) long option `--name`, `--no-name` is accepted and marks the option negated. Negation is long-only (`-no-json` is a short-bundle error).
- `--` terminates option parsing; everything after it is positional.
- A bare `=` is only special after an option name: a positional containing `=` (e.g. `wet=1`) passes through verbatim. `-` alone is a positional.
- Unknown options are usage errors naming the offending option, exit 2; nothing runs.

`away run <id>` runs one `active` or `blocked` job now (owner, 2026-12-13, D50 supersedes the foreground-only D44):
- `away run .` (Project Director, 2026-12-15) runs every job registered for exactly the current folder (same rule as `remove .`/`runs .`), oldest created first, one after another through the single-id path (same folder lock and live-run guard). Without `--wait` one detached child runs `away run . --wait`. `.` is not combinable with ids. No job for the folder: message on stderr, exit 1. A failed or not-started job does not stop the rest; exit 1 if any job failed, else 0; a signal/abort stops the loop with its own code (130/143).
- `away resume .` and `away stop .` (Project Director, 2026-12-15) act on every job of exactly the current folder (shared helper `dotJobIDs`); `.` is not combinable with ids; no job for the folder: message, exit 1; exit 1 if any job fails, the rest still run. `cancel .`, `logs .`, `list .`, `runs .`, `remove .` already had it. Not added: `terminate` (global, all processes) and `status` (global counts; `list .` covers the folder).
- No idle or battery gate, at the start or during the run: the user asked for it. The job's time cap and the outcome rules of sections 5 and 6 apply unchanged.
- **Background by default**: without `--wait`, away re-execs itself detached and returns exit 0 immediately with the child pid (`started in background`); the outcome is visible in `away list` and the job log, not in the shell. `--wait` keeps the old blocking behaviour (result line on stdout/stderr, exit `0`/`1`). The folder lock is probed *before* backgrounding, so a busy folder refuses synchronously. The parent keeps the lock across the spawn and first writes a single-flight claim (`<lock>.claim`, carrying the child's token) exclusively under it; the child waits out the parent's hold, then clears the claim once it owns the lock. A fresh claim seen by a second background `away run`, a `--wait` run or a supervisor pick (each checked only while holding the folder lock) refuses or skips synchronously, so no check-then-release window remains; a claim older than 30 s is reaped as stale (a dead parent or child).
- Per-project run lock (D49, internal/runlock): one make run at a time **per job folder**, named from the folder; unrelated folders run concurrently. The tick supervisor takes the same lock for its pick and skips a busy folder that cycle (`run_busy` log) instead of double-running make in one directory. Refusals name the holder pid from a readable `<lock>.pid` sidecar (D51); a stale sidecar left by a crashed holder liveness-checks to "unknown".
- A job in any other state is not started (use `away resume` first).
- Exit code `0` when the run was started (background: when the child was spawned) without an error, `1` otherwise.
- A make target named `run` is scheduled with `away add run`.

`away targets` (TASK-351) reads the Makefile of the current folder (`GNUmakefile`, `makefile` or `Makefile`) and prints the literal rule targets away add accepts, one per line, sorted and deduplicated. Targets defined in included makefiles (`include`, `-include`, `sinclude`, followed depth-limited and cycle-safe) are listed too; pattern rules, dot targets, target-specific assignments and non-rule lines are not. No Makefile in the folder is an error (exit 1, `away targets: ...`); extra arguments or other flags are usage errors (exit 2). Read-only: no state is created.

`away reschedule <id> --vars '<k=v ...>'` replaces the stored make variables of one job (exact id or unique prefix). `--vars` is required and takes one quoted, space-separated list of `VAR=value` pairs parsed with the same rules as `add` (DRY names stripped, `dry=0` kept); the list replaces the old variables, and `--vars ''` clears them. Bad syntax, a missing or repeated `--vars`, or extra arguments is a usage error (exit 2) and leaves the job unchanged; an unknown or ambiguous id exits 1; changing vars to match another job's folder, target and vars is refused (exit 1). Prints `rescheduled <id>`; the next run passes the new variables and `away list -t` shows them.

`away remove` (D40, extended 2026-12-15): deletes job records from the store. Selectors: `--id <id>` (exact id or unique prefix; repeatable; not combined with state flags), `--rejected`, `--failed`, `--cancelled`, `--stalled`, `--active`, `--running`, `--scheduled`, `--all` (`--all` overrides the state flags), and the positional literal `.` (all jobs tied to the current folder, exact folder via `jobsInDir`; not combined with other selection flags). Without a selector it is a usage error (exit 2). A live run (RunningSince set and RunPID alive) is refused with exit 2 and must be cancelled first. Output lists `removed <id>  dir=...  target=...` per job and `removed N (state:count, ...)`, or `removed 0` when nothing matches; an unknown `--id` is an error (exit 1).

Run logs (owner, 2026-12-13, run-logs proposal): every run of a job — `away run`, `--wait`, scheduled ticks — writes one file under `<state dir>/logs/<job id>/<UTC start, 20261213T114808.455Z>.log`, created exclusively (a `-2` suffix on a same-millisecond collision). The header is written and closed before make starts; only then is the job's `last_run_log` (a path relative to the state dir) set. The body is make's combined output, raw bytes, streamed while the run goes through a 4 KiB buffer, capped at 8 MiB per file: past the cap a `cut` line records the discarded bytes and the last 64 KiB follow it, so the end of a noisy run is never lost. On a stop signal the 4 KiB buffer is flushed before the tree kill (bounded by the 33 s shutdown deadline); a hard kill can now lose ~4 KiB. The footer is written after the outcome is decided (battery and idle stops show their real cause): end, duration, exit code, killed_by, remaining, error, bytes cut; an aborted run also puts a plain `aborted: <cause>` line before `--- end ---` and an `"aborted":"<cause>"` field in the footer JSON (still the last line, so `away logs` footer detection is unchanged); a run that could not start records the error. Header and footer are one JSON object each on a `#` comment line, so make variables containing newlines cannot forge a line; nothing from the environment is recorded; the header records the resolved `make` and `sh` paths actually used for the run. Each job keeps at most 6942 log files (the oldest by name are deleted, never the file just created). A logging error never fails or stops the run and never touches `last_error`: it is noted in `away.log`, and `away run --wait` prints one warning. Non-job commands are not collected.

`away logs <id>` streams the newest retained log file by name order: selection is by recency order (the listing's order), not by the stored `last_run_log` pointer. `away logs <id> -N` streams the Nth log back from the newest — `-0` (or no index) is the newest file, `-1` the one before it, `-2` the one before that (the whole token is one number, so `-200` works); an offset past the oldest log clamps to the oldest instead of erroring, and whenever an index was given explicitly the effective index actually used is printed to stderr after the log body as `away logs: showing -<k>` (`away logs: showing 0` for the newest). A `-N` before the id, several `-N`, or an overflowing `-N` is a usage error (exit 2). A file without a footer gets a closing note: the run is in progress, or its supervisor died. When the selected (newest) file's footer end is not the job's recorded last run, that newest file is an older run: the latest run left no log (an `away` without run logs wrote it, as a stale installed binary behind the scheduled task does, or the log write failed), so one note after the body gives the time and outcome of that run and, when the scheduled task starts another `away` binary, names it (D54) — an older successful run never reads as the run the job state describes. With no index and no log files on disk, the recorded `last_run_log` still decides the message: no log yet, or a pruned one: says so, exit 0; for a job that ran without a log it adds the time and outcome of that run and, when the scheduled task starts another `away` binary, names it (D54); another read error, or a stored path outside `<state>/logs`: stderr, exit 1. With an explicit index, a known job with no files gets that no-log message, exit 0, and no showing line.

`away logs .` - the literal `.` only (`./`, `..` and paths stay job-id lookups, and job ids are alphanumeric so `.` is never a prefix) — means the store job(s) defined in the current folder: exactly that folder via `jobsInDir` over `st.Load()` + `os.Getwd()`, no subfolders. Exactly one folder job: byte-for-byte `away logs <id>`, including `-N` selection (clamp and the `showing` line on stderr after the body), the missing-footer note, and the no-log line for a job that never ran. Zero folder jobs: `no jobs in this folder` on stdout, exit 0, and no state is created. Several folder jobs: there is no single log to show, so stdout is the grouped listing byte-for-byte `list --logs .` (folder jobs with no files omitted; none at all: `no run logs found`), followed on stderr by `away logs: <n> jobs in this folder; name one to read a log`, exit 0; `logs . -N` in that case is a usage error (exit 2) with `away logs: several jobs in this folder; name one to read a log` and the usage line — a job is never guessed. Store or read errors stay `away logs: <err>`, exit 1.

`away logs -l [<id>|.]` (`--list` too) and `away list --logs` list the available retained run-log files, newest first, one line per file. Convention change (Project Director, 2026-12-15, runs-layout; supersedes the TASK-345 order and colours below where they differ): a header row `id  start  age  bytes  dir  target  path` comes first (dir before target, Project Director, 2026-12-15, runs-dirfix; `path` last column, TASK-370), then rows `<id>  <timestamp>  <age>  <bytes>  <dir-basename>  <target>  <path>` where `<path>` is the retained log file path with the home folder shown as `~` (as `away info` does), each column padded to its widest value (header included); `<age>` is how long ago the run started (`Ns ago` under a minute, `Nm ago` under an hour, else whole hours `Nh ago`, also past a day; `away info` omits "ago": `Ns`, `Nm`, `Nh`); age, bytes and dir are right-aligned; only id is coloured, with the job directory's palette colour (timestamp, age, bytes, dir and target plain; TASK-348); `-r` reverses the data rows and keeps the header on top. The directory palette has no red and no green (they read as failure/success; Project Director, 2026-12-15, TASK-348). Former form (TASK-345): `<id>  <timestamp>  <bytes>  <dir-basename>  <target>`, no separate job-id header line; `<timestamp>` is the raw filename's UTC start stamp displayed as `YYYY-MM-DD-HHMM` (e.g. `20261214T235101.642Z.log` shows as `2026-12-14-2351`, never the raw filename; files in the same minute each keep their own line with that stamp in raw recency order), `<dir-basename>` is the base name of the job's stored directory (not the full path), and `<target>` is the job target. The id is coloured per D41 with the job directory's palette colour (the same colour as the job's `id:` line in `away list`; target, timestamp and dir-basename are plain - the former form coloured timestamp and dir-basename too, superseded by TASK-348); removed or unknown jobs fall back to the job id as the colour key and print `-` for both dir-basename and target. No color on a non-TTY or with `NO_COLOR`. The former stderr `logs dir: <state dir>/logs` line is gone (TASK-370: each row carries its own path); empty listings keep `no run logs found` on stdout (exit 0). `away logs -l .` prints the grouped listing restricted to the current folder's jobs, byte-for-byte `list --logs .` on stdout with no hint line on stderr (folder jobs with no files omitted; none at all: `no run logs found`, exit 0). With an id, the lines cover that job only; a known job with no files says so (the no-log message, exit 0) and an unknown id is an error, exit 1, mirroring `logs <id>`. Without an id, every job directory under `logs/` that holds at least one retained log — including removed jobs' retained logs, as with `logs --prune` — is listed (job ids sorted, directories with no matching files omitted); no logs at all: says so, exit 0. `list --logs .` restricts the listing to store jobs in the current folder (via `jobsInDir`); a state positional (`list --logs failed`) likewise restricts it to store jobs in that state; orphan directories are excluded whenever `.` or a state is given. The same listing code serves both forms (`runlogs.List`/`ListJob`, reusing the traversal and name ordering of `runlogs.Prune`: only regular files matching the log name pattern, one level under `logs/<job id>/`, links and foreign files skipped, collision suffixes ordered numerically so `-10` is newer than `-2`).

`away logs -v`/`--verbose` (follow-up 2026-12-15) streams the contents of every matched retained log file to stdout in the existing raw log format, one after another with no extra headers or separators: all of a job's retained logs for `<id>`, all matched folder jobs' logs for `.`, and with `-l` either that job's (`-l <id>`), the current folder's (`-l .`), or every job's (`-l`, removed jobs included) logs. The default order is oldest to newest globally across the matched files (newest at the bottom; ties broken by job id), and `-r`/`--reverse` reverses it to newest to oldest. With or without `-l`, `-v` streams without any `logs dir:` stderr line (TASK-370); with `-l`, the matched selection rules apply. No matched files: `logs -l`/`logs -l .`/`logs .` with several jobs prints `no run logs found` (exit 0), while a single known job without files keeps the no-log message (exit 0). `-v` cannot be combined with `-N` or `--prune` (usage errors, exit 2). `-r`/`--reverse` also reverses the whole line order of a plain `away logs -l` listing (newest-first per job and sorted job ids become the exact reverse); `-r` requires `-l` or `-v`, and cannot be combined with `-N` or `--prune` (usage errors, exit 2). `-N` single-log selection keeps its existing newest-back recency meaning and is unchanged when neither `-v` nor `-r` is given.

`away tail [<id>|.]` (TASK-372) follows the latest run log like `tail -f`: it prints the selected log's path with the home folder shown as `~` on stderr first, then streams the file's content (header, body, end marker, footer, raw format) to stdout and forwards appended bytes as the file grows. No argument picks the newest retained run log across every job directory under `logs/` (removed jobs included), by the same name ordering as log selection with ties broken by job id (the newest end of the verbose stream order). `<id>` (exact id or unique prefix) picks that job's newest retained log; "." picks the newest log of the single store job registered to the current folder (exact folder, as `logs .`), and is a usage error (exit 2) listing the job ids when the folder has several jobs. It stops when the run's footer is written as the file's final line (exit 0) or on Ctrl-C (exit 130). An unknown or ambiguous id, no job registered in the folder for ".", or no retained log to follow are errors: a message on stderr and exit 1. Store, read or write errors exit 1. Extra positional arguments or other flags are usage errors (exit 2).

Agent use (TASK-386): a run that starts agents may print whole lines `agent usage: in=<tokens> out=<tokens> [cost=<US dollars>]`; `in` includes cached tokens. The lines of one run add up and the sum goes into the run log's footer as `usage` (`in`, `out`, `cost`), left out when there is no such line. `away info` then shows a section `agent use per job (kept logs)` with `id  runs  tokens in  tokens out  cost $`: pruned logs no longer count, and jobs without usage are left out. `tool/agentlog` makes the line from `opencode run --format json`.

`away info` explains nonzero scheduled-task last result codes from its stable code table (TASK-371: signed decimal, unsigned hex and Win32 forms; e.g. 0x80070002 = -2147024894 = Win32 2: file not found; unknown codes print unchanged with hex form), and `away list -v` annotates stored reasons/errors that are recognized codes with the same text. `away info` (Project Director, 2026-12-15) prints a read-only one-screen overview in three sections, headed `runs per job:`, `runner:`, `recent runs:`. Runs per job: each job's 3 newest runs, newest first, as `away runs` lines with aligned columns. Runner: the scheduled task state (`enabled`, `disabled`, `not registered`, or the scheduler error), the trigger (`idle` when `idle.idle_only`, else `schedule`) and the interval (`at logon + every <task.restart_every_minutes>m`, plus a note when `idle.hang_around`); it never creates or changes the task. Recent runs: the 3 newest runs across all jobs, newest at the bottom, columns `exit  id  start  age  dir  target  vars  bytes  path`; `bytes` is the log size, right-aligned, plain bytes below 1024 KiB, else whole KiB with suffix `k` (`506`, `218653`, `1450k`). Each table is indented two spaces, starts with a header row and uses the same column order, age column, alignment and colours as `away runs` (only the id coloured, TASK-348), followed by `vars` (and `bytes`, `path` for recent runs) (runs-layout, 2026-12-15); an empty section prints `-`. The runner task state is read with `schtasks /Query /TN` (about 0.2 s) rather than PowerShell (about 8 s), falling back to the scheduler when schtasks is unavailable. Any argument is a usage error (exit 2); store or read errors exit 1.

`away ps [-k]` (TASK-395) lists the running jobs, oldest run first, each with its process tree after a header row `id  dir  target  pid  ppid  process`: the run process (`run_pid`) and every descendant from a snapshot (Toolhelp32 on Windows), parents before children, the name indented two spaces per level. A child created before its parent is a reused pid and is left out. `away ps` itself and its ancestors are never listed; dead runs are reconciled first, as in `away list`. `-k` prints one kill command per listed process and nothing else: `taskkill /T /F /PID <pid>` on Windows, `kill <pid>` on Linux and macOS. It signals nothing. Nothing running: no output, exit 0. Linux and macOS read the processes from `ps -A`; macOS gives no creation time, so a reused pid is not detected there. When the process list cannot be read, `away ps` warns and shows the run processes alone, and `-k` prints nothing and exits 1.

`away runs [.]` (Project Director, 2026-12-15) lists the runs away has executed, one line per retained run-log file, oldest first globally (newest at the bottom; ties broken by job id), after a header row `exit  id  start  age  dir  target`, as `<exit>  <id>  <timestamp>  <age>  <dir-basename>  <target>` (convention change, Project Director, 2026-12-15, runs-layout and runs-dirfix: exit moved first, age added, dir right-aligned and placed before target; formerly `<id>  <timestamp>  <exit>  <dir-basename>  <target>`). Run history is the run-log files (`runlogs.List`, the `away logs -l` traversal). `<timestamp>`, `<age>`, alignment, colours (only id; TASK-348), `-` for removed jobs and NO_COLOR/non-TTY follow `away logs -l`. `<exit>` is the footer's exit code, or `-` when the log has no footer (still running, or its supervisor died). `away runs .` keeps only runs of store jobs registered to exactly the current folder (`jobsInDir`, as `away remove .`). No runs: `no runs found` on stdout, exit 0. Any other argument is a usage error (exit 2); store or read errors exit 1.

Mutually exclusive combos are usage errors (exit 2): `logs -l` with `--prune`/`--keep` or with an index; `logs . --prune --keep N` (pruning is already global and takes no id, `.` included); `logs -v`/`-r` with `--prune` or with `-N`; `logs -r` without `-l`/`-v`; `list --logs` with `--json` or `-v` (the listing is text only). `away logs --prune --keep N` keeps the N newest files of every job under `logs/` (including removed jobs) and prints one line per job that lost files; `--keep 0` deletes all. Usage errors — `--prune` without `--keep`, `--keep` without `--prune`, N not matching `^[0-9]+$` or overflowing, or an id with `--prune` — exit 2 and touch nothing. Only regular files matching the run-log name pattern, one level under `logs/`, are touched; links and junctions are skipped; a file already gone is ignored. Pruning a running job's log is allowed: that run's log is lost, the run is not affected.

Bare invocation (Project Director, 2026-12-15; supersedes the 2026-12-13 target listing of openspec away-bare-invocation and TASK-340): bare `away` runs `away info`. The old listing of schedulable targets with `away add` one-liners, and its batched target check, are removed; scheduling always needs an explicit `away add <target>`. The static compatible-target list is `away targets`.

`away config` (TASK-333): manages `<state dir>/config.toml` (`schema_version` 1): per-tool search lists (`tools.sh`, `tools.make`, `tools.pwsh`, `tools.powershell`, `tools.cmd`; entries are executable paths or directories, stored verbatim and `%VAR%`-expanded at lookup time) and behaviour knobs `idle.idle_only` (default true: run only while the machine is idle; false disables the idle-only gate), `idle.hang_around` (default false: true keeps `tick-all` alive re-checking every `task.restart_every_minutes` instead of exiting on an empty queue) and `task.restart_every_minutes` (default 15: the scheduled task's repeat interval, applied by `away enable`; also the hang-around poll interval). Bare `away config` writes the file seeded from the built-in defaults when missing, then prints the effective config TOML (a partial file's missing tools/knobs are filled from the defaults in the printed view only, never written back). `away config --list` (or `-l`) lists every accepted config key and its effective value; `away config get <key>` prints one effective value; `away config set <key> <value>` stores one (for a tool list, a path replaces it and `+<path>` appends), printing what was stored. The verb may also follow the key/arguments (TASK-352): `<key> get` and a bare `<key>` are the same as `get <key>`, and `<key> <value> set` is the same as `set <key> <value>` (same output and exit); ambiguous or extra arguments are usage errors (exit 2). A legacy `config.json` is migrated to `config.toml` once on first load. Unknown keys and malformed invocations exit 2, including any combination of `--list`/`-l` with get/set or other arguments. Resolution consumes the file's own lists as tier 1 ahead of `PATH` and the built-ins (TASK-332); a corrupt or wrong-schema file makes `away config` itself exit 1 (never reset), while every other command falls back to PATH + built-ins and logs `config_unusable` once per process.

Per-command help (owner, 2026-12-13, D47): `--help`/`-h` is a general flag on every subcommand. A command with detailed help prints it (exit 0); the rest print the full help of the section that lists the command (what `away <section> -hh` shows, at any help weight); only a command in no section answers `no more help for "<cmd>"`. Commands with detailed help: `logs`, `tail`, `remove`, `completion`, `contract`, `config`.

Stacked help (owner, 2026-12-13, D53): every `h`, every `-v` and the word `help` count as one level, so `-hhh`, `-hvv`, `-h -vv` and `help -vv` are the same. Levels above 3 show level 3; all exit 0. Naming a section prints only that section, one level deeper than the main help. Edge forms (TASK-328 review minors): a unique case-insensitive prefix of `--help`/`--verbose` counts in every position (`away --hel`, `away list --hel`, `away schedule --hel`, `away help --hel`); an ambiguous prefix (`--ver`, between `--verbose` and `--version`) counts as neither, and `--version` never stacks. The `-v`s may precede the `h`: `-v -h`, `--verbose -h` and `-vv -h` stack like `-vh` (`-v` alone still prints the version). A further `help` word inside a help invocation counts one more level (`help help` is `-hh`, `help help schedule` is the full schedule section). `--` terminates help-flag parsing: `away -h -- schedule` names the section, and `away list -- -h` treats `-h` as a positional (exit 2, unknown state `"-h"`). Any other flag-like name in a (top-level or section) help invocation (`-h --wat`, `-h -V`) is a usage error naming the flag, exit 2, and prints no help. On a subcommand a help flag prints that command's help and the command's other flags are not parsed (`away list -v -h`, `away list -h --wat`).

| Main help | Shows |
|---|---|
| `away -h` | bare bones: the essential commands, and that `h` stacks |
| `away -hh` | all commands of every section except shell completion |
| `away -hhh` | every section with its notes, and the exit codes |

| Section help | Shows |
|---|---|
| `away schedule -h`, `away help schedule` | the section's commands and notes |
| `away schedule -hh`, `away help schedule -h` | the section's full documentation |

Sections: `schedule`, `state`, `control`, `task`, `contract`, `completion`, `options`; a unique prefix works, and subcommand names and prefixes win (so `away completion -h` and `away contract -h` print the command's help). A section name counts only together with a help flag or `help`; `away schedule` alone still schedules a make target of that name.

### 3.1 Duration parsing
Units: `s` (seconds), `m` (minutes), `h` (hours), `d` (days), `w` (weeks), `mo` (30 days fixed), `y` (365 days). Combined forms allowed (e.g. `1h30m`).

### 3.2 Interactive cancel (`cancel -i`)
- Lists cancellable jobs (`active`, `stalled`, `failed`), numbered.
- Selection syntax: commas, spaces, inclusive ranges (`1-4`, `20-10`).
- Timeout defaults to 180 seconds or `-t <duration>`. Non-TTY stdin exits immediately with error.

---

## 4. Admission: `away add`

### 4.1 Job identity
- Normalized folder: absolute, cleaned path, case-folded, with symlinks, junctions and `subst` drives followed to the real folder (TASK-380). A drive path that leads to a network share stays a drive path: cmd.exe cannot start in a `\\server\share` folder. A folder that cannot be resolved (gone, share offline) keeps its cleaned path.
- The real folder is the job's `dir`: its id, its run lock and make's working directory. The path the user came by is stored as `shown_dir` and is what `list` and messages print. Records from before this keep their id; adding the job again fills in `shown_dir`.
- Stored vars: user vars normalized to Makefile spelling, sorted by name. `DRY` is never stored.
- Job id: first 2 base-36 alphanumeric characters (lower-case `0-9a-z`) of SHA-256 over `normalizedDir + "\n" + target + "\n" + sortedVars`. Extended by one character on collision. Existing legacy 6-hex ids stay valid and an identity already in the store keeps its id.

### 4.2 Variable handling
- Case-insensitive match against Makefile variable definitions scanned via `make -pq` with file-regex fallback.
- Unknown variables trigger rejection. `DRY` is stripped from user vars.

### 4.3 Admission steps
1. Folder exists and contains a Makefile (`Makefile`, `makefile`, `GNUmakefile`). Otherwise reject.
2. Variables normalize per 4.2. Otherwise reject.
3. Path length: if normalized folder or output paths exceed 260 characters without long paths enabled, **warn** (do not reject).
4. Power and sleep checks (section 7) produce warnings.
5. Probe (section 4.4). Reject on any failure.
6. Accept: write job as `active`, log `accepted`, and print id.

### 4.3a Checker and status-line check (TASK-355, Project Director 2026-12-15)
- `--checker <target>` stores a fallback target on the job (`checker` in jobs.json and `list --json`, `checker` line in `list -v`). It must have a rule, else the add is rejected. It is not part of the job id.
- After a clean run whose output has no valid status line, away runs `make <checker> <same vars>` in the job folder (same make/env resolution, 2 minute cap), appends its output to the run log under a `--- checker ---` marker, and uses its status line. The same-output and stall guards apply to the resulting count.
- If neither target prints a valid line the run is uninformative: the job stays scheduled (not done) and `no-status-line targets=<main>[,<checker>]` is logged.
- At add, `make -n <target> <vars>` must show a `remaining work` recipe line (recursive make lines included). Otherwise the checker, when given, is run for real and its line parsed. A missing line is a warning on stderr and `add_no_status_line target=<t>` in away.log; never a rejection.

### 4.4 Probe
Command, run in job folder:
```
make <target> <normalized vars> DRY=1
```
- Timeout: 5 minutes total. Progress markers at 20s and 60s.
- Output parsed for `(?im)^\s*remaining work\s*=\s*(yes|no)\s*(?:,?\s*\[?\s*count\s*=\s*(\d+)\s*\]?)?\s*$` (accepts both `, count=N` and `[count=N]`).
- Snapshot tripwire: directory mtimes and file count before/after probe (excluding Makefile set and sync artefacts) to catch accidental dry-run writes.

---

## 5. Run contract

- Real run: `make <target> <normalized vars>` in job folder (without `DRY`). Captured environment, stripped make variables (`MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, etc.).
- Target must be resumable and idempotent.
- Per-run cap: default 45 minutes (`--timeout <duration>`, `0` = no cap; D57, OP 2026-12-14 — D52's 3h was temporary, the value before that was 20 minutes).
- Exit status recorded. Killed runs are tracked via `killed_by` (`cap`, `battery`, `activity`, `cancel`, `timeout`, `abort`). A killed run prints no status line, is stall-neutral, and is never re-probed; a cap-kill increments `consecutive_timeouts`, and 3 consecutive cap-kills with no completed run in between mark the job `stalled` with reason `cap-loop`.

### 5.1 Status line and canonical Makefile pattern

Every run, dry and real, ends by printing the status line `remaining work = yes|no [count=N]`. The count is computed **after** the recipe's work in that same run (Sonnet fix); a count read at parse time is stale.

**Stale-pattern warning (D31, 2026-12-12):** the recursive-`=` pattern below is itself broken on GNU Make 4.4.1, which caches `$(shell)` results per invocation — the last-line expansion reuses the parse-time count, so the line reports the *pre-work* count (proven by `TestStaleCountPatternIsStale` in `tool/harness`). The canonical pattern is the **sub-make** form: do the work, then have the recipe invoke a fresh sub-make to compute and print the count:

```make
PENDING = $(shell find work -name '*.todo' 2>/dev/null | wc -l)

remaining:
	@n=$(PENDING); \
	 if [ "$$n" -gt 0 ]; then echo "remaining work = yes [count=$$n]"; \
	 else echo "remaining work = no [count=0]"; fi

all:
	./process-one-job            # one unit of work
	@$(MAKE) -s remaining        # fresh make invocation: uncached count
```

A `PENDING := $(shell ...)` at parse time, a single-invocation recursive-`=` on make >= 4.4.1, or any use in a prerequisite list or `$(info ...)`, reports a stale count. Under `DRY=1` the work did not run, so the line reports the pre-work state; a completed real run's line becomes `last_count`.

---

## 6. Job lifecycle and Supervisor

### 6.1 States
- `active`: accepted, has remaining work. An aborted run never fails the job: it stays active with `killed_by=abort` and can run again (TASK-317). Deliberate stops increment `aborts`; battery/activity/cap stops are routine suspensions with their own per-cause counters (D56/D59).
- `blocked`: unreachable folder or make binary at tick time (consumes no stall ticks, not failed).
- `done`: probe reported `remaining work=no`.
- `stalled`: `stall ticks` reached 3 (reason `no-progress`), or 3 consecutive cap-kills with no completed run in between (reason `cap-loop`) (Project Director, 2026-12-16, D61):
  - A completed run ending `yes` adds a stall tick when its count equals the last count, or it has no count.
  - A lower count resets stall ticks to 0; a higher count sets a new baseline and leaves them unchanged.
  - Killed and unknown-status runs leave them unchanged.
  - This rule does not compare run output; a similar-output signal is proposed in `away-spec-gaps`.
  - `away resume` and re-adding the job reset stall ticks to 0.
  - A stored job already at 3 or more stalls after its next completed run that adds a tick.
- `failed`: run exited nonzero, or 3 consecutive infra errors.
- `cancelled`: user cancelled.
- `rejected`: failed admission.

### 6.2 Supervisor (`tick-all`)
- Long-lived supervisor, not a one-shot pass: `tick-all` is started by the scheduled task at logon and lives for the logon session, logon to logoff, working the queue (take a runnable job, run it, update state, continue).
- Exits when the queue is empty (no runnable jobs and nothing left to work in this session) or when a stop condition is hit (`away stop <id>`, `away terminate`, `away disable`, a fatal store error). `away disable` never interrupts a run: the supervisor finishes the run in flight, records it, starts no further run and exits (section 8, D60). The task's repeat interval (15 minutes by default; `task.restart_every_minutes` in config.toml) starts a fresh supervisor after an exit, so a job added later is picked up within one trigger interval; while one runs, `IgnoreNew` leaves it alone. With `idle.hang_around = true` the supervisor neither exits on an empty queue nor relies on the restart: it waits `task.restart_every_minutes` and re-checks, so it stays up across the session.
- Holds `jobs.lock` only around state mutations; each run holds its own per-job lock.
- Crash recovery: the job record persists `running_since` and `run_pid` (the away process) before a run starts and clears them after. Tick and `away list`/`info` detect a dead run at once: a recorded pid that is gone or reused, or no recorded pid and a footerless `last_run_log`, marks the job `failed` (`run died: ...`), clears the marker, logs `run_died` and appends a died footer to the log. A marker older than `max_run + margin` without that evidence is cleared, `reaped` is logged, and the job stays `active` for the stall guard to judge from completed runs only.
- A second concurrent `tick-all` instance fails immediately with `already running (pid N)`.

---

## 7. Power, sleep, and idle

### 7.1 Battery hysteresis
- Query `GetSystemPowerStatus` for AC line, percent and charging state, and query `HIBERNATEIDLE` (and `VIDEOIDLE` where relevant) through `CallNtPowerInformation` or the registry; never parse localized `powercfg` prose.
- On AC power: no restrictions.
- On battery:
  - Start new run only if battery >=35% and discharging.
  - Stop running job if battery drops <30% with 2 consecutive low readings (10s apart).
  - Charging exempts percent rules. `BatteryLifePercent` 255 or unknown means no restriction; warn once per session, not on every tick.

### 7.2 Sleep and wake
- Queries AC/DC standby idle and lid action. Warns if sleep is enabled. Wake-to-run configured via Task Scheduler.

### 7.3 Input idle and activity tracking (v1 vs v1.1)
- **v1 (Core):** Uses `GetLastInputInfo` with a 10-minute idle threshold and 5-minute activity-run grace.
- **Default source (TASK-353):** `tick-all` uses `GetLastInputInfo` only. No hook is
  installed for the idle start gate, non-UI runs, or while tick-all waits. When a job
  added with `--ui` starts running, the hooks below are installed for that run only
  and removed when it ends (normal exit, kill, cancel, timeout); the run's activity
  stop uses the hook source, other runs use `GetLastInputInfo`. `AWAY_FAKE_IDLE=1`
  never installs hooks.
- **v1.1 (implemented):** The hook idle source (for `--ui` runs only, see above) is a low-level hook source
  (`WH_KEYBOARD_LL`, `WH_MOUSE_LL`) in `internal/idle`: only events without
  `LLKHF_INJECTED`/`LLKHF_LOWER_IL_INJECTED` (keyboard) or
  `LLMHF_INJECTED`/`LLMHF_LOWER_IL_INJECTED` (mouse) count as real user input.
  `GetLastInputInfo` remains the fallback when hook installation fails; the
  non-Windows stub stays always-idle (D30). UI jobs (`--ui`) remain probe-gated.
- **Injected-bit caveat:** RDP sessions, pen/touch, the on-screen keyboard and some
  touchpad drivers set the injected bit, so an RDP user may be counted idle. This
  is documented in `--help` and the limitation list; a sustained non-away injected
  stream is treated as activity, with the exact policy an open design point for W5,
  never a silent assumption.
- **Hook watchdog:** a low-level hook can be silently unhooked after the effective
  `LowLevelHooksTimeout` (300 ms default). The hook callback only timestamps and
  classifies, runs with `runtime.LockOSThread()`, and a watchdog reinstalls the
  hook after a silent timeout and logs the event (`away.log`, via the existing log
  seam). Hook install failure falls back to `GetLastInputInfo`.

### 7.4 Stay-awake state
- Sets `SetThreadExecutionState(ES_CONTINUOUS | ES_SYSTEM_REQUIRED)` for the duration of each run.

---

## 8. Scheduling (`away enable` / `away disable`)

- Managed via Windows Scheduled Task: `\nvimos-away-team\<username>\away-tick` (visible, no `-Hidden`), through the PowerShell `ScheduledTasks` cmdlets only: `Register-ScheduledTask` to create/update, `Get-ScheduledTask` to read back, `Enable-ScheduledTask` and `Disable-ScheduledTask`. Status, info and drift checks read the new path first, then legacy root tasks `\away-tick-<username>` and `\away-tick`; `away enable` deletes those legacy tasks after registering the new path (TASK-374). **No XML files anywhere** — none is written, read or stored.
- Update path reads the existing task's settings, changes only away's own triggers/settings, and re-registers; it never blindly clobbers a user's tweak such as `WakeToRun`.
- Triggers: User logon and periodic repeat every 15 minutes (`ONIDLE` dropped).
- Action (TASK-342, folding the TASK-341 launcher back into away.exe): the
  task never shows a console window. The action runs the registered away
  binary directly: `New-ScheduledTaskAction -Execute <away path> -Argument
  'tick-all'`.
  - Why no window: the installed Windows `away.exe` is linked `-H=windowsgui`
    (GUI subsystem), so Windows gives it no console of its own when Task
    Scheduler starts it in the interactive session; `away tick-all` skips the
    parent-console attach/allocate path in `internal/cli` entirely. The tick
    stays in the user's interactive session (activity hooks, stay-awake
    unchanged), the task instance lasts as long as the tick, and the
    15-minute repeat with `IgnoreNew` cannot start a second supervisor
    (section 6.2). Job processes started by the runner (`make` and its
    descendants) are created with `CREATE_NO_WINDOW` plus `SW_HIDE`, so with
    no inherited console they get a hidden console and never flash a window.
    The same binary serves terminal use: when a standard handle is missing it
    attaches to the parent console and reopens only the missing
    `CONIN$`/`CONOUT$` handles, while inherited pipes, file redirects and NUL
    are preserved; it never calls `AllocConsole`. With no parent console
    (Task Scheduler, Explorer double-click) the attach fails silently and the
    command exits without a window. Ctrl-C/Ctrl-Break on the attached console
    reach the process (a handler is installed after the late attach) and keep
    the exit code 130.
  - Rejected: `powershell -WindowStyle Hidden` (conhost shows the window before
    the style applies); a non-interactive logon type (windowless, but moves the
    tick out of the interactive session); the TASK-339 VBScript wrapper
    (`wscript.exe //B away-tick-hidden.vbs`, rejected by the Project Director,
    2026-12-14: no scripting host runs the tick); the TASK-341 second GUI
    launcher `away-tick-hidden.exe` (folded back into `away.exe`, 2026-12-15).
  - Build/install: on Windows `make build` builds `away$(GOEXE)` with
    `-H=windowsgui`; non-Windows targets keep a console binary. `make install`
    copies that single binary and `make clean` removes it. `away enable`
    needs no launcher beside the binary and never writes a file itself.
- Registered-program read-back (D54) understands the action forms: the
  canonical direct `-Execute <away>` action is reported as registered; a legacy
  TASK-341 launcher action is unwrapped to the away path carried in its
  arguments, so the "task runs another away" warning still compares away
  binaries; a legacy TASK-339 `wscript.exe` action reports the program as
  unknown until `away enable` refreshes it — never `wscript.exe` and never the
  `.vbs` path as the away binary.
- The protective settings are set explicitly as cmdlet parameters on `New-ScheduledTaskSettingsSet` (passed to `Register-ScheduledTask -Settings`): `-AllowStartIfOnBatteries`, `-DontStopIfGoingOnBatteries`, `-ExecutionTimeLimit (New-TimeSpan -Seconds 0)` (`PT0S`), `-StartWhenAvailable`, `-WakeToRun`, `-MultipleInstances IgnoreNew`; no `-Hidden` (TASK-374).
- `disable` disables the task (reversible, never deletes it) and stops every live tick supervisor for the state directory (Project Director, 2026-12-16, D60):
  - A running target is not interrupted: its supervisor records the result, starts no further run and exits.
  - An idle or hang-around supervisor exits at once.
  - Manual `away run` processes are unaffected; `disable` changes no job and does not wait for the run to finish.
  - The stop request persists in the state directory until `enable` clears it, and every supervisor checks it before starting a run.
  - `status` and `info` show the state: a disabled task shows `disabled` and no next run time. While a supervisor is still finishing, both also show `ticker: stopping after <job id> (pid <pid>)`.
- `status` reads the task back with `Get-ScheduledTask` and reports state, last and next run time, and whether wake-to-run is set; when the task starts another binary than the one asked, it names both (D54). `status` also reports the `away` build the scheduled task last ticked with (the `away=` field every `tick-all` writes on its `tick_start` line; a build that logs none is itself reported): a tick binary that lags the running build is named with its version, because such a binary predates some behavior — a build without run logs leaves a run of a job with no log file at all.
- `enable` refuses a binary inside the temp folder (a test build): the task would keep running old code after every later install (D54).
- `make install` briefly disables this task before its terminate rounds and re-enables it afterwards (also on failure and on INT/TERM), so no logon/15-minute trigger can start an old-binary supervisor in the window (OP D56, TASK-317). The `terminate` command itself never disables the task; if disable never succeeded, install does not create a task by enabling one.
- Task Scheduler starts away with the registry `PATH`, which has no `sh`. On Windows, when no `PATH` entry holds `sh.exe`, the run gets Git's `usr\bin` first on its `PATH` (found next to `git.exe`, else under `%ProgramFiles%\Git`), so recipes behave as in Git Bash. A `PATH` that already has `sh`, or a machine without Git, is left as it is (D54). Tools away needs (`sh`, `make`, `pwsh`, `powershell`, `cmd`) are located by one resolver — config list (TASK-333), then `PATH`, then built-in known locations, first hit wins; the Windows built-ins for `sh`/`make` are `%ProgramFiles%\Git\usr\bin`, `%ProgramFiles(x86)%\Git\usr\bin`, `%LOCALAPPDATA%\Programs\Git\usr\bin`, `C:\tools\Shuttlecraft\usr\bin` and `A:\bin` (`%...%` expanded at lookup time), tried after the `git.exe`-relative locations above; `pwsh`/`powershell`/`cmd` built-ins are their standard install folders. The same resolver finds the default `make` for a run and the tick reachability check, so a tool that lives only in a known location still runs; locating `pwsh`/`cmd` never makes either a recipe shell — `sh` stays the POSIX default and a Makefile's `SHELL :=` choice is respected (TASK-332). The run-log header records the resolved `make`/`sh` paths actually used (TASK-331), not the parent `PATH`.

---

## 9. Process handling and Kill

- Runs spawned inside a Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, `TerminateJobObject`), which is the primary tree kill (TASK-317); on abort it runs before the run-log flush is waited out, and closing the per-run job handle also kills leftover grandchildren on a normal finish.
- Fallback: `taskkill /T /F /PID <pid>` verifying PID and creation time, used only when the Job Object could not be assigned; on abort the fallback is never waited out.
- A stop signal (named event, `away stop <id>`, Ctrl-C/Break where delivered) cancels one cause-carrying context; the graceful steps share one 33 s deadline (D56). Console close, logoff and shutdown are not promised for hidden/detached supervisors.
- `killed_by` is recorded explicitly in job record (`cap`, `battery`, `activity`, `cancel`, `timeout`, `abort`), never inferred from exit codes.
- Input idle in v1.1 uses the hook source above; the 300 ms hook watchdog reinstall is logged to `away.log` (hook_install_failed / hook_reinstalled / hook_reinstall_failed) and never changes a job's `killed_by`.

---

## 10. State, Logging, and Commands Extension

- State files stored in `%LOCALAPPDATA%\away\`.
- Commands: `away stop <id>` (per-job), `away terminate` (all processes of this user/state dir, prints `signaled: N` on stderr and exits 0 even at 0), `away logs <id>`, `away list --json`. `stop` without an id and `terminate` with an id are usage errors (exit 2).
- `jobs.json` is a wrapper `{schema_version, jobs}`; a schema mismatch is handled explicitly (migrate or refuse), never guessed.
- `config.toml` holds `schema_version` 1, the per-tool search lists (`tools.sh`/`make`/`pwsh`/`powershell`/`cmd`) managed by `away config`, and the behaviour knobs `idle.idle_only`, `idle.hang_around`, `task.restart_every_minutes`; a legacy `config.json` is migrated on first load; unknown fields or a wrong schema version make it unusable (exit 1 for `away config`, never silently reset), and resolution then falls back to PATH + built-ins with one `config_unusable` log line per process (TASK-333).
- The last good file is kept as `jobs.json.bak`; a parse failure quarantines the bad file as `jobs.json.bad-<ts>`, restores `.bak`, and logs loudly — corruption never bricks every command.
- The job record carries an optional `Finished` timestamp, set when the job enters any terminal state and cleared when it leaves it (`resume`, re-add after `rejected`). `prune` ages from `Finished`, falling back to `Created` when the field is absent (records written before it existed).
- Atomic `jobs.json` writes with `.bak` backup, quarantine for corruption, and 5 x 500ms retry on rename.
- Rotated logging in `away.log`, timestamped in local wall-clock time with the machine's UTC offset at that instant (e.g. `+01:00`); the parser also accepts legacy UTC `Z` lines left in retained rotations.

---

## 12. Verification before relying on the design

These must pass before the feature set is considered working. Items 1–3 and 6 are Project Director-gated probe checks: do not run them without the Project Director's go-ahead, since they launch processes, take over input, and use the Project Director's own keyboard and desktop. The interactive probe runner is `make research-probe` (`tool/probe/interactive/run.ps1`): prints instructions, runs the hook logger for Q3/Q4/Q5, tests all AHK send modes and both baseline and installed Q5 runs, and reports results. Probe live checks are run on the machine by the Project Director; unit tests cover the decoders only.

1. **Injected flag, keyboard (Project Director-gated probe).** A test AHK script sends a key with all send modes (SendInput, SendEvent, SendPlay, Send, SendRaw, SendText). away's keyboard hook (or a standalone logger built for the test) records the injected flag for each. Confirm which modes set `LLKHF_INJECTED` (0x10), with real hardware keys as reference. The v1.1 hook source is implemented (TASK-338); these live results remain required.
2. **Injected flag, mouse (Project Director-gated probe).** Same test with a click. Confirm `LLMHF_INJECTED` (0x01): the decoder is unit-tested, the live bit is confirmed here.
3. **Hook interaction (Project Director-gated probe).** Run an AHK send sequence while away's hook is installed, and compare key ordering and completeness with the hook uninstalled (both baseline and installed runs).
4. **Probe contract.** A dummy Makefile with a `DRY` branch that prints `remaining work = yes`, `remaining work = no`, count-bearing lines in both `[count=N]` and `, count=N` form, a missing line, a slow branch for the timeout path, and a branch that writes a file (the snapshot tripwire must fire). The canonical pattern computes the count after the recipe work, in both the DRY and the real branch.
5. **Process kill and abort.** A target that spawns a child process which sleeps. Confirm the whole tree is killed on cap, on `away stop <id>`, on `away terminate` and on cancel; confirm the Job Object is the primary kill, the `taskkill /T /F` fallback verifies PID and creation time, and that `killed_by` is recorded as `cap`, `battery`, `activity`, `cancel`, `timeout` or `abort` and never inferred from the exit code. On a named-event abort: exit 143, the job stays active with its abort counters, the run log ends `aborted: <cause>` with the footer field, pre-abort output survives, an idle supervisor still exits 143, and a `terminate` run from under another supervisor does not signal its ancestors.
6. **Activity grace (Project Director-gated probe).** With real hardware input: under 5 minutes of input followed by leaving does not stop a job; over 5 minutes does. In v1.1 the detector is the low-level hook source (injected input filtered) with `GetLastInputInfo` as the install-failure fallback, plus the 5-minute grace; injected input must not count as activity. The 300 ms hook watchdog reinstall path is exercised separately (section 7.3).
7. **Battery hysteresis.** Simulate battery levels (abstracted behind an interface in code) at 29, 30, 34, 35, and 36 percent: a new run starts only at >=35% while discharging; a running job stops below 30% after two consecutive low readings 10 s apart; charging exempts the percent rules; `BatteryLifePercent` 255 or unknown bypasses them with one warning; `HIBERNATEIDLE` is read from GUID/value text and the registry, never localized prose.
8. **Status line and stall guard.** Killed runs print no status line and are stall-neutral; 3 consecutive cap-kills (`consecutive_timeouts`, with no completed run in between) mark the job `stalled` with reason `cap-loop`; a missing line or a count-less line degrades the guard instead of failing the tick; the count is read after the work, never before.
9. **Scheduling.** `enable` creates `\nvimos-away-team\<username>\away-tick` (visible, no `-Hidden`) through the PowerShell `ScheduledTasks` cmdlets (`Register-ScheduledTask`, `Get-ScheduledTask`, `Enable-ScheduledTask`, `Disable-ScheduledTask`) with **no XML files**, a logon trigger plus a 15-minute repeat (no `ONIDLE`), and the section 8 protective settings set explicitly as cmdlet parameters; a re-run of `enable` reads the existing task and preserves a user's `WakeToRun` tweak instead of clobbering it, deletes legacy root `\away-tick-<username>` and `\away-tick` tasks after registering; `disable` disables the task; `status` reports task state, last and next run time, active job count, battery and sleep warnings, and whether wake-to-run is set (where detectable).
10. **Blocked state and long paths.** An unreachable folder or a missing make at tick time yields `blocked`, consumes no stall ticks, and is not `failed`; a folder or output path of 260 or more UTF-16 units warns at `add` and is not rejected.
11. **Cancel interaction.** `cancel -i` with selections `1 2 3 4`, `1,2,3,4`, `1-4`, `2,3 10-20 40 50`, and reversed `20-10`; the timeout path with `-t 5s`.
12. **Store durability.** Atomic `jobs.json` writes with `.bak`, a `schema_version` in the wrapper, quarantine and restore of a corrupt store with a loud log, the 5 x 500ms rename retry, stale-lock reaping (PID plus heartbeat), and `prune` aging from `Finished` (falling back to `Created`).
13. **Crash recovery.** A dead run (recorded pid gone or reused, or no pid and footerless log) is marked `failed` by tick or `away list`/`info`, with a died footer; a marker older than `max_run + margin` without that evidence is reaped (cleared, `reaped` logged, job stays `active`).

---

## 13. Open questions (all answered)

Every question from v1 is decided. The decision column is the contract; the numbers are kept so older notes still resolve.

| # | Question | Decision |
|---|---|---|
| 1 | Make environment on Windows: Git Bash, MSYS2, or WSL | Git Bash GNU make: `make.exe` resolved at `add`, recipes run in the POSIX shell Git ships |
| 2 | `mo` duration: 30 days or calendar months | 30 days fixed; zero and negative durations rejected; `--max-run 0` means no cap |
| 3 | Activity-run gap: 60 seconds? | Yes, 60 seconds, as a named constant |
| 4 | Mouse injected flag: `LLMHF_INJECTED` and its bit | `LLMHF_INJECTED` (0x01); the decoder is unit-tested, the live flag confirmed in the input-hook probe (section 12, items 1–3) |
| 5 | Output-modification check in the probe: include? | Include, as a snapshot tripwire (directory mtimes and file count, `.git` included, OS and sync artefacts excluded); a tripwire, not a guarantee |
| 6 | `--max-run` flag in `add`? | Include it: flags may appear anywhere in argv, default 45m (D57), `0` = no cap |
| 7 | Prune default age | 30 days, terminal states only, age measured from `Finished` (the terminal-state time), falling back to `Created` for records without it, with `--dry-run` |
| 8 | Long-path check: reject or warn? | Warn, do not reject |
| 9 | Should `ui` also block non-UI jobs from running concurrently? | No: one run at a time in v1; `ui.lock` serializes UI jobs only |
| 10 | Tick lifetime: one short pass or a long-lived supervisor? | Long-lived supervisor for the logon session (section 6.2), logon to logoff or until the queue is empty or a stop condition is hit; a second instance refuses with `already running (pid N)` |
| 11 | UI jobs and low-level hooks: v1 or later? | Probe-gated: built after the core slice, deferred to v1.1 if the probe fails; v1 uses `GetLastInputInfo` plus the 5-minute grace |
| 12 | Task trigger and name: `ONIDLE` or periodic, and which name? | Logon plus a 15-minute repeat, `ONIDLE` dropped, task `\nvimos-away-team\<username>\away-tick` (visible, no `-Hidden`; legacy root `\away-tick-<username>` and `\away-tick` migrated), created through the PowerShell `ScheduledTasks` cmdlets with no XML (D29, TASK-374) |

---

## 14. Build order

The process runner comes before the probe, because the probe is a runner run in `DRY` mode. Task registration through the `ScheduledTasks` cmdlets lands with scheduling, and the probe-gated UI work is last.

1. Job store: `jobs.json` with `schema_version`, atomic writes with `.bak`, quarantine-and-restore with a loud log, cross-process locks (`LockFileEx` or a named mutex) with a stale rule, id hashing, path normalization, and the `Finished` timestamp that prune ages from.
2. Makefile variable scanning and normalization (`make -pq`, file-regex fallback, never bare `-p`).
3. Process runner core: Windows Job Object with `KILL_ON_JOB_CLOSE`, `TerminateJobObject`, the `taskkill /T /F` fallback with PID and creation-time verification, `killed_by`, `WaitDelay`, and `SetThreadExecutionState` for the duration of a run.
4. Probe on top of the runner: `DRY=1` run, 5-minute timeout with progress markers, status-line parse with optional count, snapshot tripwire.
5. `add` and `list`, with admission rules, rejection reasons, and the long-path warning.
6. `tick-all`: the run loop, `count` read after the work, the stall guard (3 completed runs without a decrease, 3 consecutive cap-kills with reason `cap-loop`), crash-marker reaping on tick start, state transitions including `blocked`, without power or input checks yet.
7. Scheduled task management through the PowerShell `ScheduledTasks` cmdlets: `enable`, `disable`, `status` (read the existing task, update only away's triggers and settings, no XML).
8. Power checks: battery hysteresis 35/30 with the two-reading rule, `HIBERNATEIDLE`, sleep and wake warnings.
9. CLI extensions and parsers: `stop <id>`, `terminate`, `logs`, `list --json`, `cancel -i` with the selection parser, the duration parser, `resume`, `prune`.
10. Automated verification from section 12 (items 4, 5, 7–13).
11. Input hooks (`WH_KEYBOARD_LL`, `WH_MOUSE_LL`, injected filtering, the 300 ms watchdog that reinstalls a silently unhooked hook and logs it, activity grace, and the RDP/pen/touch injected-bit caveat) are implemented in v1.1 (TASK-338) with `GetLastInputInfo` fallback; live probe checks in §12 remain Project Director-run. UI jobs (`--ui`, `ui.lock`) remain probe-gated.
