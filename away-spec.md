# Away Team: build specification (v2)

Written by: google/gemini-3.5-flash-lite, 2026-12-12
Repaired by: opencode/deepseek-v4.1-flash-free, 2026-12-12

Project name: **Away Team**. Binary name: **away** (`away.exe`). Earlier drafts used the working name `batchy`; every reference below is now `away`.

Status: design agreed in discussion, not yet implemented.

---

## Amendments from v1
- Status line `remaining work = yes|no [count=N]` is printed by EVERY run (dry and real) and parsed with a count-optional regex; runs are NOT re-probed after the fact; killed run prints no line and is stall-neutral; 3 consecutive cap-kills mark a job stalled; canonical Makefile pattern evaluates count AFTER recipe work.
- Tick-all is a long-lived supervisor for the logon session (logon to logoff, or until the queue is empty or a stop condition is hit), holding `jobs.lock` only around state mutations; a second instance refuses with `already running (pid N)`.
- Added the `blocked` state for unreachable folder or make (consumes no stall ticks, not failed).
- Battery hysteresis: start >=35%, stop <30%, charging exempt, two consecutive low readings, unknown 255 = no restriction.
- `SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED)` during runs.
- Task creation via `schtasks /Create /XML`, read-merge-write never blind `/F`, UTF-16LE, triggers logon + repeat every 15 minutes (`ONIDLE` dropped), `WakeToRun=true`, `Hidden=true`, `ExecutionTimeLimit=PT0S`, `StartWhenAvailable=true`, `MultipleInstancesPolicy=IgnoreNew`, `DisallowStartIfOnBatteries=false`, `StopIfGoingOnBatteries=false`, task name `away-tick-<username>`.
- Dropped separate `make -n <target>` check; variable discovery via `make -pq` (never bare `-p`) with a file-regex fallback.
- Long paths WARN not reject.
- Kill via Windows Job Object (`KILL_ON_JOB_CLOSE`, `TerminateJobObject`) with a `taskkill /T /F` fallback verifying PID + creation time; `killed_by` tracked in job record, never inferred from exit codes.
- Commands added: `away stop`, `away logs`, `away list --json`; exit codes 0/1/2/3/130.
- UI jobs and low-level input hooks marked `v1.1, spike-gated`: built only after a spike proves injection works on a locked/idle desktop, else deferred; v1 uses `GetLastInputInfo` + 5-minute grace for CPU jobs.
- Fixed stray `Batchy` references.

---

## 1. Purpose

`away` is a Windows CLI written in Go. The user runs it in a folder that contains a Makefile, passes a make target and parameters, and away:

1. Verifies that the job has remaining work and can be probed safely.
2. Accepts the job (stores it) or rejects it with a reason.
3. Runs accepted jobs unattended later, when the machine is idle, on AC power or above the battery floor, and not while the user is actively working.
4. Stops and removes work automatically when it is done, stalled, blocked, or unsafe to continue.

away does not know what a job does. It only knows the probe contract (section 4) and the run contract (section 5).

---

## 2. Platform and scope

- Windows 11, primary target. Built with Go, single binary `away.exe`.
- Runs as the logged-on user. No Windows service, no supervisor process.
- Commands are invoked from PowerShell.
- GNU make (Git Bash / Git for Windows distribution) is required on PATH. Invoked directly without shell wrappers.

---

## 3. Commands

```
away <target> [VAR=value ...]      same as: away add <target> [VAR=value ...]
away add [--ui] [--max-run <duration>] <target> [VAR=value ...]
away list [active|done|rejected|cancelled|failed|stalled|blocked]   (default: all, grouped)
away status
away enable
away disable
away cancel <id>
away cancel <dir> <target>
away cancel -i [-t <duration>]
away resume <id>
away prune [--older-than <duration>] [--dry-run]
away stop
away logs <id>
away list --json
away tick-all                       (internal, called by the scheduled task)
```

Rules:
- The first argument is a subcommand if it is one of: `add`, `list`, `status`, `enable`, `disable`, `cancel`, `resume`, `prune`, `stop`, `logs`, `tick-all`. Otherwise it is a make target and away treats the invocation as `add`.
- Exit codes: `0` (success), `1` (rejected / failed / no match), `2` (usage error), `3` (timeout / interactive prompt timeout / probe timeout), `130` (Ctrl-C).

### 3.1 Duration parsing
Units: `s` (seconds), `m` (minutes), `h` (hours), `d` (days), `w` (weeks), `mo` (30 days fixed), `y` (365 days). Combined forms allowed (e.g. `1h30m`).

### 3.2 Interactive cancel (`cancel -i`)
- Lists cancellable jobs (`active`, `stalled`, `failed`), numbered.
- Selection syntax: commas, spaces, inclusive ranges (`1-4`, `20-10`).
- Timeout defaults to 180 seconds or `-t <duration>`. Non-TTY stdin exits immediately with error.

---

## 4. Admission: `away add`

### 4.1 Job identity
- Normalized folder: absolute, cleaned path, case-folded.
- Stored vars: user vars normalized to Makefile spelling, sorted by name. `DRY` is never stored.
- Job id: first 6 hex characters of SHA-256 over `normalizedDir + "\n" + target + "\n" + sortedVars`. Extended on collision.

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

### 4.4 Probe
Command, run in job folder:
```
make <target> <normalized vars> DRY=1
```
- Timeout: 5 minutes total. Progress markers at 20s and 60s.
- Output parsed for `(?im)^\s*remaining work\s*=\s*(yes|no)\s*(?:,\s*count\s*=\s*(\d+))?\s*$`.
- Snapshot tripwire: directory mtimes and file count before/after probe (excluding Makefile set and sync artefacts) to catch accidental dry-run writes.

---

## 5. Run contract

- Real run: `make <target> <normalized vars>` in job folder (without `DRY`). Captured environment, stripped make variables (`MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, etc.).
- Target must be resumable and idempotent.
- Per-run cap: default 20 minutes (`--max-run <duration>`, `0` = no cap).
- Exit status recorded. Killed runs are tracked via `killed_by` (`cap`, `battery`, `activity`, `cancel`, `timeout`).

---

## 6. Job lifecycle and Supervisor

### 6.1 States
- `active`: accepted, has remaining work.
- `blocked`: unreachable folder or make binary at tick time (consumes no stall ticks, not failed).
- `done`: probe reported `remaining work=no`.
- `stalled`: count has not decreased for 3 consecutive ticks, or 3 consecutive cap-kills.
- `failed`: run exited nonzero, or 3 consecutive infra errors.
- `cancelled`: user cancelled.
- `rejected`: failed admission.

### 6.2 Supervisor (`tick-all`)
- Long-lived supervisor, not a one-shot pass: `tick-all` is started by the scheduled task at logon and lives for the logon session, logon to logoff, working the queue (take a runnable job, run it, update state, continue).
- Exits when the queue is empty (no runnable jobs and nothing left to work in this session) or when a stop condition is hit (`away stop`, `away disable`, a fatal store error). The task's 15-minute repeat starts a fresh supervisor after an exit, so a job added later is picked up within one trigger interval; while one runs, `IgnoreNew` leaves it alone.
- Holds `jobs.lock` only around state mutations; each run holds its own per-job lock.
- A second concurrent `tick-all` instance fails immediately with `already running (pid N)`.

---

## 7. Power, sleep, and idle

### 7.1 Battery hysteresis
- On AC power: no restrictions.
- On battery:
  - Start new run only if battery >=35% and discharging.
  - Stop running job if battery drops <30% with 2 consecutive low readings (10s apart).
  - Charging exempts percent rules. Unknown status (255) bypasses restrictions with a warning.

### 7.2 Sleep and wake
- Queries AC/DC standby idle and lid action. Warns if sleep is enabled. Wake-to-run configured via Task Scheduler.

### 7.3 Input idle and activity tracking (v1 vs v1.1)
- **v1 (Core):** Uses `GetLastInputInfo` with a 10-minute idle threshold and 5-minute activity-run grace.
- **v1.1 (Spike-gated):** Low-level hooks (`WH_KEYBOARD_LL`, `WH_MOUSE_LL`) and UI jobs (`--ui`) are built *only* after a spike proves injection works on a locked/idle desktop; otherwise deferred.

### 7.4 Stay-awake state
- Sets `SetThreadExecutionState(ES_CONTINUOUS | ES_SYSTEM_REQUIRED)` for the duration of each run.

---

## 8. Scheduling (`away enable` / `away disable`)

- Managed via Windows Scheduled Task: `away-tick-<username>`.
- Created via `schtasks /Create /XML` (UTF-16LE, read-merge-write never blind `/F`).
- Triggers: User logon and periodic repeat every 15 minutes (`ONIDLE` dropped).
- Settings: `WakeToRun=true`, `Hidden=true`, `ExecutionTimeLimit=PT0S`, `StartWhenAvailable=true`, `MultipleInstancesPolicy=IgnoreNew`, `DisallowStartIfOnBatteries=false`, `StopIfGoingOnBatteries=false`.

---

## 9. Process handling and Kill

- Runs spawned inside a Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, `TerminateJobObject`).
- Fallback: `taskkill /T /F /PID <pid>` verifying PID and creation time.
- `killed_by` is recorded explicitly in job record, never inferred from exit codes.

---

## 10. State, Logging, and Commands Extension

- State files stored in `%LOCALAPPDATA%\away\`.
- Commands: `away stop`, `away logs <id>`, `away list --json`.
- Atomic `jobs.json` writes with `.bak` backup, quarantine for corruption, and 5 x 500ms retry on rename.
- Rotated logging in `away.log`.

---

## 12. Verification before relying on the design

These must pass before the feature set is considered working. Items 1–3 and 6 are owner-gated spikes: do not run them without the owner's go-ahead, since they launch processes, take over input, and use the owner's own keyboard and desktop.

1. **Injected flag, keyboard (owner-gated spike).** A test AHK script sends a key with SendInput, SendEvent, and SendPlay. away's keyboard hook (or a standalone logger built for the test) records the injected flag for each. Confirm which modes set `LLKHF_INJECTED` (0x10). This gates the v1.1 hook work.
2. **Injected flag, mouse (owner-gated spike).** Same test with a click. Confirm `LLMHF_INJECTED` (0x01): the decoder is unit-tested, the live bit is confirmed here.
3. **Hook interaction (owner-gated spike).** Run an AHK SendInput sequence while away's hook is installed, and compare key ordering and completeness with the hook uninstalled.
4. **Probe contract.** A dummy Makefile with a `DRY` branch that prints `remaining work = yes`, `remaining work = no`, a `remaining work = yes, count=N` line, a missing line, a slow branch for the timeout path, and a branch that writes a file (the snapshot tripwire must fire). The canonical pattern computes the count after the recipe work, in both the DRY and the real branch.
5. **Process kill.** A target that spawns a child process which sleeps. Confirm the whole tree is killed on cap, on `away stop`, and on cancel; confirm the `taskkill /T /F` fallback verifies PID and creation time, and that `killed_by` is recorded as `cap`, `battery`, `activity`, `cancel`, or `timeout` and never inferred from the exit code.
6. **Activity grace (owner-gated spike).** With real hardware input: under 5 minutes of input followed by leaving does not stop a job; over 5 minutes does. In v1 the detector is `GetLastInputInfo` plus a 5-minute grace; once the hooks land, injected input must not count as activity.
7. **Battery hysteresis.** Simulate battery levels (abstracted behind an interface in code) at 29, 30, 34, 35, and 36 percent: a new run starts only at >=35% while discharging; a running job stops below 30% after two consecutive low readings 10 s apart; charging exempts the percent rules; unknown status 255 bypasses them with a warning.
8. **Status line and stall guard.** Killed runs print no status line and are stall-neutral; 3 consecutive cap-kills mark the job `stalled`; a missing line or a count-less line degrades the guard instead of failing the tick; the count is read after the work, never before.
9. **Scheduling.** `enable` creates `away-tick-<username>` through `schtasks /Create /XML` with a logon trigger plus a 15-minute repeat (no `ONIDLE`) and the section 8 settings; a re-run of `enable` merges the existing XML and preserves `WakeToRun` instead of using blind `/F`; the file is UTF-16LE; `disable` disables the task; `status` reports task state, last and next run time, active job count, battery and sleep warnings, and whether wake-to-run is set (where detectable).
10. **Blocked state and long paths.** An unreachable folder or a missing make at tick time yields `blocked`, consumes no stall ticks, and is not `failed`; a folder or output path of 260 or more UTF-16 units warns at `add` and is not rejected.
11. **Cancel interaction.** `cancel -i` with selections `1 2 3 4`, `1,2,3,4`, `1-4`, `2,3 10-20 40 50`, and reversed `20-10`; the timeout path with `-t 5s`.
12. **Store durability.** Atomic `jobs.json` writes with `.bak`, quarantine and restore of a corrupt store, the 5 x 500ms rename retry, and stale-lock reaping (PID plus heartbeat).

---

## 13. Open questions (all answered)

Every question from v1 is decided. The decision column is the contract; the numbers are kept so older notes still resolve.

| # | Question | Decision |
|---|---|---|
| 1 | Make environment on Windows: Git Bash, MSYS2, or WSL | Git Bash GNU make: `make.exe` resolved at `add`, recipes run in the POSIX shell Git ships |
| 2 | `mo` duration: 30 days or calendar months | 30 days fixed; zero and negative durations rejected; `--max-run 0` means no cap |
| 3 | Activity-run gap: 60 seconds? | Yes, 60 seconds, as a named constant |
| 4 | Mouse injected flag: `LLMHF_INJECTED` and its bit | `LLMHF_INJECTED` (0x01); the decoder is unit-tested, the live flag confirmed in the spike (section 12, items 1–3) |
| 5 | Output-modification check in the probe: include? | Include, as a snapshot tripwire (directory mtimes and file count, `.git` included, OS and sync artefacts excluded); a tripwire, not a guarantee |
| 6 | `--max-run` flag in `add`? | Include it: flags before the target, default 20m, `0` = no cap |
| 7 | Prune default age | 30 days, terminal states only, age measured from the terminal-state time, with `--dry-run` |
| 8 | Long-path check: reject or warn? | Warn, do not reject |
| 9 | Should `ui` also block non-UI jobs from running concurrently? | No: one run at a time in v1; `ui.lock` serializes UI jobs only |
| 10 | Tick lifetime: one short pass or a long-lived supervisor? | Long-lived supervisor for the logon session (section 6.2), logon to logoff or until the queue is empty or a stop condition is hit; a second instance refuses with `already running (pid N)` |
| 11 | UI jobs and low-level hooks: v1 or later? | Spike-gated: built after the core slice, deferred to v1.1 if the spike fails; v1 uses `GetLastInputInfo` plus the 5-minute grace |
| 12 | Task trigger and name: `ONIDLE` or periodic, and which name? | Logon plus a 15-minute repeat, `ONIDLE` dropped, task name `away-tick-<username>` |

---

## 14. Build order

The process runner comes before the probe, because the probe is a runner run in `DRY` mode. Task XML lands with scheduling, and the spike-gated UI work is last.

1. Job store: `jobs.json`, schema version, atomic writes with `.bak`, quarantine and restore, cross-process locks (`LockFileEx` or a named mutex) with a stale rule, id hashing, path normalization.
2. Makefile variable scanning and normalization (`make -pq`, file-regex fallback, never bare `-p`).
3. Process runner core: Windows Job Object with `KILL_ON_JOB_CLOSE`, `TerminateJobObject`, the `taskkill /T /F` fallback with PID and creation-time verification, `killed_by`, `WaitDelay`, and `SetThreadExecutionState` for the duration of a run.
4. Probe on top of the runner: `DRY=1` run, 5-minute timeout with progress markers, status-line parse with optional count, snapshot tripwire.
5. `add` and `list`, with admission rules, rejection reasons, and the long-path warning.
6. `tick-all`: the run loop, `count` read after the work, the stall guard (3 ticks without a decrease, 3 consecutive cap-kills), state transitions including `blocked`, without power or input checks yet.
7. Scheduled task management through XML: `enable`, `disable`, `status` (read-merge-write, UTF-16LE, never blind `/F`).
8. Power checks: battery hysteresis 35/30 with the two-reading rule, sleep and wake warnings.
9. CLI extensions and parsers: `stop`, `logs`, `list --json`, `cancel -i` with the selection parser, the duration parser, `resume`, `prune`.
10. Automated verification from section 12 (items 4, 5, 7–12).
11. Spike-gated last: input hooks (`WH_KEYBOARD_LL`, `WH_MOUSE_LL`, injected filtering, activity grace) and UI jobs (`--ui`, `ui.lock`) only after the W0 spike proves injection works on a locked/idle desktop; otherwise deferred to v1.1.
