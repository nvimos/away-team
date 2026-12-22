# Away Team — Progress Record

**PM-only writer.** One record for phase, decisions, streams, tests and open questions. Reviewers
write only their own review file. Seeded 2026-12-12 from the stage-0 planning by the DeepSeek session
at the owner's request; the PM session extends it from here.

**Status:** build phase, waves A–D merged into main (foundation, exec runner, cli vertical
slice, sched/tick/log — each built, cross-model reviewed, fixed, PM-verified). Harness e2e
is fully green (add/probe/tick/status/cancel, exit 0). Wave E (real power/idle sources,
gate wiring) in progress on `PR-io`. Hooks/UI remain v1.1 spike-gated (Q3–Q5 owner-gated
live tests in `tool/probe/CHECKLISTS.md`). Remaining to `v1-multi-culti`: wave E review+fix,
reviewer pass over minors F10–F16 backlog, owner's §12 verification runs. Working rules
for all sessions: see `CLAUDE.md`.

**Housekeeping rule (owner, 2026-12-12):** this file stays current. Completed tasks (delegation
rows, decisions fully landed) are removed once they are more than ~7–14 days old; anything
unfinished stays regardless of age. History is recoverable from `git log`, not kept here.

**Tagging plan (owner, 2026-12-12):** tag `initial-prompt` marks the planning phase
(applied to `a43ef6a`). Tag `v1-multi-culti` marks the first working build produced by the
multi-agent process — applied when the vertical slice passes the seat-of-the-user e2e and the
owner accepts it.

---

## 1. Phase and gates

| Stage | What | Owner | State |
|---|---|---|---|
| 0a | Spec written, three spec reviews collected | owner + reviewers | done |
| 0b | Brief v1 → v2 after reviews | PM | done (v2) |
| 0c | Owner's final go | owner | **waiting** |
| W0 | Spike: sleep/wake lock, Job Object kill, hook lifetime, injected flags | PM + 1 agent | blocked on go |
| 1 | Freeze `internal/job` + interfaces (after W0) | PM | blocked |
| 2 | Foundation: paths, Makefile scan, store, ids | Agent A | blocked |
| 3 | Execution: probe, runner, process tree | Agent B | blocked |
| 4 | CLI core + vertical slice (dummy Makefile e2e) | Agent C | blocked |
| 5 | Tick loop, scheduler XML, power | Agent D | blocked |
| 6 | Input hooks + UI jobs (gated on W0e) | Agent E | blocked |
| R | Fresh-model review of each wave | Reviewer R | blocked |

---

## 2. Artifacts

| File | What | Writer |
|---|---|---|
| `away-spec.md` | binding specification | owner |
| `.archive/away-spec.gemini-3-flash-preview#google.2026-12-12_1026.md` | spec review | reviewer |
| `.archive/away-spec.mistral.2026-12-12_0945.md` | spec review | reviewer |
| `.archive/away-spec.deepseek-v4.1-flash-free#opencode.2026-12-12_1032.md` | spec review | reviewer |
| `initial-prompt.md` | implementation brief **v2** (supersedes v1) | PM |
| `.archive/initial-prompt.gemini-3-flash-preview#google.2026-12-12_1049.md` | brief review (v1) | reviewer |
| `.archive/initial-prompts.gemini-flash-latest.2026-12-12_1048.md` | brief review (v1) | reviewer |
| `.archive/initial-prompts.muse-ember-1.1-free.2026-12-12_1047.md` | brief review (v1) | reviewer |
| `.archive/initial-prompts.deepseek-v4.1-flash-free.2026-12-12_1051.md` | brief review (v1) | reviewer |
| `*.claude-sonnet-5-5#anthropic.2026-12-12_1056.md` (4 files) | record reviews of spec, brief v2, board, progress | reviewer |
| `agent-swarm.md` | board: roster, claims, interface log, handoffs, working rules | PM |
| `progress.md` | this file | PM |
| `nvimos-meta/openspec/changes/away-team/` | proposal + tasks | PM |
| `nvimos-meta/backlog/tasks/task-312 …` | backlog task | PM |

Naming rule from here on: `<document>.<agent-tag>.<YYYY-MM-DD_HHMM>.md`; superseded files move to
`.archive/`.

---

## 3. Decision log

> **Do not cite this table by D-number.** The normative ids are the brief's D1–D14
> (`initial-prompt.md` §2.2). The ids below are legacy local aliases from the first seed; several
> mean something different from the brief's same-numbered decision (e.g. local D3 = snapshot, brief
> D3 = tick session pass). The row text is authoritative. Pending v3 items are D16–D28 and are cited
> by those ids.

### 3.1 Spec OPEN questions

| Id | Decision | Source |
|---|---|---|
| OPEN-1 | Git Bash GNU make, resolved `make.exe`, recipes POSIX-shell | all reviews |
| OPEN-2 | `mo` = 30 days; zero/negative rejected; `--max-run 0` = no cap | all reviews |
| OPEN-3 | Activity gap 60 s, named constant | all reviews |
| OPEN-4 | Keyboard 0x10/0x02, mouse 0x01/0x02; decoder unit-tested, live spike | Gemini/Mistral/DeepSeek |
| OPEN-5 | Probe snapshot = dir mtimes + count; include `.git`; exclude OS/sync artefacts; tripwire | Mistral/DeepSeek/Muse |
| OPEN-6 | `--max-run` included, flags before target, default 20m | all |
| OPEN-7 | Prune 30 days, terminal states only, age from terminal state, `--dry-run` | Mistral/Muse |
| OPEN-8 | Long path: **warn**, do not reject (**spec amendment**, owner yes needed) | Mistral/DeepSeek/Muse |
| OPEN-9 | One run at a time in v1; `ui.lock` serializes UI only | DeepSeek/Muse |

### 3.2 Decisions the reviews forced

| Id | Decision | Status |
|---|---|---|
| D1 | Status line on every run: `remaining work = yes\|no [count=N]`; killed runs stall-neutral; optional count degrades the guard | **OWNER confirmed 2026-12-12:** yes — the status line is part of the job contract |
| D2 | Task name | PM (owner delegated): plain `away-tick`; if the name is taken (second Windows account), `enable` appends the username |
| D3 | Snapshot tripwire, not a guarantee; out-of-tree writes documented as invisible | accepted |
| D4 | `jobs.lock` only around state mutations; per-job lock for runs; one stale rule (PID + heartbeat); crash markers `running_since`/`run_pid` | accepted |
| D5 | Battery: start ≥35%, stop <30%, charging exempt, two consecutive low readings, 255 = no restriction | accepted |
| D6 | `SetThreadExecutionState(ES_CONTINUOUS\|ES_SYSTEM_REQUIRED)` during runs, no display required | accepted |
| D7 | Capture `PATH` and resolved `make.exe` at `add`; strip `MAKEFLAGS`/`MFLAGS`/`MAKELEVEL` | accepted |
| D8 | UI jobs + hooks spike-gated; if the spike fails, defer to v1.1 and use `GetLastInputInfo` + 5-min grace for CPU jobs | **owner-decided 2026-12-12:** spike-gated after core slice (muse-ember session, owner's answers) |
| D9 | Windows Job Object kill; `taskkill /T` fallback with PID+creation-time verification | accepted |
| D11 | tick lifetime | **OWNER (2026-12-12): long-lived** — one `tick-all` process per idle window, runs jobs back to back so it can observe the keyboard and enforce the grace; exits when the queue is empty or the user is back. Not a Windows service, not a resident daemon. Second concurrent instance refuses with "already running (pid N)". Supersedes the earlier "session pass" decision (v1.1 note retired; owner chose long-lived now). |
| D29 | Scheduler interface | **OWNER (2026-12-12): no XML files** — away talks to Task Scheduler through PowerShell cmdlets (`Register-ScheduledTask` / `Get-ScheduledTask` / `Enable-ScheduledTask` / `Disable-ScheduledTask`, which accept multiple triggers and settings natively). XML exists nowhere in away; Task Scheduler's own storage is its business. Supersedes the XML parts of D18/D19 (the *settings* they protect — battery flags, `ExecutionTimeLimit=PT0S`, `StartWhenAvailable`, `WakeToRun`, `IgnoreNew` — must still be set explicitly via cmdlet parameters). |
| D30 | Portability scope | **OWNER (2026-12-12): away will run on several systems, not only Windows** — the core (store, probe, runner, CLI, duration/selection parsing) stays OS-agnostic behind interfaces from day one; Windows-specific bits (hooks, job objects, power, scheduler) live behind platform adapters. Warn-only long-path behaviour needs a Windows test. |
| D31 | Spec §5.1 canonical pattern stale on make >= 4.4.1 | **PM (2026-12-12, from harness review H3, proven by `TestStaleCountPatternIsStale`):** recursive-`=` single-invocation pattern reports the parse-time (pre-work) count on GNU Make 4.4.1; canonical pattern is now the sub-make form (`@$(MAKE) -s remaining`). Spec §5.1 amended; user Makefile docs must show the sub-make form. |
| D32 | Fake-idle test seam frozen | **PM (2026-12-12, from harness review H8):** the e2e tick path sets `AWAY_FAKE_IDLE=1`; when set, away's `IdleSource` reports idle regardless of real input. Documented as a test-only seam; production code ignores it unless the env var is present. `add` prints the job id as the last line (bare id). |
| D33 | `RunOutcome` unknown-status semantics | **PM (2026-12-12, from exec review F3):** frozen contract unchanged. The tick loop treats a run whose status line is missing/unparseable (`Remaining == "unknown"`) as **uninformative**: `last_count` untouched, stall-neutral, same as a killed run. `StatusYes` is true only for an explicit `yes`. The probe lane must use `runner.Run` directly with the wider §4.4 regex (both `[count=N]` and `, count=N`), not the adapter. |
| D34 | Task-scheduler cmdlet parameter names | **PM (2026-12-12, from sched review F1, empirically verified on PS 5.1):** settings go through `New-ScheduledTaskSettingsSet` with `-AllowStartIfOnBatteries`, `-DontStopIfGoingOnBatteries`, `-MultipleInstances IgnoreNew`, `-WakeToRun`, `-StartWhenAvailable`; the XML/CIM names (`DisallowStartIfOnBatteries` etc.) are NOT cmdlet parameters. Spec §8 amended. Re-register must preserve the user's WakeToRun. |
| D35 | Long-lived tick + fail-closed gates + count seeding | **PM (2026-12-12, from sched review F2/F3 + baseline-run finding):** (a) tick-all is the D11 long-lived supervisor: loops, re-loads jobs, exits when the queue is empty, backs off under cancellation — the one-shot pass is wrong. (b) Production CLI must wire fail-closed idle/power placeholders (zero-time LastRealInput = fail-closed per frozen contract) and log `gate_unwired` loudly until wave E. (c) `add` seeds `last_count` from the probe's count so counted and count-less jobs stall on the same run count; probe count must be kept, not discarded. |
| D36 | **OWNER (2026-12-12): `away add` accepts arbitrary `VAR=value` command-line variables** — no Makefile-defined-only restriction; "we can't assume the default is always right". Vars stored verbatim, passed to make at run time. Supersedes the Makefile-defined check in add admission. |
| D37 | **OWNER (2026-12-12): `add` never runs the job target.** The point is to schedule; the status line only prints after a batch completes and cannot be awaited at add. Admission = make `-pq` discovery confirms the target exists. Count seeding: if a variable-free `remaining` polling make target exists, run it (cheap, no batch work) and seed `last_count`; otherwise the job is count-less. Run output is parsed for the status line after runs; the polling target serves on-demand progress. Supersedes the D35c probe-run seeding mechanism. |
| D38 | **OWNER (2026-12-12): no-progress loop detector.** A job whose runs have zero effect must not loop forever. Signal: hash each run's (stdout) output; when the hash is identical N times in a row (N=3, same constant family as D26's cap-loop) AND the job never reports `remaining work = no` AND the count (when present) never decreases, mark the job `stalled` with reason `no-progress` and stop scheduling it (owner re-enables after fixing the target — e.g. adding the `wet=1` the target now requires). Count-unchanged alone is not enough (a legitimately blocked job can hold a count); the combination identical-output + no completion + no count movement is. |
| D39 | **OWNER (2026-12-12): CLI flag rename `--max-run` → `--timeout <N(h|m|s)>`.** Storage field stays `MaxRun` (frozen internal/job contract); the dur parser keeps its full unit set (s/m/h plus d/w/mo and combined forms) — the help documents the common `N(h|m|s)` shape. Also: `away list` group headers are now `active:1` (single token, no parentheses). |
| D40 | **OWNER (2026-12-12): `away remove` — the opposite of add.** Deletes job records from the store filtered by state: `--rejected`, `--cancelled`, `--active`, `--all`. Without a state flag it refuses (usage error), so removing active jobs is always deliberate. Overlaps with `prune` (age-based terminal-state cleanup): prune stays, remove is the immediate by-state counterpart. |
| D41 | **OWNER (2026-12-12): `away list` color-codes the dir value** (the text after `dir=`) so jobs from the same folder are visually grouped: pick the color by hashing the dir string. Degradation ladder: truecolor/256 if the terminal supports it, else 16 colors, else a monochrome alternating attribute (bold/reverse by hash). Respect `NO_COLOR`. Windows Terminal (WT_SESSION) counts as ANSI-capable. |
| D42 | **OWNER (2026-12-13): `active` is ambiguous — split it at the display/CLI layer.** The store keeps its frozen states; `away list` shows `running` (active + RunningSince crash marker set) and `scheduled` (active, no marker) instead of `active`. `away remove` gains `--running` and `--scheduled`; `--active` remains as the both-states selector; `--all` unchanged. internal/job is NOT edited — the split is derived, not stored. |
| D43 | **OWNER (2026-12-13): `away list -v` (verbose).** Adds a stats block per job: last run time, last run duration and outcome (from away.log `run_start`/`run_end` lines — parse the retained rotated logs, state a rotation caveat, never invent data), killed_by when set, last error, remaining-work count and its movement (last_count vs current `remaining` reading where cheap), stall ticks, consecutive timeouts, job age (created), finished-at for terminal states. Keep the default listing unchanged; `-v` is per-job extra lines under each entry. `--json` gains the same derived fields as JSON. internal/job is NOT edited — everything is derived from existing fields plus the log. |
| D12 | Network/removable drive unreachable at tick = defer/blocked, not `failed` | accepted |
| D13 | Log rotation; `tick start/end`; decision context (battery/idle/sleep); per-run capped output | accepted |
| D14 | UTC in storage, local in display; monotonic deadlines for caps | accepted |
| D15 | Single shared hash input `dir + "\n" + target + "\n" + sortedVars`; idempotent re-add returns the existing id | accepted |

### 3.3 Review round-up (v1 brief)

| Reviewer | Model | Verdict | Must-fix it raised |
|---|---|---|---|
| Muse Ember | `opencode/muse-ember-1.1-free` | ready with changes | crash recovery, lock scope, stay-awake, battery hysteresis, UI deferral, observability |
| Gemini Flash | `google/gemini-flash-latest` | ready with changes | count source, lock scope, freeze interfaces, env capture, prune terminal-only |
| Gemini 3 Flash | `google/gemini-3-flash-preview` | not self-contained | count source, env mismatch, job objects, task XML, tick lifetime, interfaces |
| DeepSeek | `opencode/deepseek-v4.1-flash-free` | **not ready** | same four blockers + lock primitive, log/dur/tick packages, task XML UTF-16, battery/task defaults, `finished` timestamp, RDP injected-input caveat |
| Claude Sonnet 5.5 | `*.claude-sonnet-5-5#anthropic.2026-12-12_1056.md` | ready with changes | `make -p` runs the Makefile; D3 tick contradiction; cap-run repeat; count computed before work; `omitempty` on `time.Time`; stale review names; phantom config-file rule; W0 blocks too much |

All must-fix items are folded into brief v2 except the owner decisions D1 and D8. The DeepSeek
verdict is the strictest; its extra findings are tracked as D16–D24 below and must be closed in v3
before stage 1. Sonnet's are D25–D28.

### 3.4 Extra findings to close in brief v3

| Id | Finding | Fix |
|---|---|---|
| D16 | Cross-process lock primitive unspecified; `O_CREATE\|O_EXCL` files leak on crash and wedge the queue | `LockFileEx` (via `golang.org/x/sys/windows`) or named mutexes; stale rule for every lock |
| D17 | Logging owned by D (merged last) but needed by A/B/C/E; duration parser owned by C but needed by B (merged earlier) | PM freezes `internal/log`, `internal/dur` and `internal/tick` before delegation |
| D18 | `schtasks /F` clobbers the user's `WakeToRun`; task XML must be read-merge-written; XML is UTF-16LE | Merge, never blind `/F`; write UTF-16LE; tests assert the XML |
| D19 | Task Scheduler defaults `StopIfGoingOnBatteries=true` kill the session on unplug, and `ExecutionTimeLimit` defaults to 72 h | Set both explicitly in XML; `StartWhenAvailable=true` |
| D20 | `prune` by `created` deletes a job that failed yesterday; no `finished` timestamp | Add `Finished time.Time`; age from terminal-state time |
| D21 | `MaxRun string` forces the runner to re-parse; `len()` vs UTF-16 for MAX_PATH; `make -pn` vs regex scanner; includes rejected | One duration type; `≥260` UTF-16 units; `make -pn` baseline with regex fast path |
| D22 | `taskkill /T` PID reuse and re-parenting; `exec.CommandContext` kills only the direct child; `ErrWaitDelay` on a legitimate kill | Job Object primary; verify PID+creation time in the fallback; ignore `ErrWaitDelay` when we killed it |
| D23 | RDP, pen/touch, on-screen keyboard and some touchpad drivers set the injected bit, so an RDP user is counted idle | Document; treat a sustained non-away injected stream as activity (open design point) |
| D24 | `HIBERNATEIDLE` not queried; localized `powercfg`/`schtasks` output; `BatteryLifePercent=255`; low-level hook timeout is 300 ms and unhooks silently | Query hibernate; parse GUID/value lines or the registry; 255 = no restriction; watchdog reinstall of the hook |
| D25 | Brief D14 `make -p` **runs the Makefile** (prints DB, then builds the default target) — `add` could execute real work; also `-n` still runs `$(shell …)`, `$(MAKE)`, `+` lines (Sonnet review of brief v2, must-fix 1) | Discovery via `make -pq` / `make -pn <target>` only, inside the probe tripwire; never bare `-p` |
| D26 | Killed-for-cap runs are stall-neutral (D1), so a job that always hits the cap repeats forever (Sonnet must-fix 3; also its spec-review point 4) | Add `consecutive_timeouts`; at N (suggest 3) → `stalled` with reason `cap-loop`. PM to confirm N at freeze |
| D27 | Status-line example computes `PENDING` before the recipe runs, so `count=` is stale after real work (Sonnet must-fix 4, tested) | Canonical pattern recomputes the count **after** the work, in both DRY and real branches |
| D28 | `omitempty` on `time.Time` is a no-op; Go 1.23 → use `*time.Time` (Sonnet should-fix) | Fix in the frozen `internal/job` contract |
| D44 | Owner (2026-12-13): a job must be runnable on demand by id | `away run <id>`, spec §3: foreground, no idle or battery gate, takes the `tick-all` lock. Merged in `71842ea` |
| D45 | Owner (2026-12-13): pasted make invocations schedule without hand-editing | A literal leading `make`/`gmake` first argument is stripped and the rest routed as if typed directly (`away make away-resume wet=1`, `away gmake list`); `away add make foo` untouched. Commit `af7f62b` |
| D46 | Owner (2026-12-13): the bare listing's dir is implied; show only relevant vars | One-liners are `away add <target>` (the old `away add . <target>` was stale — add takes no dir since D36 and would parse `.` as the target). Vars column shows only the `?=` knobs each target actually references (`makefile.TargetKnobs`: `$(N)`/`${N}` refs + target-specific assignments in the target's own rule text; no includes, no dep following). Commits `230659a`, `7703047` |
| D47 | Owner (2026-12-13): per-command `--help`, main help slimmed | `--help`/`-h` is a general flag on every subcommand; detailed help per command (`commandHelp` map), others answer `no more help for "<cmd>"` (exit 0). `remove`'s detail block moved out of the main help to a one-line pointer. Commits `126f6c5`, `022d5d3` |
| D48 | Owner (2026-12-13): list item colons align with the section headers | Item key column indented so the colons sit at the widest group header's colon column (`scheduled:`). Shorter headers stay left of it — items align under one column, anchored on the widest header. Commit `d3d28de` |
| D49 | Owner (2026-12-13): the single-run lock is per project, not machine-wide | `internal/runlock` derives a lock name from the job folder; `away run` and the tick supervisor's pick (`tick.runOne`, skips a busy folder with a `run_busy` log; `Options.HoldsFolderLock` keeps RunOne self-consistent) take it. Unrelated folders run concurrently. Commit `4628112` |
| D50 | Owner (2026-12-13): `away run` must not hold the shell | Background by default: detached self re-exec (`AWAY_RUN_CHILD` marker), exit 0 with child pid; `--wait` keeps blocking. The folder lock is probed before backgrounding so a busy folder refuses synchronously (commit `4153b8a`). Supersedes D44's foreground/tick-lock behaviour |
| D51 | Owner (2026-12-13): busy messages must name the holder | The LockFileEx-held lock file is unreadable by design, so each acquirer also writes a readable `<name>.lock.pid` sidecar (removed on release); `holderPID` reads it and liveness-checks the pid (crash-stale sidecar → "unknown"). Commit `c411415` |
| D52 | Owner (2026-12-13): the default per-run cap is 3 hours | `defaultMaxRunSeconds`; initial setting, to be refined. Jobs already added keep their stored cap. **Superseded by D57** (OP 2026-12-14): the 3h value was temporary |
| D53 | Owner (2026-12-13): help stacks, in three levels | `-h` bare bones, `-hh` all commands except completion, `-hhh` every section with notes and exit codes; `-v` counts as one more `h`. `away <section> -h` / `-hh` expands one section only, one level deeper than the main help. No side-by-side columns, no repeated sections. `internal/cli/help.go`, spec §3 |
| D55 | Owner (2026-12-13): `stop` vs `terminate` scope | `away stop <id>` takes a job id and signals only the away process running that job; `away terminate` takes no id and signals every running away process (this user/state dir). `stop` without an id is a usage error. Supersedes the terminate proposal reconciliation bullet "`terminate` covers what `away stop` was meant for". Spec §3 `away stop` line amended at TASK-317 implementation. (D54 is the sched-logs decision landing with that merge.) |
| D56 | OP (2026-12-14, audible-wizard round): terminate rulings, hooks spike, max-runtime | Five terminate rulings, recorded in the away-terminate proposal's "OP rulings" section: (1) `make install` briefly disables+re-enables the scheduled task around terminate rounds; (2) `aborts` counts deliberate stops only (terminate, Ctrl-C) — battery/activity/cap are routine suspensions with their own per-cause job counters (schema may grow; definitions section added); (3) Job Object tree kill lands in the terminate change; (4) abort exit codes split 130 (Ctrl-C) / 143 (terminate event, idle supervisor included), spec §3 codes become 0/1/2/3/130/143; (5) graceful shutdown deadline 33 s. Hooks spike Q3–Q5: build the LL-hook probe code (own lane; live checks stay PC-run). Resumable-agent max-runtime: per-task timeout at add time, stored with the job, overrides the global default; global default 45 min (D57), config-changeable |
| D57 | OP (2026-12-14): the default per-run cap is 45 minutes | D52's 3h was temporary. `defaultMaxRunSeconds` 3h → 45m; spec §5/§13, `away add --timeout` help and the default-cap tests updated in the same lane. Jobs already added keep their stored cap. Merged --no-ff as `d408990`, installed `v1.0.0-dev-gd408990`, PM smoke `max_run = 45m` |
| D58 | OP (2026-12-14): paid OpenCode Go only; strengths guide roles; Claude/ask-gemini ranked down | Spawns use only `opencode-go/*` models — no direct `deepseek/*`, `google/*`, `xai/*`, `github-copilot/*`, no free-tier `opencode/*`. The strengths list (`~/Notez26/roster-free.strengths.txt`, restated per model in `roster.md`) guides role choice: only strong builders build; review/second-opinion/reflection rotates among capable models with some randomness until refined. Claude subagents and `ask-gemini`/`ask-claude` shims ranked down to one-shot helpers. Free-tier quota history stays in the transcript but no longer gates spawns |
| D59 | PM (2026-12-14): frozen-contract amendment for TASK-317 (interface change, before fields land) | Additive `internal/job.Job` fields, schema stays 1 (an older binary's save drops them): `Aborts int`, `LastAbort *time.Time`, `LastAbortCause string`, plus per-cause routine-suspension counters `BatteryStops`, `ActivityStops`, `CapKills` (all with `omitempty` JSON tags). Writers that must merge all fields: `persistOutcome`'s explicit field list, the `applyOutcome` snapshot, and the revive/cancel resets in `add.go`/`cancel.go`. |
| D60 | (Project Director, 2026-12-16): `disable` also stops the tickers, not running targets | The supervisor finishes the run in flight and exits; `status`/`info` show the disabled and stopping state. Spec §6/§8; TASK-375. |
| D61 | (Project Director, 2026-12-16): 3 stall ticks stall the job; supersedes D38 | D38 required identical run output, which agent jobs never produce (job `3g` reached 564 stall ticks). Spec §6; TASK-376. |
| D62 | (Project Director, 2026-12-16): approve `away-spec-gaps`, `away-resume-kinds`, `away-loop-guard`; milestone release26 is active | Their tasks (TASK-377..386) carry milestone release26; `make away-sync` adds them to away-tasks.md. `away-prompt.md` rewritten: cheap start check, blocked marker `(blocked: ...)`, question once, report block in `doc-wip/away-last-run.md`. Evidence: 3g loop analysis (`%LOCALAPPDATA%\away\logs\trimmed\report.claude-opus-5-5.md`). |
| D63 | Agent's interpretation (2026-12-22), not a decision of the Project Director: interface change in `internal/job`, additive field `ShownDir`, schema stays 1 | TASK-380. `dir` is the resolved real folder (id, run lock, make's working directory); `shown_dir` is the path the user gave, stored only when it differs. An older binary's save drops it. |
| D64 | Agent's interpretation (2026-12-22), not a decision of the Project Director: the source of agent token use is a printed line `agent usage: in= out= [cost=]` | TASK-386, AC #1. Any agent can print it, away sums the lines into the run log's footer; `tool/agentlog` makes the line from OpenCode's JSON events. Spec §6. |

Open after D44:
- `TestRoutingSubcommands/empty` fails on `main`: it expects a bare `away` to exit 2, but `f4ffee4` makes it exit 0.
- `away contract` and `away completion` are proposals only (`nvimos-meta/openspec/changes/away-agent-tasks`, `away-completion`).
- Branch `PR-run-command` and worktree `../nvimos-away-team-run` are merged and can be removed.

---

## 4. Streams

| Stream | Model chain | Fork / branch | Commits | Tests + proof | Review | Merge |
|---|---|---|---|---|---|---|
| W0 spike | PM + 1 free model | `../nvimos-away-team-spike`, `PR-spike` | — | — | — | — |
| A foundation | see board §1 | `..-foundation`, `PR-foundation` | — | — | — | — |
| B execution | see board §1 | `..-exec`, `PR-exec` | — | — | — | — |
| C cli | see board §1 | `..-cli`, `PR-cli` | — | — | — | — |
| D sched | see board §1 | `..-sched`, `PR-sched` | — | — | — | — |
| E io | see board §1 | `..-io`, `PR-io` | — | — | — | — |

Merge order: foundation → exec → cli → sched → io, one at a time, PM only, tag `pre-join-<lane>`
before any rebase.

Model fallback rule: transient transport error → one retry on the same model; credit/quota error →
next model in the board chain, recorded below.

### Delegation log

Coordination events (claims, stash create/drop, worktree add/remove, handoff
files) also take a row here: `Role` = `coordination`, `Model` = the session's
agent, `Result` names the paths/stash and state. A stash row records who
created it and when it was verified/dropped.
Every failed delegation attempt gets a row in the same turn — timeout,
provider protocol error, quota/token limit, model restriction, scope refusal,
or no output — with `Result` = **FAILED** and the cause, plus whether any
work was done. This includes subagent-tool delegations as well as CLI spawns;
model-limit failures also go in `roster-events.tsv`. On a failed attempt the
next model in the fallback chain is tried automatically (see CLAUDE.md
"Model selection and automatic fallback"); each attempt gets its own row.

| When | Role | Model | Session | Result |
|---|---|---|---|---|
| 2026-12-14 18:30 | coordination | `opencode-go/deepseek-v4.1-flash` | desktop | Verified all 3 stashes (`stash@{0..2}`) against `HEAD`: go.mod/config.go/config_test.go/sched/tickall/tick.go/sched_test.go/roster.md all present in HEAD or working tree (HEAD has later tests). Safe to drop; drop command blocked by shell permission, still pending. Applied coordination doc improvements (CLAUDE.md, agent-swarm.md, progress.md convention, `.gitignore` doc-wip/, fix-seshion template). |
| 2026-12-14 18:45 | delegated `make install` + verify, attempt 1 | `opencode-go/iceman-contributor-free` | subagent `ses_d8a570bedffeDvJfhRSEHJ4SZF` | **FAILED at start** — provider protocol error `messages[2].reasoning_details: cannot preserve this message field across protocols`; no edits, no install. |
| 2026-12-14 18:47 | delegated `make install` + verify, attempt 2 | `opencode-go/beam-contributor` | subagent `ses_d8a56aa52ffeyfA5s394x9h2Ku` | **done** — `make install` built and installed `v1.0.0-dev-g38fecad`; `./away.exe -V` and `~/.local/bin/away.exe -V` match; `away status` notes the last tick ran older `g7291de5` until the next tick. |
| 2026-12-14 18:55 | builder (resumable-agent parameters) | `opencode-go/beam-contributor` | subagent `ses_d8a4cf4d8ffeakEOHbdiQXxmm2` | running on `PR-resume-params` (worktree `../nvimos-away-team-resume-params`, from main `4974ac9`). Prompt `.prompts/2026-12-14-1855-builder-beam-resume-params.md`. |
| 2026-12-14 19:14 | builder (resumable-agent parameters), result | `opencode-go/beam-contributor` | subagent `ses_d8a4cf4d8ffeakEOHbdiQXxmm2` | **done** — `b2ae89c` on `PR-resume-params`: Makefile + `away contract` template add model/effort/max-runtime with prompt line; bare one-liner carries `--timeout`; vet + full tests pass. Follow-up sent: bare one-liner appends `--timeout` after target (invalid for `away add`); fix to flag-before-target and add tests. |
| 2026-12-14 19:33 | builder (resumable-agent parameters), follow-up | `opencode-go/beam-contributor` | subagent `ses_d8a4cf4d8ffeakEOHbdiQXxmm2` | **done** — `feb1420` + `5082db2`: `away add` parses its options anywhere in argv (`away add away-resume --timeout 45m wet=1` works); bare one-liner back to trailing `away add <target> --timeout <value>`; usage/spec/tests updated; vet + full tests pass. |
| 2026-12-14 19:35 | reviewer (resumable-agent parameters) | `opencode-go/subq-savant-1.4-free` | subagent `ses_d8a25f85affeQwXz4g9Bj15xot` | running on `PR-resume-params`; prompt `.prompts/2026-12-14-1935-review-subq-resume-params.md`. Review file `review.resume-params.subq-savant.md`. |
| 2026-12-14 19:40 | reviewer (resumable-agent parameters), result | `opencode-go/subq-savant-1.4-free` | subagent `ses_d8a25f85affeQwXz4g9Bj15xot` | **done** — VERDICT merge, 0 blockers/majors, 9 minors (`review.resume-params.subq-savant.md`); tests/vet skipped per Project Director instruction. |
| 2026-12-14 19:45 | verifier (resumable-agent parameters) | `opencode-go/muse-ember-1.1-free` | subagent `ses_d8a201affffe7jZbh3bqK7QhGC` | running on `PR-resume-params`; prompt `.prompts/2026-12-14-1945-verify-muse-ember-resume-params.md`; binary probes with temp LOCALAPPDATA, no tests/vet. |
| 2026-12-14 19:48 | verifier (resumable-agent parameters), attempt 1 | `opencode-go/muse-ember-1.1-free` | subagent `ses_d8a201affffe7jZbh3bqK7QhGC` | **FAILED** — `server_error: Upstream request failed: Endpoint is unavailable`; no verify file, no code edits. Fallback to `hy4-flash`. |
| 2026-12-14 19:50 | verifier (resumable-agent parameters), attempt 2 | `opencode-go/hy4-flash` | subagent `ses_d8a1e8681ffeqvoC9W9h4YURmS` | running on `PR-resume-params`; prompt `.prompts/2026-12-14-1950-verify-hy4-resume-params.md`; binary probes with temp LOCALAPPDATA, no tests/vet. |
| 2026-12-14 19:55 | verifier (resumable-agent parameters), result | `opencode-go/hy4-flash` | subagent `ses_d8a1e8681ffeqvoC9W9h4YURmS` | **done** — PASS 4/4 (`verify.resume-params.hy4-flash.md`): template vars/defaults/overrides, bare one-liner, add flags anywhere, agent-agnostic; no tests/vet per Director pause. |
| 2026-12-14 | PR-resume-params merge | session | — | **done** — merged `--no-ff` into main; task ticked; worktree/branch removed; 9 review minors deferred; `make install` held per Director. |
| 2026-12-14 20:00 | fixer (PR-resume-params review minors) | `opencode-go/beam-contributor` | subagent `ses_d8a0bfbb5ffeGmjfDAImEs5xK3` | running on `PR-resume-minors` worktree `../nvimos-away-team-resume-minors` (from main `e57ca3d`); prompt `.prompts/2026-12-14-2000-fixer-beam-resume-minors.md`; no tests/vet per Director pause. |
| 2026-12-14 20:05 | fixer result + PR-resume-minors merge | `opencode-go/beam-contributor` | subagent `ses_d8a0bfbb5ffeGmjfDAImEs5xK3` | **done** — `6fb746a` fixed all 9 minors; `go build ./...` ok, gofmt clean (no tests/vet per pause). Merged `--no-ff` as `754880f`; worktree/branch removed; no install. |
| 2026-12-14 20:35 | builder (TASK-336 config help/list + help layout) | `opencode-go/beam-contributor` | subagent `ses_d89eb9390ffeFWBqvjfJSKeq0j` | running on `PR-config-help` (worktree `../nvimos-away-team.ws/config-help` from main `94684dc`); prompt `.prompts/2026-12-14-2035-builder-beam-config-help.md`; no tests/vet per pause. |
| 2026-12-14 20:50 | builder (TASK-336) result + merge | `opencode-go/beam-contributor` | subagent `ses_d89eb9390ffeFWBqvjfJSKeq0j` | **done** — `354fec9` + polish `034fc6f`: `away config --list/-l`, config help + main `-hhh` layout per `help-layout.md`, presence tests; build ok, no tests/vet per pause. Merged `--no-ff` as `c2fdc9a`; worktree/branch removed; task ticked; no install. |
| 2026-12-14 21:00 | builder (TASK-337 test-interactive probe runner) | `opencode-go/beam-contributor` | subagent `ses_d89dbec49ffeCr1MGqzhef5CV0` | running on `PR-probe-runner` (worktree `../nvimos-away-team.ws/probe-runner`, from `00ed763`); prompt `.prompts/2026-12-14-2100-builder-beam-probe-runner.md`. |
| 2026-12-14 21:25 | builder (TASK-337) result + merge | `opencode-go/beam-contributor` | subagent `ses_d89dbec49ffeCr1MGqzhef5CV0` | **done** — `29e7a10` on `PR-probe-runner`: `make test-interactive` + `tool/probe/interactive/run.ps1` (Q3 six send modes, Q4 click modes, Q5 baseline vs installed), CHECKLISTS updated; go build ok; no tests/vet per pause. Merged `--no-ff` as `a53a50a`; worktree/branch removed; live run by Project Director pending. |
| 2026-12-14 21:40 | reviewer (bare away target listing), result | `opencode-go/subq-savant-1.4-free` | subagent `ses_d89c77c7cffet9uihhN37ZfghJ` | **done** — FAIL: blocker phantom targets agent/has/no/rule from $(error ...) parsing; major shared target-check path not used; away-resume extras undocumented; minors listed (`review.bare-targets.subq.md`). |
| 2026-12-14 21:50 | builder (TASK-339 hidden scheduled tick) | `opencode-go/qwen3.8-flash` | subagent `ses_d89c6a08cffeYMqlz5fXfNLZqC` | running on `PR-hidden-tick` (worktree `../nvimos-away-team.ws/hidden-tick`, from `3a064aa`); prompt `.prompts/2026-12-14-2150-builder-qwen-hidden-tick.md`. |
| 2026-12-14 22:30 | builder (TASK-339) result + merge | `opencode-go/qwen3.8-flash` | subagent `ses_d89c6a08cffeYMqlz5fXfNLZqC` | **done** — `1b79e02` on `PR-hidden-tick`: hidden wscript/VBS wrapper `away-tick-hidden.vbs`, Shell.Run SW_HIDE, status unwraps exe/args, spec §8, tests added; build + test compile ok (tests/vet not run). Merged `--no-ff` as `6b832dc`; worktree/branch removed; PD must run `away enable` + install. |
| 2026-12-14 22:40 | builder (TASK-341 hidden tick without VBS) | `opencode-go/mimo-v2.6-flash` | subagent `ses_d89aa9068ffebihmjENoXYxRWe` | running on `PR-hidden-tick-go` (worktree `../nvimos-away-team.ws/hidden-tick-go`, from `b478406`); prompt `.prompts/2026-12-14-2240-builder-mimo-hidden-tick-go.md`. |
| 2026-12-14 22:55 | builder (TASK-341) result + merge | `opencode-go/mimo-v2.6-flash` | subagent `ses_d89aa9068ffebihmjENoXYxRWe` | **done** — `234a898` on `PR-hidden-tick-go`: GUI Go launcher cmd/away-tick-hidden, CreateProcess CREATE_NO_WINDOW/SW_HIDE, waits+propagates exit, Makefile build/install/clean, enable verifies launcher, status unwrap, no VBS; spec §8, tests added; go build/gofmt/gopls ok, tests/vet paused. Merged `--no-ff` as `04c0fc8` (Makefile clean conflict resolved with fakemake rm); worktree/branch removed; PD runs install+enable. |
| 2026-12-15 | research (TASK-342 GUI-subsystem away.exe), result | `opencode-go/claude-haiku-5-5` | subagent `ses_d8928505cffevqx6WgRAFWzvHZ` | **done** — report `research.gui-subsystem-haiku.md`: preserve redirected handles, AttachConsole only when handles missing/unknown, CONIN$/CONOUT$ only missing, never AllocConsole, skip attach for tick-all, background child CREATE_NO_WINDOW; 25-item test matrix; some real-run items open. |
| 2026-12-15 22:40 | builder + review/verify (TASK-354 tick skip, make -n `+`) | `claude sonnet` / `claude haiku` (low) | Claude subagents | **done** — 9ebfc17, 1c7745d on `PR-tick-skip`; review MERGE (non-blockers in review.tick-skip.haiku.md: unexpanded vars in recipe scan, UI-first comment); merged 824e89d, installed. Builder used a python edit (rule deviation). |
| 2026-12-15 21:40 | merge + install (info-recent-runs, hook-ui-only, add-checker) | PM | - | **done** on `PR-merge-3` (`../nvimos-away-team.ws/merge-3`, 3074930; help.go/tick.go conflicts resolved by PM); vet + full suite green; installed v1.0.0-dev-g3074930. `main` NOT moved: main checkout has another session's uncommitted WIP (away-spec.md, cli). Fast-forward main to PR-merge-3 once that WIP is committed. add-checker review: MERGE (non-blockers in review.add-checker.haiku.md). |
| 2026-12-15 21:10 | builder (TASK-355 add --checker) | `claude sonnet` (low) | Claude subagent | running on `PR-add-checker` (`../nvimos-away-team.ws/add-checker`); prompt `.prompts/2026-12-15-2110-sonnet-add-checker.md`. Freeze lifted until release 26 (Project Director); job.Checker field approved. |
| 2026-12-15 20:40 | fix (both lanes) | `claude sonnet` (low) x2 | Claude subagents | **done** — info 3607389 (schtasks /XML, seam tests), hook 906251c (bounded stop, queue before tid, seam tests); PM vet+tests green. Merge waits: main tree has uncommitted WIP in away-spec.md that both branches touch. TASK-354 opened (plain job not gated). |
| 2026-12-15 20:00 | review + verify (info-recent-runs, hook-ui-only) | `claude haiku` (low) x4 | Claude subagents | **done** — both reviews FIX-FIRST (fixed above); verifiers PASS (hook real-idle check skipped: machine not idle); prompts `.prompts/2026-12-15-2000-haiku-{review,verify}-*.md`. Builders done: 35cde98, fc84623. |
| 2026-12-15 19:40 | builder (TASK-353 hook only for --ui jobs) | `claude sonnet` (low) | Claude subagent | running on `PR-hook-ui-only` (`../nvimos-away-team.ws/hook-ui-only`); prompt `.prompts/2026-12-15-1940-sonnet-hook-ui-only.md`. |
| 2026-12-15 19:10 | builder (away info "recent runs" merge + speed) | `claude sonnet` (low) | Claude subagent, worktree | **failed** — the automatic worktree started from an old commit (d843513) that has no info.go, so no work was done. Retried on `PR-info-recent-runs` (`../nvimos-away-team.ws/info-recent-runs`), running; prompt `.prompts/2026-12-15-1910-sonnet-info-recent-runs.md`. |
| 2026-12-15 00:10 | builder (TASK-342 one GUI away.exe) | `opencode-go/deepseek-v4.1-flash` | subagent `ses_d892671f3ffeIgRToibTBFg1j8` | running on `PR-one-gui-bin-tick` (worktree `../nvimos-away-team.ws/one-gui-bin+tick`); prompt `.prompts/2026-12-15-0010-builder-deepseek-one-gui-bin.md`; extensive tests requested. |
| 2026-12-15 01:00 | builder (TASK-342) result + merge | `opencode-go/deepseek-v4.1-flash` | subagent `ses_d892671f3ffeIgRToibTBFg1j8` | **done** — `c6151ae`: one GUI away.exe, EnsureStdio console attach, runner hide child windows, direct scheduled action, launcher removed, legacy status, spec §3/§8, extensive tests/probes (go vet + go test timeout 120s pass; pre-existing slow-tag build failures; PowerShell $LASTEXITCODE empty on direct GUI call). Merged `--no-ff` as `94d6035`; resolved .gitignore and sched_test conflicts + updated script_parse_slow_test call; worktree/branch removed; PD runs install+enable. |
| 2026-12-15 01:20 | builder (TASK-345 logs/list IDs, colours, columns) | `opencode-go/deepseek-v4.1-flash` | subagent `ses_d88b290b9ffe8iOqXsiRWJfUUC` | running on `PR-logs-list-ids` (worktree `../nvimos-away-team.ws/logs-list-ids`); extra requirement: log lines `<id> <filename> <bytes> <dir-basename> <target>`; prompt `.prompts/2026-12-15-0120-builder-deepseek-logs-list-ids.md`. |
| 2026-12-15 02:35 | builder (TASK-345) result + merge + install | `opencode-go/deepseek-v4.1-flash` | subagent `ses_d88b290b9ffe8iOqXsiRWJfUUC` | **done** — `f62239b` + `3c1a240` on `PR-logs-list-ids`: log lines `<id> <timestamp> <bytes> <dir-basename> <target>` (timestamp YYYY-MM-DD-HHMM), colours match dir, logs root on stderr; `-v` all matched logs oldest->newest (works without -l), `-r` reverses; spec/help/completion/tests updated; go build/vet + focused tests pass. Merged `--no-ff` as `a25f619`; worktree/branch removed; `make install` built/installed `v1.0.0-dev-ga25f619`; task ticked. |
| 2026-12-14 21:40 | reviewer (bare away target listing), result | `opencode-go/deepseek-v4.1-flash` | subagent `ses_d89c77c4dffeLGRMuPYN5TOSz1` | **done** — FAIL blocker: same phantom targets; admission rejects them (`review.bare-targets.deepseek.md`). |
| 2026-12-14 21:40 | reviewer (bare away target listing), result | `opencode-go/hy4-flash` | subagent `ses_d89c77c43ffePHf97q2eghmG0Z` | **done** — FAIL: 4 phantom targets, 10 real targets ok, keep away-remaining; majors test fixture + away-resume spec mismatch (`review.bare-targets.hy4.md`). |
| 2026-12-14 22:00 | builder (TASK-340 bare target listing fix) | `opencode-go/glm-5.3-flash` | subagent `ses_d89c239e4ffe7dsr5xsTVIwEjV` | running on `PR-bare-targets-fix` (worktree `../nvimos-away-team.ws/bare-targets-fix`, from `546f4f6`); prompt `.prompts/2026-12-14-2200-builder-glm-bare-targets-fix.md`. |
| 2026-12-14 22:20 | builder (TASK-340) result + merge | `opencode-go/glm-5.3-flash` | subagent `ses_d89c239e4ffe7dsr5xsTVIwEjV` | **done** — `63c7884` on `PR-bare-targets-fix`: hardened ruleTargets (directives/functions/assignments skipped), shared makefileLines includes walker, TargetKnobs hyphen/no-empty fixes, bare listing uses CheckTarget, spec §152 rewritten, tests added; go build ok, no tests/vet per pause. Merged `--no-ff` as `97874b8`; worktree/branch removed; task ticked. |
| 2026-12-14 21:00 | builder (TASK-338 v1.1 hook activity tracking) | `opencode-go/beam-contributor` | subagent `ses_d89dbec2affeYK6ozFM07qlRQV` | running on `PR-hook-tracking` (worktree `../nvimos-away-team.ws/hook-tracking`, from `00ed763`); prompt `.prompts/2026-12-14-2100-builder-beam-hook-tracking.md`. |
| 2026-12-14 21:20 | builder (TASK-338) result + merge | `opencode-go/beam-contributor` | subagent `ses_d89dbec2affeYK6ozFM07qlRQV` | **done** — `695c841` on `PR-hook-tracking`: hook source, injected filter, 300 ms watchdog (zero-handle best-effort), GetLastInputInfo fallback, tickall logger seam, spec updated; build ok, no tests/vet per pause. Merged `--no-ff` as `6d8c3de`; worktree/branch removed; live checks remain Project Director-run. |
| 2026-12-12 ~11:05 | wave-B builder (exec) | opencode/deepseek-v4.1-flash-free | process-e5079e4d32ae-d39c7433be4a14b46f1e2ee9 | FAILED at start: opencode free daily limit reached; 0 commits on PR-exec; retry next day |
| 2026-12-12 ~11:40 | wave-B builder (exec), re-spawn | vibe -p (Mistral, headless) | process-e5079e4d32ae-3bd6af6c0fb461726e47c49a | **done** (exit 0) — 4 commits on PR-exec (c22936f…d1f07cd): internal/runner with D1 parsing, cap kill watcher, treeKiller interface (Windows taskkill / process-group), job.Runner adapter. Deviations flagged: narrow count regex (probe lane carries wider), lossy RunOutcome mapping, Windows kill exit-code 1. PM-verified: vet clean, runner tests pass 11s. |
| 2026-12-12 ~12:35 | reviewer (exec) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-1709a2557f8c98cb33c61578 | **done** (exit 0) — CHANGES-NEEDED: F1 kill-watcher leak/race BLOCKER, F2 regex rejects canonical count forms BLOCKER, F3 adapter lossy mapping (→ D33), F4 fabricated killed_by, F5–F9 (job object deferred, exit code, buffer bound, build tags). File: review.exec.muse-ember-1.1-free.md |
| 2026-12-12 ~12:55 | exec fixer (F1,F2,F4,F6–F8) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-29e6c5cb335e5aeaf143d227 | **done** (exit 0) — 6 commits (d3f3eaa…010f8f2): F2 full regex, F7 64 KiB bounded capture, F8 unix build tags + cross-builds, F6 exit-code preservation, F1/F4 watcher lifecycle + verified kills + no fabricated killed_by. Vet+tests pass (race run under WSL). PM-verified, merged --no-ff into main as 81f285c. Open: job-object primary (spike handoff), adapter tri-state (D33), Windows-host race run. Worktrees/branches for spike, harness, exec removed after merge. |
| 2026-12-12 ~13:20 | wave-C builder (cli) | vibe -p (Mistral, headless) | process-e5079e4d32ae-2d140cb9e4f77cf577a756b1 | **done** (exit 0) — 2 commits on PR-cli (af47949, b8ca73e): routing, add admission via runner.Run (D33), list/status/cancel -i/resume/prune/logs, 26 cli tests green; e2e add/probe/status/cancel PASS (tick fails by design). Deviations: enable/disable/tick-all seams (wave D), probe progress markers + tripwire TODO, failed/stalled still cancellable. PM-verified: vet clean, cli tests 27s. |
| 2026-12-12 ~13:55 | reviewer (cli) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-4c22758e70179566d9e2c45b | **done** (exit 0) — CHANGES-NEEDED: F1 cancel -i dead (stdin unwired) BLOCKER, F2 partial cancel on out-of-range BLOCKER, F3 max-run default 0≠20m, F4 rejected re-add identity fork, F5 exit 130/kill misclassification. File: review.cli.muse-ember-1.1-free.md |
| 2026-12-12 ~14:20 | cli fixer (F1–F5) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-708ad588287eef66e7073694 | **done** (exit 0) — 6 commits (148b4f9…85d68d1): stdin wiring + newline selections, cancel-nothing validation, 20m default, record transitions on reject/revive, exit 130 + KilledBy-only classification. Full suite green; binary smoke-tested. PM-verified and merged --no-ff into main as 265529b. |
| 2026-12-12 ~14:55 | wave-D builder (sched + tick) | vibe -p (Mistral, headless) | process-e5079e4d32ae-d57894f223a6c2262d85d514 | **done** (exit 0) — 4 commits (35561fe…cd141de): rotating log, supervisor tick loop (gates/blocked/D1+D33 machine/crash reap), PowerShell sched task (D29), cli wiring; e2e tick reaches done. Deviations: nil idle/power gates open until wave E, RunFunc instead of job.Runner (D33), baseline-run not a stall tick, 2 discipline slips (perl/heredoc — logged in roster). PM-verified: vet clean, tick/sched/log tests pass. |
| 2026-12-12 ~15:25 | reviewer (sched) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-cc2f444e8fa429edc791a3e3 | **done** (exit 0) — CHANGES-NEEDED: F1 invalid PS parameter names (away enable cannot work; spec §8 also wrong → D34), F2 one-shot tick ≠ D11 long-lived, F3 fail-open gates, plus majors (sticky blocked, WakeToRun lost, duplicate names, lost-update, unreachable infra rule, baseline-run disagreement → D35c). File: review.sched.muse-ember-1.1-free.md |
| 2026-12-12 ~16:00 | sched fixer (F1–F7, D34/D35) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-5966cfe798c8ca8e633f858b | **done** (exit 0) — 8 commits (e48bbab…315f288): verified PS names + $ErrorActionPreference, WakeToRun set/preserved, canonical task name, D11 long-lived loop, blocked retry, lost-update fix, fail-closed gates + gate_unwired, probe count seeded at add. Harness e2e fully green (exit 0, 11.8s). PM-verified, merged --no-ff into main as eeb3422. Worktree/branch removed. Open: F10–F16 minors, wave E real sources. |
| 2026-12-12 ~16:45 | wave-E builder (power/idle/gates) | vibe -p (Mistral, headless) | process-e5079e4d32ae-5888155a8507549d59f5755f | DIED mid-task (session restart killed the process): left uncommitted internal/idle + internal/power + tick stop monitor; worktree ../nvimos-away-team-io kept |
| 2026-12-12 ~19:30 | wave-E finisher (fixer) | vibe -p (Mistral, headless) | process-7159fa2b8f53-2016796b4d8c68be2ea2af45 | **done** (exit 0) — 6 commits (9dc9c03…0c3c9d7) on PR-io: battery policy to D5 spec (start >=35, stop <30, warn-once unknown), idle activity tracker, real sources wired into cli tick-all with gate_mode log + D32 precedence, tick stop-monitor tests (battery/activity/cancel relabelling), power decision-table tests. Deviations flagged: gofmt-dirty pre-existing files left alone; GOOS=linux fails only on the windows-only spike package (cross-build verified for internal/...+cmd/...); interpretation note — a pausing user never accumulates a stoppable activity run. PM-verified: vet clean, power/idle/tick/cli tests green. |
| 2026-12-12 ~19:45 | reviewer (io) | opencode/muse-ember-1.1-free | process-7159fa2b8f53-559c615a0883943e4a36b746 | **done** (exit 0) — CHANGES-NEEDED, no blockers: F1 major (BatteryFlag 255 misread as charging), F2 major (HIBERNATEIDLE parser dead/unwired), F3–F8 minors (policy duplication, test strength, gate_mode honesty, tracker nil, stale docs). File: review.io.muse-ember-1.1-free.md |
| 2026-12-12 ~20:40 | wave-E fixer (F1–F8) | vibe -p (Mistral, headless) | process-7159fa2b8f53-0bf3e70777db5c838212af7a | **done** (exit 0) — 4 commits (f1178ca…84bbf31) on PR-io: F1 mapPowerStatus (flag 255 ≠ charging), F2 dead sleep/HIBERNATEIDLE parser deleted (TODO + spec refs left), F3 one battery policy via power.StartAllowed, F4–F8 literal boundary pins, race-safe fakes, staged parent-shutdown race, cap-preservation test, honest gate_mode, NewTracker nil panic, docs. vet+tests green, linux cross-build ok. PM-verified; merged --no-ff into main as 31935ed. |
| 2026-12-12 ~20:40 | cli2 builder (D36/D37 admission redesign) | vibe -p (Mistral, headless) | process-7159fa2b8f53-8746f2ee80966606392ad77c | **done** (exit 0) — commit 43870fc on PR-cli2: add stores arbitrary VAR=value verbatim (D36); probe-run machinery deleted, add never runs the target; count seeded from a literal `remaining:` polling rule under a 60 s cap (timeout/failure = count-less, never rejected) (D37). Harness e2e PASS 6.7 s; smoke test: `add away-pic n=200` on Q:/moo/_navigator accepted in 4.7 s without running the batch. PM-verified (vet, cli tests, live smoke); merged --no-ff into main as 958ee28. Worktrees/branches removed. |
| 2026-12-12 ~21:30 | merge PR-io → main | PM | — | 31935ed, wave E complete: all build lanes (foundation, exec, cli, sched, io, cli2) merged. Remaining to v1-multi-culti: owner's §12 verification runs, elevated `away enable`, hooks v1.1 spike (Q3–Q5). |
| 2026-12-12 ~22:30 | stall builder (D38 no-progress detector) | vibe -p (Mistral, headless) | process-7159fa2b8f53-bf8bc76b13b895c36c31f008 | **done** (exit 0) — commit 0922921 on PR-stall: hash of the run tail (last 10 lines — RunResult exposes only the tail, documented limit), in-memory streak per supervisor, stall at 3 identical + never-"no" + count frozen; count decrease, "no", or nonzero exit resets; killed/unknown runs skipped; loud job_stalled log; resume re-arms. internal/job untouched. PM-verified (vet, tick tests); merged --no-ff into main as dd1a04f. Owner routing note: `help` stays a reserved subcommand; scheduled things go through `away add`. |
| 2026-12-12 ~23:10 | args builder (GNU-style parsing, owner request) | vibe -p (Mistral, headless) | process-7159fa2b8f53-000644d4ef14d90d30cb7be7 | **done** (exit 0) — 3 commits (3147cfe…bb464c2) on PR-args: internal/args GNU getopt_long parser (bundling, inline/next-arg values, --no-negation, --, StopAtFirstArg for add's verbatim VAR=value), all subcommands rewired, help/version synonyms, ldflags version v1.0.0-dev-g<hash> via Makefile. Deviations: version const impossible with injection (fallback works); one sed use on a test file (discipline slip, verified by diff). PM-verified (vet, args+cli tests, -V/help smoke); merged --no-ff into main; make install run (v1.0.0-dev-gf018fb7). Worktree/branch removed. |
| 2026-12-12 ~11:40 | reviewer (harness + spike) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-a9cf2d591413692819328437 | FAILED instantly: invalid model ref (needs `opencode/` prefix) |
| 2026-12-12 ~11:42 | reviewer (harness + spike), re-spawn | opencode/muse-ember-1.1-free | process-e5079e4d32ae-cc6a72cea63ef97e4f81565b | **done** (exit 0) — harness: CHANGES-NEEDED (H1 real-store writes BLOCKER, H2 silent SKIP, H3 spec §5.1 stale → D31); spike: Q1 READY, relocate to tool/probe (S2), Q3–Q5 open (S1). Files: review.harness.muse-ember-1.1-free.md, review.spike.muse-ember-1.1-free.md |
| 2026-12-12 ~12:05 | harness fixer (H1,H2,H4–H9) | vibe -p (Mistral, headless) | process-e5079e4d32ae-dbddf207a2501df6d107def2 | **done** (exit 0) — 7 commits on PR-harness (007f827…1a769f4): H1 store isolation, H2 hard-fail semantics, H4 env strip, H5 new variants, H6 slow tag, H7 t.Cleanup, H9 variant error. Fast suite 11.2s, slow 26.0s, vet clean. PM-verified and merged --no-ff into main as 66a0fde. Open: H10 trailers, full green e2e (needs away.exe). |
| 2026-12-12 ~12:05 | spike relocation (S1–S3) | opencode/muse-ember-1.1-free | process-e5079e4d32ae-30056f32f5cd932a6f553a80 | **done** (exit 0) — commit 641da81, internal/spike → tool/probe, imports fixed, Q3–Q5 NOT BUILT stamped in CHECKLISTS.md; vet clean, tests pass 22s. PM-verified (vet+test) and merged --no-ff into main as ca4f28b. |
| 2026-12-12 | Spec review ×3 | gemini 3 flash, mistral, deepseek | main | done |
| 2026-12-12 | Brief review | `opencode/muse-ember-1.1-free` | `ses_d965afea1ffekJ0wvh65SVZ7bW` | done |
| 2026-12-12 | Brief review | `google/gemini-flash-latest` | `ses_d965b1c1bffeWf8VqK30lw4bKv` | done |
| 2026-12-12 | Brief review | `google/gemini-3-flash-preview` | other session | done |
| 2026-12-12 | Brief review | `opencode/deepseek-v4.1-flash-free` | `ses_d965b3658ffeTdFPPGN0h4fIqm` | done — **not ready**, see D16–D24 |
| 2026-12-12 11:20 | Brief v3 (editor) | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-f12903c3be1da22d1bee3237` | running — archived brief v2 to `.archive/initial-prompt.v2.2026-12-12_1120.md`, writing v3 |
| 2026-12-12 11:20 | Spec v2 (editor) | `google/gemini-flash-latest` | pid `process-e5079e4d32ae-0a1a9727b373b0e2e65392a0` | **stopped 11:35** — rate-limited ("high demand", retries), wrong-cwd confusion, and raced the brief editor's archive of `initial-prompt.md` (PM error: parallel spawn over a file dependency). No output |
| 2026-12-12 11:20 | Meta openspec + backlog | `opencode/muse-ember-1.1-free` | pid `process-e5079e4d32ae-588c3fee83543dbad01deedd` | **done** (exit 0) — proposal + tasks rewritten, backlog TASK-313 created, stamped |
| 2026-12-12 11:36 | Spec v2 (editor, fallback 2) | `google/gemini-3.5-flash-lite` | pid `process-e5079e4d32ae-5b7a290c1bb30c35cd3faffa` | **done, exit 1** (quota on its verify-read) — wrote away-spec.md v2, but: "short-lived tick-all" against instruction, sections 12–14 dropped, LaTeX markup; repair spawned |
| 2026-12-12 ~12:05 | Spec v2 repair | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-a7c8755e02efd9c7f324a658` | **done** (exit 0) — long-lived tick, sections 12–14 restored, plain-text markup |
| 2026-12-12 ~12:40 | Spec v2 sync (brief-v3 gaps) | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-b1499c7003dec25b16eeb9f5` | **done** (exit 0) — all ten gaps verified in away-spec.md (cap-loop, crash recovery, corrupt store, `Finished`, HIBERNATEIDLE/255, RDP caveat, hook watchdog, D30 portability, D29 PowerShell scheduling, count-after-work pattern) |
| 2026-12-12 | Swarm board shrink | PM (this session) | — | agent-swarm.md reduced to claims/merge-order/handoffs; ledger and roster own the rest |
| 2026-12-13 ~11:05 | c1 builder (away completion) | vibe -p (Mistral, headless) | process-7159fa2b8f53-f1ff6ec750f9d9ee509147ad | running on PR-c1 (worktree ../nvimos-away-team-c1) |
| 2026-12-13 ~11:05 | r1 builder (away contract + bare invocation) | vibe -p (Mistral, headless) | process-7159fa2b8f53-dbd250743ade6b48da9015a2 | 'STOPPED by PM, lane absorbed: bare invocation implemented by the PM directly on main (907a733), incl. include-following CompatibleTargets; PR-r1 worktree/branch left empty (safe to delete) (worktree ../nvimos-away-team-r1) |
| 2026-12-13 ~11:05 | r2 builder (away-resume admission + seeding + per-dir guard) | vibe -p (Mistral, headless) | process-7159fa2b8f53-4228ee3440ba5449944b1d6c | running on PR-r2 (worktree ../nvimos-away-team-r2) |
| **OWNER GO given 2026-12-12** | | | | stage 1 freeze committed (`e5b877c`): internal/job + internal/dur contract, go.mod. Worktrees PR-spike / PR-foundation / PR-harness created from it. |
| 2026-12-12 (wave 1) | W0 spike (Q1 kill blocker, Q2 sleep, Q3–5 hooks code+checklists) | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-390679bc34f7447bb245b2dd`, worktree `../nvimos-away-team-spike` | **done, exit 1** — Q1 PROVEN by a real process test (TerminateJobObject kills detached children; parent-exit kills tree; nested-job detect + taskkill fallback w/ PID+creation-time), 13.8 s test; Q2 sleep holder code + checklist; CHECKLISTS.md (90 lines) for the owner-gated live tests. **Deviation: Q3–Q5 hook code (internal/spike/input) missing** — exit 1 cut it off; folds into wave E instead |
| 2026-12-12 (wave 1) | Wave A foundation (pathutil, makefile, store, dur) | `opencode/muse-ember-1.1-free` | pid `process-e5079e4d32ae-b225f5be04b04a6144ea4099`, worktree `../nvimos-away-team-foundation` | **done, exit 0** — 4 commits, one per package; PM-verified: `go vet` clean, `go test` green (dur 0.8 s, pathutil 0.8 s, makefile 1.6 s, store 4.5 s) |
| 2026-12-12 (wave 1) | E2E harness + dummy Makefile fixtures (tool/harness) | `vibe -p` (default model) | pid `…56d28711f457a320e948902a`, worktree `../nvimos-away-team-harness` | **done, exit 0** — 3 commits (fixtures with variant table, cleanup registry with leftover-count test, gated e2e runner); PM-verified: vet clean, tests green 23.2 s |
| 2026-12-12 (wave 1) | Reviewer for wave A | pending spawn | — | fresh-context, different model than muse |
| 2026-12-12 (wave 1) | Reviewer for wave A, attempt 1 | `google/gemini-3-flash-preview` | pid `process-e5079e4d32ae-c798b780171899a41af321a2` | **failed: daily quota (20 req/day), retry 2026-12-13**; swapped |
| 2026-12-12 (wave 1) | Reviewer for wave A, attempt 2 | `vibe -p` (default model) | pid `process-e5079e4d32ae-3e545ee780f9fae0acec2ecf` | **done** — verdict READY, all 10 areas pass, 0 tests rejected as restatements, 5 non-blocking observations (dead `name` var, dur error-identity assertions, light PID-metadata coverage) |
| 2026-12-12 (merge) | PR-foundation → main | PM | — | merged --no-ff (`0f318b5`), tag `pre-join-foundation`, vet+test green on main, worktree removed, branch deleted. Wave B spawned into the freed slot. |
| 2026-12-12 (wave 2) | Wave B exec (proc, probe, runner) | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-d39c7433be4a14b46f1e2ee9`, worktree `../nvimos-away-team-exec` | running — job-object runner core, probe with tripwire, capped real-run path |
| 2026-12-12 | Brief v3 (editor) | `opencode/deepseek-v4.1-flash-free` | pid `process-e5079e4d32ae-f12903c3be1da22d1bee3237` | **done** (exit 0) — initial-prompt.md v3 written, v2 archived |
| 2026-12-12 | Roster | PM | — | `roster.md` created: active/available/poor-work/quota sections, 24 h retry rule, `ask-gemini`/`ask-claude` shims added to `~/.bash_profile.d/ask-ai.fn` |
| 2026-12-15 | direct session (`away remove .`, bare listing perf) | `opencode-go/deepseek-v4.1-flash` | this session | **done** — `7c93d6d`: `away remove .` deletes every job tied to the current folder (exact folder via `jobsInDir`; rejects combo flags and live runs; help/spec/tests). `ecf04ba`: bare `away` batches target checks into one `make -pn` call with split-on-nonzero fallback (`CheckTargetsWithRunner`; 12 targets 11.9s -> ~2s; spec §152/tests). `go vet ./...` and makefile/cli tests green; install not refreshed. |

**Owner rule (2026-12-12, standing):** every owner-requested task is delegated to agents
(opencode when local spawning is unavailable); at most 4 agents run concurrently (role-agnostic slots); every written
file carries its author model in the file name or header; this log records every spawn and
result; reviewers never edit another agent's review. No git commits in this phase; the repo is
initialized only after the archive round is settled.

---

## 5. Verification log

No check has run. Everything in spec §12 and the W0 spike is owner-gated: the owner's machine and
keyboard are not test fixtures; building a check is not permission to run it.

Planned lasting checks: dummy-Makefile e2e through the built `away.exe`; path/UNC/MSYS table; store
atomicity and corrupt-store recovery; stale-lock reap; process-tree kill with a sleeping child;
battery decision table 29/30/31/32; duration and cancel-selection parsers; task XML round-trip;
activity-grace state machine on a fake clock.

---

## 6. Open questions for the owner

Aligned with `initial-prompt.md` §10; the brief is the decision document.

1. **Brief D1 status-line contract** — confirm the added `count=N` (optional), killed runs
   stall-neutral, and the D27 fix (count computed after the work).
2. **Brief D3 tick lifetime** — **answered 2026-12-12 (via muse-ember session): session pass**
   (iterate until none runnable, then exit; 15-min periodic + logon triggers). Long-lived supervisor
   is v1.1 only if UI hooks land.
3. **Brief §2.3 UI/hooks after the core slice, spike-gated** — **answered 2026-12-12: yes.**
4. **Brief D5+D7 spec amendments** (`blocked` state; battery 35/30) — yes?
5. **Brief D14 dropping the `make -n` admission step** — yes? (D25 adds: discovery must use
   `make -pq`/`make -pn <target>`, never bare `-p`.)
6. **Brief D6 task name** `away-tick-<username>` — confirm; the brief fixes it, this file no longer
   asks.
7. **Single PM pick** — three sessions wrote in this folder on 2026-12-12 (DeepSeek-seeded records,
   Claude Sonnet 5.5 review round, muse-ember brief v2). Pick one; until then, surgical attributed
   appends only, no wholesale rewrites. The owner's earlier instruction named this DeepSeek session
   PM; brief §7.1 names Muse Ember.
8. **Spec v2** — the brief amends the spec (long path warn, `blocked`, battery 35/30, no `make -n`,
   status line). Write these into `away-spec.md` as v2 before the build, or keep the brief as the
   only place they live?

---

## 7. Working-rules sources (what we know, where it came from)

- `nvimos-ops/doc-wip/readme.2026-11-19.agent-collaboration.md` — the playbook this project uses:
  commit the decision before spawning; contract as code; ownership table incl. tests; worktree per
  agent; one integrator; PM is the message bus; report deviations; four done-states; targeted tests
  then one integrated sweep; never machine-wide kills; bookkeeping owner; rules mid-run go to running
  agents; verify from the user's seat; resume, don't re-spawn.
- `nvimos-ops/doc-wip/readme.2026-12-10.workflow-review.md` — spec as source of truth, dated
  decisions, measured performance, test hygiene, verification from the user's seat; the failure
  modes: CLAUDE.md as a book, generated output in shared files, too many branches, infra in the wrong
  place, verification on the only desktop, invisible cost.
- `nvimos-meta/openspec/changes/agentic-planning/proposal.md` — one file per unit of truth, lanes
  computed from owned paths, refuse overlapping claims, one file per coordination event, human
  decides meaning conflicts.
- `nvimos-meta/openspec/changes/verify-agent-work/proposal.md` — done means proven; builder does not
  grade; every correction becomes a check; retire a check only when something else guards it.
- `nvimos-meta/openspec/changes/ops-agent-workflow/proposal.md` — written rules become mechanisms:
  per-branch results, guards, budget visibility, per-commit chores, few branches at a time.
- `nvimos-meta/CLAUDE.md` + `nvimos-ops/CLAUDE.md` — task naming (action first, 3–5 words), the
  build/verify split, commit trailers, worktrees from local HEAD, add only your own paths, no
  invented Makefile targets, test cleanup, two-level timeouts.

---

## 8. Immediate next actions

**Current (2026-12-16 away job):** milestone `away core stable` (m-5, due
2026-12-31) complete and verified on `76cf6da`: all milestone tasks ticked
(TASK-335, TASK-337, TASK-338, TASK-342, TASK-343, TASK-345), `go vet ./...`
clean, `go test ./... -count=1 -timeout 15s -p 2` green, full slow-tag suite
green, temp folder count 40=40, `make build` produces
`away v1.0.0-dev-g76cf6da`. Stable tag `v1.0.0` created locally on `76cf6da`
(not pushed). Only open box: TASK-344 (Q1 2027 history rewrite; awaiting
Project Director approval, nothing rewritten or pushed). `PR-blow-review`
(worktree `../nvimos-away-team.ws/blow-review`) is owned by another session:
do not rebase, merge or edit it.
The list below is the original 2026-12-12 plan, kept as history.

1. Owner answers §6 (D1, D8, OPEN-8, D11, D2) or says "go with the recommended".
2. PM records the answers here and in `agent-swarm.md` §9, then starts W0 (spike) only.
3. After W0: freeze `internal/job` + interfaces; then A → B → C → D → E as waves, each with a fresh
   reviewer R on a different model.

Recorded 2026-12-12 by the muse-ember session (OpenCode): three sessions claimed PM in this folder
the same day — the DeepSeek-seeded board/progress above, a Claude Sonnet 5.5 session (brief v1,
reviewer spawns, `.archive/` tidy at 10:55, `CLAUDE.md` dated-review naming rule, and its own
reviews of all four records at `*.claude-sonnet-5-5#anthropic.2026-12-12_1056.md`), and this
muse-ember session (spec review now archived 10:32, brief v2 = root `initial-prompt.md`, owner
Q&A). Sonnet's must-fixes on brief v2 are D25–D28 above; its review round already covers what the
muse-ember session planned to re-run, so no duplicate reviews were launched. **Single-PM ownership
is the owner's pick (asked 2026-12-12); until then no session rewrites shared files wholesale —
surgical, attributed appends only.** Review naming from `CLAUDE.md` applies from here on:
`<document>.<agent-tag>.<YYYY-MM-DD_HHMM>.md`, superseded files to `.archive/`.

Dating audit 2026-12-12_1059 (muse-ember session, per `CLAUDE.md` project rule, re-read this
session): my spec review already compliant at
`.archive/away-spec.deepseek-v4.1-flash-free#opencode.2026-12-12_1032.md` (26,893 B, byte-equal
to the file I created); dated snapshot of the brief v2 I authored placed at
`.archive/initial-prompt.muse-ember-1.1-free#opencode.2026-12-12_1059.md` (hash-equal to root
`initial-prompt.md`); living records (`initial-prompt.md`, `progress.md`, `agent-swarm.md`,
`away-spec.md`) keep their board-referenced names un-dated by design. My original turn-2
`progress.md` no longer exists (overwritten at the same path by the DeepSeek-seeded record
above) — no archive copy was made before the overwrite. Note: `CLAUDE.md` itself (660 B, the
rules file, present at 10:55) is absent from the whole tree as of 10:59 (searched
`~/ws` depth 3); its rules survive in `agent-swarm.md` §8 and §7 of this file. Restoring it is
the PM's call once single-PM ownership is picked.
| 2026-12-13 ~00:30 | remove builder (D40/D41: away remove + list dir colors) | vibe -p (Mistral, headless) | process-7159fa2b8f53-18d18a10b0284603a89c4cfb | **done** — 3 commits (08f1877…177e846) on PR-remove: store.Delete, away remove with state flags + running-job guard, FNV-1a dir-hash color ladder (truecolor/256/16/mono, NO_COLOR, non-TTY off). Also fixed the pre-existing stale active(1) test expectations. PM-verified (vet, tests, live smoke on the real store); merged --no-ff; make install run. |
| 2026-12-13 ~01:20 | states builder (D42: running/scheduled split) | vibe -p (Mistral, headless) | process-7159fa2b8f53-f343434693643ae904b7cebf | running on PR-states (worktree ../nvimos-away-team-states) |
| 2026-12-13 ~01:50 | listv builder (D43: away list -v stats) | vibe -p (Mistral, headless) | process-7159fa2b8f53-79d1bcb67840ee96f725649e | running on PR-listv (worktree ../nvimos-away-team-listv) |
| 2026-12-13 ~02:30 | states builder (D42) — final | process-7159fa2b8f53-f343434693643ae904b7cebf | **done** — 3 commits (a07d30f…a8f5c01): running/scheduled display groups from the RunningSince marker, remove --running/--scheduled, PIDAlive store wrapper, live-PID refusal refined. Deviations: store touched (one wrapper), Config.Alive test seam, guard widened to live-PID-only. |
| 2026-12-13 ~02:35 | listv builder (D43) — final | process-7159fa2b8f53-79d1bcb67840ee96f725649e | **done** — 2 commits (d37aa29, 57b46fc): internal/log/parse.go read-only run stats from rotated logs, listv.go verbose block + JSON derived fields, -v/--verbose flag. Deviation: remaining-movement kept add-only (polling at list time is not cheap); remaining_polling_rule boolean always present in JSON. |
| 2026-12-13 ~03:00 | PM merge + fix | PM | — | merged PR-states + PR-listv (one list.go/usage.go conflict resolved combining both lanes). Merge found a real D42 bug: the `active` filter skipped nothing (states smoke missed it — only active jobs in its store); fixed (filter shows running+scheduled only). listv tests updated to new groups. Full cli+log suites green; installed v1.0.0-dev. Prompt-archive rule added to CLAUDE.md; both spawns archived under .prompts/. |
| 2026-12-13 | run command (D44) and build-fakemake-once | claude-code, built directly (not delegated, no cross-model review, no prompt archive) | — | **done** — 2 commits (5db6827, d1339e6), merged 71842ea, installed. All packages pass except `TestRoutingSubcommands/empty`. |
| 2026-12-13 | D45–D51 session (make/gmake prefix, bare listing implied-dir + per-target vars, per-command help, list colon alignment, per-project run locks, background-by-default run, pid sidecar) | PM, built directly (owner-driven incremental session, no lanes) | — | **done** — commits af7f62b, 230659a, 7703047, 137e03a, 126f6c5, 022d5d3, d3d28de, 4628112, c411415, 4153b8a. All live-smoked on the real store (background run + concurrent-folder runs + busy-pid reporting verified with real processes); full suites green each commit. Installed binary not refreshed by this session — `make install` pending. |
| 2026-12-13 ~17:00 | list-dot (TASK-320, away list .) | built by the PM (Claude Code, owner asked for it at once); review muse-ember (deepseek quota); verifier vibe -p | background shells | **done** — PASS 14/14, verdict merge, merged a6a0f73, installed. Open: --json ignores the state filter (pre-existing) |
| 2026-12-13 ~19:00 | list-tilde (TASK-323) | built by the PM; review gemini-3-flash; verifier muse-ember (mimo quota) | background shells | **done** — verdict merge, PASS, merged and installed |
| 2026-12-13 | run-logs lane (TASK-316) | builder vibe; review muse-ember; fixers vibe (budget died), muse-ember; verifiers gemini x2 (quota), Claude Haiku | worktree PR-run-logs | **done** — PASS after one more fix (9dc4ab9), merged 69f4960, installed |
| 2026-12-13 | 3h default cap (TASK-326) | built by PM; review muse-ember; verifier Claude Haiku | worktree PR-cap-3h | **done** - merged and installed |
| 2026-12-13 | stacked help (TASK-328, D53) | built by the PM (Claude Code, owner asked for it directly); WIP transplanted unchanged onto PR-stacked-help by the PM (muse-ember), 63b14bb+32e80b3, vet+full tests green | worktree PR-stacked-help | **done** — review VERDICT merge (below), gofmt minor fixed 6627c41, verifier PASS, merged --no-ff 70b4154, installed v1.0.0-dev-g70b4154. Four edge-form minors recorded as one grouped away-tasks item. |
| 2026-12-13 ~20:32 | reviewer (stacked help), attempt 1 | google/gemini-3-flash-preview | PID 14508 | **FAILED at start** — Google daily quota 20/day, retry ~2026-12-14 09:00; suspended in roster.md. Archive: .prompts/2026-12-13-2032-review-gemini-stacked-help.md |
| 2026-12-13 ~20:33 | reviewer (stacked help), attempt 2 fallback | google/gemini-flash-latest | PID 17920 | **FAILED at start** — same Google daily quota (gemini-3.8-flash), retry ~2026-12-14 09:00; suspended. Archive: .prompts/2026-12-13-2033-review-gemini-flash-latest-stacked-help.md |
| 2026-12-13 ~20:34 | reviewer (stacked help), attempt 3 fallback | opencode/muse-ember-1.1-free (fresh spawn) | PID 25260 | **done** — VERDICT merge, 0 blockers, 5 minors (probed ~120 arg forms with a built binary). Archive: .prompts/2026-12-13-2034-review-muse-stacked-help.md |
| 2026-12-13 ~20:35 | verifier (stacked help), attempt 1 | opencode/nemotron-3.5-lightning-free | PID 21312 | **FAILED at start** — free usage limit; suspended, retry unknown. Archive: .prompts/2026-12-13-2035-verify-nemotron-stacked-help.md |
| 2026-12-13 ~20:36 | verifier (stacked help), attempt 2 fallback | opencode/flint-v1.1-free | PID 8056 | **done** — PASS on all 7 checks (`-h` 19 lines, `-hh` 33 without completion, `-hhh` 52 with notes/exit codes, section-only help, stacking equivalence byte-identical, `list -v` collision-free). Archive: .prompts/2026-12-13-2036-verify-flint-stacked-help.md |
| 2026-12-13 ~21:00 | sched-logs lane (TASK-327, D54) | builder Claude Code PM; review muse-ember; verifier Haiku PASS pre-rebase; PM rebased clean onto stacked-help main (tag pre-join-sched-logs, diffstat unchanged), vet+tests green | worktree PR-sched-logs | **done** — verifier flint quota-died mid-task (evidence reused), closer subq PASS 5/5, merged --no-ff 6c1e62a, installed v1.0.0-dev-g6c1e62a. Owner follow-up: elevated `away enable` from installed binary (real task still registers %TEMP%\away.exe). Archives: .prompts/2026-12-13-1605/1640 (review+haiku), -2100 (flint, failed), -2122 (subq closer) |
| 2026-12-13 ~21:22 | verifier (sched-logs closer) | opencode/subq-savant-1.4-free | PID 21664 | **done** — PASS 5/5 reusing flint's temp state (log footers exit 0/2, enable refusal exit 1 + task unchanged, never-run message, resume+run --wait). Archive: .prompts/2026-12-13-2122-verify-subq-sched-logs-closer.md |
| 2026-12-13 ~21:02 | awaylog-offset builder (TASK-329) | opencode/muse-ember-1.1-free | PID 11672 | **done** — 861db51: writer `.In(time.Local)` + `-07:00`, parser RFC3339Nano+legacy fallback, spec §10; deviation: backlog file not in worktree (sibling repo), implemented from prompt. Archive: .prompts/2026-12-13-2102-builder-muse-awaylog-offset.md |
| 2026-12-13 ~21:02 | reviewer (TASK-329) | opencode/subq-savant-1.4-free | PID 25288 | **done** — VERDICT merge, 2 minors (dead legacy fallback; test reuses layout/UTC-only), both fixed by PM 9b7ca0a. Archive: .prompts/2026-12-13-2102-review-subq-awaylog-offset.md |
| 2026-12-13 ~21:27 | verifier (TASK-329) | opencode/iceman-free | PID 11756 | **done** — PASS 4/4 (fresh lines `+01:00` matching machine offset, mixed Z/offset `list -v` duration 1h1m30s exact, logs stream). Archive: .prompts/2026-12-13-2127-verify-iceman-awaylog-offset.md |
| 2026-12-13 | TASK-329 merge | PM | — | **done** — rebased onto sched-logs main, merged --no-ff e074556 (after owner's bf947cd/9006eff landed mid-merge; disjoint files), vet+full tests green, installed v1.0.0-dev-ge074556 |
| 2026-12-13 ~22:16 | builder (TASK-330 logs list) | opencode/muse-ember-1.1-free | PID 22540 | **done** — be41838 (runlogs List/ListJob) + bad626e (cli -l/-N/--logs + spec/help/completion). Archive: .prompts/2026-12-13-2216-builder-muse-logs-list.md |
| 2026-12-13 ~22:27 | reviewer (TASK-330) | opencode/subq-savant-1.4-free | PID 19344 | **done** — VERDICT merge, 4 minors; 3 fixed by PM (2ecaa95, rebased e9b85e1: trailing-dot/space id guard, spec/usage empty-dir wording, basic-help phrase), `-lh` bundle quirk recorded. Archive: .prompts/2026-12-13-2227-review-subq-logs-list.md |
| 2026-12-13 ~22:52 | verifier (TASK-330) | opencode/iceman-free | PID 17700 | **done** — PASS 6/6 (listings byte-shape, selection -0/-1/-2/-200 clamp+stderr, exit-code matrix, traversal guard). Archive: .prompts/2026-12-13-2252-verify-iceman-logs-list.md |
| 2026-12-13 | TASK-330 merge | PM | — | **done** — rebased clean onto 61999cc (TASK-332/333), merged --no-ff bed69a5, vet+full tests green, installed v1.0.0-dev-gbed69a5; PM seat smoke on fabricated temp state passed (listings + `-200` clamp stderr) |
| 2026-12-13 ~22:59 | builder (TASK-331 header tools) | opencode/muse-ember-1.1-free | PID 22792 | **done** — 461efe6: Header Path→Make/Sh omitempty, tick ToolLookup seam over toolpaths+ToolConfig, spec §3; deviations: no job-record make path (EnvRef is sidecar ref), spec §8 sentence left (PM fixed 8706d31). Archive: .prompts/2026-12-13-2259-builder-muse-header-tools.md |
| 2026-12-13 ~23:12 | reviewer (TASK-331) | opencode/subq-savant-1.4-free | PID 7284 | **done** — VERDICT merge, 3 minors; provenance git-relative tier fixed by PM a9829ee, other 2 recorded. Archive: .prompts/2026-12-13-2312-review-subq-header-tools.md |
| 2026-12-13 ~23:27 | verifier (TASK-331) | opencode/iceman-free | PID 27248 | **done** — PASS 4/4 (header 284B with make/sh, restricted-PATH git-relative sh wins, old-format log streams). Archive: .prompts/2026-12-13-2327-verify-iceman-header-tools.md |
| 2026-12-13 | TASK-331 merge | PM | — | **done** — merged --no-ff 9745900, vet+full tests green, installed v1.0.0-dev-g9745900; PM smoke: header 285 bytes vs ~6.6 KB before. Log queue (329/330/331) closed. |
| 2026-12-14 ~11:46 | builder (D57 cap 45m), attempt 1 | `opencode/flint-v1.1-free` | PID 20556 | **FAILED at start** — free usage limit (D58 supersedes: free models no longer used); worktree clean. Archive: .prompts/2026-12-14-1146-builder-flint-cap45m.md |
| 2026-12-14 ~12:14 | builder (D57 cap 45m), respawn | `opencode-go/muse-ember-1.1-free` | PID 20756 | **done** — 52a6617: defaultMaxRunSeconds 45*60, comments/help/test to 45m, vet + full suite green. Archive: .prompts/2026-12-14-1214-builder-muse-cap45m.md |
| 2026-12-14 ~12:18 | reviewer (D57 cap 45m) | `opencode-go/subq-savant-1.4-free` | PID 18052 | **done** — VERDICT merge, 1 minor (pin literal 2700); PM fixed as 72a2690. Archive: .prompts/2026-12-14-1218-review-subq-cap45m.md |
| 2026-12-14 ~12:18 | verifier (D57 cap 45m), attempt 1 | `opencode-go/iceman-contributor-free` | PID 20708 | **FAILED mid-run** — provider protocol error (`reasoning_details` across protocols), no verdict; no worktree edits. Archive: .prompts/2026-12-14-1218-verify-iceman-cap45m.md |
| 2026-12-14 ~12:19 | verifier (D57 cap 45m), respawn | `opencode-go/gemini-4-argon` | PID 11204 | **done** — PASS 4/4 (build/`-V`, `max_run: "45m"`, `0s`/`30m` sentinels, `schedule -hh` default 45m). Archive: .prompts/2026-12-14-1219-verify-gemini-cap45m.md |
| 2026-12-14 | D57 cap 45m merge | PM | — | **done** — merged --no-ff d408990, vet+full tests green, installed v1.0.0-dev-gd408990, PM smoke `max_run = 45m` |
| 2026-12-14 ~12:48 | owner fix: runs that leave no log (job 4b4516) | this session (`opencode-go/deepseek-v4.1-flash`) | — | **done** — root cause: the scheduled task ran the installed binary from 14:01 (a pre-run-logs branch build; its moved-aside copy survives at `%TEMP%\away-old.lYXItW`, no `away run log v1` string), so the 23:18 tick run of 4b4516 failed with no log while manual runs from the repo build logged fine. Fix: `tick_start` records `away=<version>`; `away status` names the last tick's build and warns when it lags this one (or records none); `away logs <id>` adds the no-log note when the newest file's footer end is not the job's `last_run`, reusing the D54 other-binary line. Spec §3 (logs) and §8 (status); tests `TestTickVersion`, `TestLogsNewestFileIsNotLatestRun`, `TestStatusNamesStaleTickVersion`; vet + full suite green. |
| 2026-12-14 ~12:55 | builder (TASK-334 `away logs .`), queued | not spawned yet | — | **queued** — OP: add to the queue; multi-job behaviour = listing + stderr hint (one job = exactly `logs <id>`). All 4 slots busy at queue time (PR-help-minors, PR-resume-331, PR-terminate, PR-toolpaths). Task: `../nvimos-meta/backlog/tasks/task-334 - away-logs-dot-here.md`; binding prompt: `.prompts/2026-12-14-1248-builder-muse-logs-dot.md`; worktree `../nvimos-away-team-logs-dot` / `PR-logs-dot` to be created from the then-current main. |
| 2026-12-14 ~13:10 | builder (TASK-334 `away logs .`), spawn | `opencode-go/muse-ember-1.1-free` | PID 23720 | running on `PR-logs-dot` (worktree `../nvimos-away-team-logs-dot`, from main `911653b`). OP ruling: 4-slot cap exception, start 2 more lanes. Archive: `.prompts/2026-12-14-1248-builder-muse-logs-dot.md`. |
| 2026-12-14 ~14:40 | review (TASK-334), spawn | `opencode-go/subq-savant-1.4-free` | PID 24772 | **killed** by the PM before it wrote a verdict — OP restricted this session to contributor models. Worktree untouched. |
| 2026-12-14 ~14:40 | verify (TASK-334), spawn | `opencode-go/iceman-contributor-free` | PID 4524 | **failed** — provider protocol error `messages[2].reasoning_details` (exit 1); no verdict file. |
| 2026-12-14 ~14:55 | review (TASK-334), spawn | `opencode-go/muse-spark-1.3-contributor` | PID 27460 | **failed at start** — 5-hour usage limit reached; no verdict. |
| 2026-12-14 ~14:55 | verify (TASK-334), spawn | `opencode-go/iceman-contributor-free` | PID 4524 | **failed again** — same protocol error; no verdict. Replacement decision pending (OP question). |
| 2026-12-14 ~14:45 | review (TASK-334), spawn | `opencode-go/beam-contributor` | PID 10832 | running (same family as the PM; weaker independence) on `PR-logs-dot`. Archive: `.prompts/2026-12-14-1445-review-beam-logs-dot.md`. |
| 2026-12-14 ~14:45 | verify (TASK-334), spawn | `opencode-go/beam-contributor` | PID 26632 | running on `PR-logs-dot`. Archive: `.prompts/2026-12-14-1445-verify-beam-logs-dot.md`. |
| 2026-12-14 ~15:00 | builder (hooks v1.1 spike), spawn | `opencode-go/beam-contributor` | PID 22584 | running on `PR-hooks-spike` (worktree `../nvimos-away-team-hooks-spike`, from main 5367cd3). Build-only lane: hook logger in tool/probe/hooks + CHECKLISTS Q3-Q6. No live checks. Archive: `.prompts/2026-12-14-1500-builder-beam-hooks-spike.md`. |
| 2026-12-14 | hooks v1.1 spike merge | PM | — | **done (build)** — merged `--no-ff` 3648792; build/vet/test green; no live checks run (PC-run, owner-gated). Commits 1ce2637 (hook logger + decoders), 4515abf (CHECKLISTS Q3-Q6). Worktree/branch removed. Artifact `spike.hooks.beam.md`. No cross-model review (contributor-only restriction; spike is self-contained, no internal code). |
| 2026-12-14 | TASK-334 merge | PM | - | **done** - merged `--no-ff` 4d09334, vet+full tests green in the worktree (targeted cli vet/tests green on main after stashing the in-flight config edit), installed not refreshed. Review beam-contributor VERDICT merge (no deviations/findings, same family as PM - treated as self-review); verifier beam-contributor VERDICT PASS 7/7. Commits: 29dd338 (sharing refactor), acbde0e (feature). Worktree/branch retained for now. |
| 2026-12-14 ~12:34 | builder (TASK-317 terminate) | `opencode-go/muse-ember-1.1-free` | PID 2464 | **done** — 11 commits 804ed00…ea31f6b (registry, Job Object kill, abort records/counters, cli stop/terminate, Makefile install loop, slow tests); vet/full/slow green. Archive: .prompts/2026-12-14-1234-builder-muse-terminate.md |
| 2026-12-14 ~13:08 | reviewer (TASK-317) | `opencode-go/deepseek-v4-pro` | PID 24444 | **done** — VERDICT merge, 2 minors (tautological signaled test; flush-wedge exit path). Archive: .prompts/2026-12-14-1308-review-deepseek-terminate.md |
| 2026-12-14 ~13:08 | verifier (TASK-317) | `opencode-go/glm-5.4` | PID 7596 | **done** — PASS 5/5 (stderr `signaled: 0`, exit 143, aborted log/footer/counters, install dry-run + 7 stub scenarios). Archive: .prompts/2026-12-14-1308-verify-glm-terminate.md |
| 2026-12-14 ~13:29 | fixer (TASK-317), attempt 1 | `opencode-go/qwen4-max` | PID 11804 | **FAILED at start** — OpenCode Go 5-hour usage limit; no edits. Both minors fixed directly by PM as `10f278f`. Archive: .prompts/2026-12-14-1329-fixer-qwen-terminate.md |
| 2026-12-14 | TASK-317 merge | another session / PM re-verify | — | **done** — merged `--no-ff` af910f2 (second parent `10f278f`); PM re-ran `go vet ./...` + `go test ./...` on main, all green. Install + task tick pending until uncommitted WIP in main lands (board §5) |
| 2026-12-15 | TASK-337 probe fixes + live run | claude-code (Opus 5.5), built directly on main (not delegated, no cross-model review, no prompt archive) | — | **done** — `19c5c2a`, `af3b353`, `e0a37a3`, `c6d1eac`, `c9a0bd1`. Probe fixes: measured key codes (calibration, no layout assumed), Send `{Raw}` instead of v2-missing SendRaw, SendText = VK_PACKET, own input box `tool/probe/inputbox` instead of Notepad, 15 s AHK timeout with per-run logs, `real=1` optional real-input steps, one hook log per question. Project Director ran `make research-probe real=1`: Q3-Q5 PASS (results in `tool/probe/CHECKLISTS.md`). `go vet ./tool/probe/...` clean. TASK-337 Done. |
| 2026-12-15 | TASK-337 hook log loss + target rename | claude-code (Opus 5.5), direct on main (not delegated) | — | **done** — cause: runner `Stop-Process -Force` dropped the bufio tail (log cut at 16384 bytes). Fix `d843513`: flush per line, `-stop <file>` clean exit (runner waits 3 s, then force-kills). Rename `make test-interactive` -> `make research-probe` `7d0bedb`, merged `dfe28dd`. Stop-file check: exit 0 in 3 s, summary line written. A C: disk-full error (0 bytes free) blocked the first attempt; no damage. |
| 2026-12-15 | builder `runs` (`away runs [.]`) | Claude subagent (Opus 5.5, inherited) | in-process agent | **merged** `d4c55ac`; build/vet ok, no tests (PD order). No review (PD: merge ASAP). Not opencode-go: PD asked for subagents. |
| 2026-12-15 | builder `list-table` (`away list -t`) | Claude subagent (Opus 5.5) | in-process agent | **merged** `275b2f4`; build/vet ok, no tests, no review. |
| 2026-12-15 | builder `info` (`away info`; bare `away` -> info, implicit add and `away make` prefix removed) | Claude subagent (Opus 5.5) | in-process agent | **merged** `4c76be1`; build ok, vet ran once before PD dropped vet; no tests, no review. |
| 2026-12-15 | builder `cmd-help` (`<cmd> -h` prints its section; run/runs prefix bug) | Claude subagent (Opus 5.5) | in-process agent | **merged** `278289a`; build only. |
| 2026-12-15 | builder `run-dot` (`.` for run/resume/stop) | Claude subagent (Opus 5.5) | in-process agent | **merged** `2c3c1d6`; build only; terminate/status skipped (global). |
| 2026-12-15 | builder `run-meta` (dir/target/vars from log header; info headers, `~` log paths) | Claude subagent (Opus 5.5) | in-process agent | **merged** `179b715`; build only. Cause of `-`: removed jobs. |
| 2026-12-15 | builder `runs-align` (column padding) | Claude subagent (Opus 5.5) | in-process agent | **merged** `64ca03a`; build only. |
| 2026-12-15 | builder `runs-layout` (exit-first table, age, header, id+target colour, dir right-aligned) | Claude subagent (Opus 5.5) | in-process agent | **merged** `e601ce5`; build only; worktree folder left busy (agent background process). |
| 2026-12-16 19:45 | read-only audit: code vs specs/proposals | Claude subagent (haiku, low) | background agent | **done**, no files edited by the agent; report summary in `.prompts/2026-12-16-1945-claude-haiku-spec-deviation-audit.md` |
| 2026-12-16 20:00 | proposal writer `away-spec-gaps` | Claude subagent (haiku, low) | background agent | **done**, TASK-377..382; `.prompts/2026-12-16-2000-claude-haiku-spec-gaps-proposal.md` |
| 2026-12-16 21:00 | builder `make help` descriptions | Claude subagent (sonnet, low) | background agent | **done**, help lists every target; `cmd/away` test ok; `.prompts/2026-12-16-2100-claude-sonnet-make-help-descriptions.md` |
| 2026-12-16 22:20 | proposal writer `away-loop-guard` (TASK-383..386) | Claude subagent (haiku, low) | background agent | **done**, proposal + tasks, TASK-383..386 on release26, 50 s; `.prompts/2026-12-16-2220-claude-haiku-away-loop-guard-proposal.md` |
| 2026-12-16 23:30 | researcher, harness landscape (Tavily) x2 | opencode-go/deepseek-v4.1-flash, opencode-go/mimo-v2.6-flash | bg shell | MiMo **done** (report salvaged to `doc-wip/readme.2026-12-16.away-harness-research.mimo.md`); DeepSeek **stopped** by PM at Project Director's request after ~25 min, 16 calls, no report (sources kept); `.prompts/2026-12-16-2330-research-harness-landscape.prompt.txt` |
| 2026-12-22 | builder TASK-380, 386, 395 | Claude main session (Opus 5.6) | worktrees `ps`, `resolved-folders`, `run-usage` | **done**, joined in `PR-release26-away` |
| 2026-12-22 | reviews of the three branches | `opencode-go/subq-savant-1.4-free`, `hy4-flash`, `beam-contributor` | bg shell, prepared diffs | `ps`: fix first, fixed, then ok. `resolved-folders`: fix first, 1 finding fixed, the others refuted. `run-usage`: fix first, tool output was missing from the readable log, fixed; the hidden exit code refuted (`away-resume` ignores it on purpose) |
| 2026-12-15 | installer after each merge (`make build`, then `make install`, then `make -o vet install`) | Claude subagent (Haiku 5.5) | in-process agent | **ok** x8; first two only built (PD meant install); last installed `v1.0.0-dev-ge601ce5`. Installs skipped the green vet/test gate per PD order. |
