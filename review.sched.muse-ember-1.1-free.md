# Review: PR-sched — `internal/log`, `internal/tick`, `internal/sched`, CLI wiring (4 commits on `265529b..PR-sched`)

Reviewer: Muse Ember 1.1 Free (`opencode/muse-ember-1.1-free`)
Date: 2026-12-12
Branch reviewed: `PR-sched` at `cd141de` in `../nvimos-away-team-sched` —
`35561fe` (rotating log), `a01b5e3` (tick supervisor loop), `ac64131`
(PowerShell sched task, D29), `cd141de` (CLI wiring). Diff vs `265529b`:
15 files, +1927/−40 under `internal/log`, `internal/tick`, `internal/sched`,
`internal/cli`. Frozen `internal/job/job.go` untouched, as required. This
review modifies no code; the only file written is this review.

Checked against: `away-spec.md` §5 (run contract, cap-loop), §6.1–6.2
(lifecycle, long-lived supervisor, crash markers), §7.1 start-side (battery
hysteresis start gate only, per scope), §8 (scheduling), §10 (rotated log,
`Finished`), §12 items 8–10/13; `progress.md` §3 D1 (status line), D11
(long-lived tick), D12 (blocked), D13 (log rotation), D14 (UTC), D29
(PowerShell-only scheduling, no XML), D31 (sub-make count-after-work), D32
(`AWAY_FAKE_IDLE` seam), D33 (unknown-status semantics); brief `D3` in
`initial-prompt.md` §2.2 (same long-lived decision, brief numbering) and
frozen `internal/job`, `internal/store`, `internal/runner` contracts.

Note on "§11": `away-spec.md` as committed has no §11 (numbering runs
§10 → §12, lines 215–227), so I checked brief §11 "Explicitly out of scope"
instead: no service/daemon (a logon-session process only), no intra-tick
concurrency, targets resumable/idempotent. The branch respects all three.

Verification performed (in the sched worktree, read-only except builds to
the approved temp dir):

- `go vet ./internal/log/... ./internal/tick/... ./internal/sched/... ./internal/cli/...` — clean.
- `go test ./internal/log/... ./internal/tick/... ./internal/sched/... -count=1` — PASS.
- `go test ./internal/cli/... -count=1` — PASS (73 s).
- `gofmt -l` lists every new file (whole-file CRLF diffs; `git diff --check`
  clean) — trivial, see F16.
- PowerShell probes on this machine (read-only: `Get-Command` parameter
  enumeration and in-memory `New-ScheduledTask*` object construction only;
  **no task was registered or modified by this review**) — see F1.
- Built `away.exe` to temp and ran `tool/harness` e2e with `AWAY_EXE` set
  and `HARNESS_REQUIRE_BINARY=1`: `PASS fixture/add/probe`, **`FAIL tick
  (25.991s): job not done after 25s`** (tick output: `tick complete`),
  `PASS status/cancel`, exit 1 — see F2.
- Built binary `status` with a temp `LOCALAPPDATA`: real PowerShell probe
  executed and correctly reported `task: not registered` (no `away-tick`
  task exists on this machine, consistent with F1).

## Summary

The skeleton is the right shape and several pieces are sound: D33 is
honoured (tick calls `runner.Run` directly and treats `unknown` as
uninformative), killed runs are stall-neutral with `cap-loop` at exactly 3,
UTC storage is consistent, there is genuinely no XML/`schtasks` anywhere in
production code, tests register no real task, single-quote escaping for
PowerShell arguments is correct, and the `LockFileEx`-based single-instance
lock uses the right primitive. The builder's self-flagged deviations
(nil gates open, baseline run, `RunFunc` instead of the lossy adapter) are
real; the third is correct per D33, the first two are not shippable as-is.

Three defects are each independently blocking: the generated
`Register-ScheduledTask` script uses parameter names that do not exist in
Windows PowerShell 5.1, so `away enable` cannot work at all (F1, proven
empirically); `tick-all` is a one-shot pass, not the D11 long-lived
supervisor, which breaks the harness e2e and makes the 3-infra-error rule
unreachable in production (F2, F8); and the production CLI wires **no**
idle or power gate, so tick runs jobs immediately at logon/on battery
(F3). Overall verdict: **CHANGES-NEEDED** — fix fork on PR-sched before
merge, in the order F1+F3 together (fixing F1 alone would arm F3).

What is sound and should be kept: the D1/D33 outcome machine's core
(killed-before-exit-code ordering, cap-loop counting, unknown neutrality),
`blocked` transition with reason and no stall tick (transition only — see
F4), UTC handling in tick/log/status display, D29's no-XML cmdlet-only
architecture and trigger construction, `quotePS` doubling, 30 s-bounded
PowerShell invocations, fake-PS test seams with no real registration, and
the rotating logger's single-process behaviour.

## Findings (severity-ordered)

### F1 (BLOCKER, correctness/Windows) — Register script uses non-existent `New-ScheduledTaskSettingsSet` parameters; `away enable` cannot succeed on real PowerShell

`internal/sched/sched.go:216` emits
`-DisallowStartIfOnBatteries:$false -StopIfGoingOnBatteries:$false …
-MultipleInstancesPolicy IgnoreNew`. None of those three parameter names
exists in the Windows PowerShell 5.1 `ScheduledTasks` module. Enumerating
`(Get-Command New-ScheduledTaskSettingsSet).Parameters.Keys` on this
machine gives `AllowStartIfOnBatteries`, `DontStopIfGoingOnBatteries`,
`MultipleInstances`, `WakeToRun`, `StartWhenAvailable`, `Hidden`,
`ExecutionTimeLimit` — and no `DisallowStartIfOnBatteries`,
`StopIfGoingOnBatteries`, or `MultipleInstancesPolicy`. Those are the
**XML element / CIM property** names (the settings object's
`CimInstanceProperties` do include `DisallowStartIfOnBatteries` and
`StopIfGoingOnBatteries`), transcribed into cmdlet position. Executing the
builder's settings line verbatim fails with `NamedParameterNotFound` and
leaves `$s` null; executing the corrected line
(`-AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit
(New-TimeSpan -Seconds 0) -StartWhenAvailable -WakeToRun -MultipleInstances
IgnoreNew -Hidden`) succeeds and yields `ExecutionTimeLimit=PT0S`,
`WakeToRun=True`, `StartWhenAvailable=True`, `Hidden=True`. Trigger and
action construction (`-AtLogOn`; `-Once -At (Get-Date)
-RepetitionInterval 15m`, repetition duration empty = indefinite; action
`tick-all`) was verified valid.

The builder faithfully implemented spec §8's parameter list
(`away-spec.md:202`), which makes the same transcription error, and
`internal/sched/sched_test.go:43-47` asserts the wrong strings, so the
suite is green over a script PowerShell rejects. PM must amend spec §8
and §12 item 9 (`away-spec.md:239`) to the real cmdlet names —
`DisallowStartIfOnBatteries=false` ⇔ `-AllowStartIfOnBatteries`,
`StopIfGoingOnBatteries=false` ⇔ `-DontStopIfGoingOnBatteries`,
`MultipleInstancesPolicy` ⇔ `-MultipleInstances IgnoreNew` — and the fixer
updates code and test oracle together. Related, same root cause: the
status script reads `$task.Settings.MultipleInstancesPolicy`
(`internal/sched/sched.go:178`), but the real property is
`MultipleInstances`, so `InstancesIgnoreNew` always reads back
false/blank on a real task (`WakeToRun` at line 177 is a real property and
is fine).

### F2 (BLOCKER, spec conformance) — `tick-all` is a one-shot pass, not the D11 long-lived supervisor; harness e2e fails

Spec §6.2 (`away-spec.md:165-169`), brief D3 and `progress.md` D11
(`progress.md:99`) require a long-lived supervisor: started at logon,
runs jobs back-to-back, re-evaluates gates between jobs, exits only when
the queue is empty or a stop condition hits. `internal/tick/tick.go:127-173`
instead loads once (`:143-147`), runs each picked job at most once
(`:160-171`), and returns. Jobs that stay `yes`, jobs added mid-pass, and
jobs gated by an active user/battery are all abandoned to the next
15-minute trigger. The package header even sells this as a "supervisor"
while `Run`'s own comment (`:124-126`) describes returning when "a gate
fails" — the two comments contradict each other.

Consequence, proven: `tool/harness/e2e.go:109` seeds 2 todos, the fixture
consumes one per real run (`tool/harness/fixture.go:99-101`), and
`tickUntilDone` (`e2e.go:293-326`) starts one `tick-all` and polls for
`done`. The shipped tick exits after one unit (`tick complete`), the job
stays `active` at count 1, and the step fails after 25 s (my run above).
`progress.md`'s "e2e tick reaches done" (wave-D builder row) can only have
come from repeated manual invocations; the lasting harness check as
written does not pass. `TestRunYesToDoneEndToEnd`
(`internal/tick/tick_test.go:274-303`) encodes the deviation by calling
`Run` twice by hand — it tests the workaround, not the contract.

Fix direction (PM's call on shape): loop inside `Run` — re-load, re-pick,
run, until no runnable jobs remain or ctx/stop fires, with a sleep/backoff
between passes when gated or empty-but-not-drained, always honouring ctx.
That also fixes F8's in-memory infra map. The harness kill-after-done
path stays safe: queue-empty exit makes the process end by itself.

### F3 (BLOCKER if enableable, correctness/safety) — Production tick wires no idle or power gate; gates fail open

`internal/cli/tickall.go:53-57` builds `tick.Options{Store, Log, Idle:
idleSource()}` — `Power` is never set, and `Idle` is nil unless
`AWAY_FAKE_IDLE=1` (`:69-77`). In `internal/tick/tick.go:198,209` both
gates are skipped entirely when nil, a choice the Options comment
(`:77-80`) states plainly ("deliberately fails OPEN"). So production
`tick-all` today runs jobs immediately: at logon (user by definition just
active — exactly when §7.3's 10-minute `GetLastInputInfo` gate in v1
should block), while the user works, and on battery at any percent (§7.1
start ≥35% while discharging; the task itself is created with
`DisallowStartIfOnBatteries`-intent false, so nothing else stops it).
Nothing is logged when a gate is unwired, so `away.log` cannot
distinguish a gated run from an ungated one.

Risk assessment: today this is partially masked by F1 — `away enable`
cannot register a task, and no `away-tick` task exists on this machine —
but manual `tick-all` runs ungated now, and the moment F1 is fixed
without F3, logon + 15-minute triggers run user jobs unattended with the
two defining safety gates of the product (§1) absent. Wire fail-closed
placeholders until wave E (an `IdleSource` returning zero time — the
frozen contract already defines zero as fail-closed,
`internal/job/job.go:107-109` — and a `PowerChecker` that at minimum logs
loudly), or refuse with a clear error; log an explicit
`gate_unwired` warning on every ungated start in the interim. Do not ship
an enable-able task until both gates are wired. (`AWAY_FAKE_IDLE=1`
selecting the fake is the D32 seam and is fine; note `tick.go:23-26`'s
"production code ignores the variable" is inaccurate at system level —
the shipped binary honours it via `tickall.go:72-77`.)

### F4 (MAJOR, correctness/spec) — `blocked` is sticky: never retried, contrary to D12/brief D5

`unreachable()` → `StateBlocked` is implemented well (reason recorded,
no stall tick, `internal/tick/tick.go:184-195,349-371`), but `pickable`
(`:373-383`) only returns `StateActive`, and nothing anywhere transitions
`blocked → active` except manual `away resume`
(`internal/cli/cancel.go:309-322`). A transient outage at the logon tick
(the common case: network/removable drive not yet mounted) permanently
parks the job; brief D5 requires "deferred, retried next tick"
(`initial-prompt.md:100`); the tick package comment claims "recoverable"
(`tick.go:16`) with no recovery path. Fix: include blocked jobs in
re-picking, re-check reachability, clear to active and run when reachable,
stay blocked (without re-logging `state_changed` every pass) when not.
Test the transition both ways; today only the transition *into* blocked
is tested (`tick_test.go:250-272`).

### F5 (MAJOR, spec conformance) — `WakeToRun`: not set on create, clobbered on update

Spec §8 (`away-spec.md:200,202`) requires the protective settings set
explicitly as cmdlet parameters, `WakeToRun` included, and requires the
update path to read existing settings and change only away's own, never
clobbering a user's `WakeToRun` tweak (§12 item 9 repeats this). The
builder does the opposite on both halves: `buildRegisterScript`
(`internal/sched/sched.go:211-220`) never sets `-WakeToRun` on the stated
grounds that it is "NOT settable by away" (`:15-17`), and every `Enable`
re-registers with `-Force` and a fresh settings object (`:218`), which
resets a user-set `WakeToRun=true` to the default false. The stated
premise is factually wrong on this machine: `-WakeToRun` is a real
`New-ScheduledTaskSettingsSet` parameter (see F1 probe; construction with
it succeeds, `WakeToRun=True`). Net effect as shipped (once F1 is fixed):
new tasks never wake the machine — defeating unattended wake-to-run — and
re-running `enable` silently undoes the manual GUI fix the CLI itself
tells the user to make (`internal/cli/sched.go:16-18`). Correct shape:
set `-WakeToRun` when creating; on re-register, read the existing task
(`Status` already reads `Settings.WakeToRun`) and carry the user's value
over. `TestStatusScriptContainsWakeReadAndReminderData`
(`sched_test.go:158-165`) is misnamed and enshrines the bug by asserting
the register script must *not* contain `WakeToRun`.

### F6 (MAJOR, correctness) — Task-name resolution forks duplicate tasks; `disable` may target the wrong one

Spec §8/`progress.md` D2 tension first: spec names the task
`away-tick-<username>` (`away-spec.md:199`); the PM's D2 row prefers plain
`away-tick` with a username fallback (`progress.md:91`). The builder
follows D2, but the resolution logic (`internal/sched/sched.go:129-141`)
treats "plain name exists" as "taken by someone else" without ownership
evidence. Re-running `enable` when our own plain task exists therefore
switches to `away-tick-<user>` and leaves the plain task enabled — two
tasks firing `tick-all` at logon and every 15 min (the per-task
`IgnoreNew` no longer dedups across tasks; only the tick lock saves
correctness). Worse, when only the suffixed task exists, the loop finds
no plain line and re-creates the plain task; and `resolveName`
(`:194-206`) returns the first matching line in probe order, so with both
tasks present `disable`/`status` may act on the stale plain task while
the suffixed one keeps running. Tests cover only empty→plain and
plain→suffixed (`sched_test.go:61-88`); the suffixed-only and both-present
cases are untested. Simplest correct fix: always use the spec name
`away-tick-<username>` (and amend D2), or resolve in suffix-first order
with an ownership check (existing action's exe path) before adopting the
plain name. Case-sensitivity of the Go string compares (`:137,202`)
against Windows' case-insensitive task names is a minor adjacent wart.

### F7 (MAJOR, correctness) — Stale-snapshot persist clobbers concurrent state changes (cancel during tick)

`tick.Run` snapshots jobs once (`tick.go:147`), then `persist`
(`:440-450`) blindly replaces the stored record with the snapshot-derived
value, ignoring the current record its `Update` closure receives. A job
cancelled (or resumed/re-added) between pick and run is overwritten back
to the snapshot — including before the run even starts, since the crash
marker persist (`:224-228`) writes the stale record too. Cancel-during-run
polling (`cancel-<id>.req`, brief D11) is wave E, but the lost-update
window needs no polling to fix the worst of: re-load and re-check state
at `runOne` start (skip if no longer active), and merge tick-owned fields
into the current record on outcome persist instead of replacing it. No
test exercises a concurrent mutation during a tick pass.

### F8 (MAJOR, correctness) — "3 consecutive infra errors → failed" is unreachable in production

The infra counter is an in-memory `map` allocated fresh per `Run` call
when the caller passes none (`tick.go:156-159`), and the CLI never passes
one (`tickall.go:53-57`). With one pass per process and each job attempted
once per pass, the count can never exceed 1, so spec §6.1's
"`failed`: … or 3 consecutive infra errors" (`away-spec.md:160`) cannot
fire via the shipped binary. `TestInfraErrorsFailAfterThree`
(`tick_test.go:430-447`) passes only because the test shares the map
across three `Run` calls — exercising the long-lived-supervisor usage the
production wiring does not provide (see F2). Fix by persisting the counter
on the job record (PM contract change to `internal/job`) or by the F2 loop
with backoff; either way add a CLI-level test through `tick-all`.
Adjacent: a non-infra `rerr` fails the job immediately on first
occurrence (`tick.go:277-281`), bypassing the 3-error rule for error
classes the runner can return that are neither `ErrIncomplete` nor
`ErrKillFailed` (e.g. its generic wait-error path,
`internal/runner/runner.go:308-310`).

### F9 (MEDIUM, spec fidelity) — Baseline run: I disagree with the choice as shipped

The builder's flagged deviation (`progress.md` wave-D row): a first
informative `yes` with a count and no prior `last_count` sets the baseline
with **no stall tick** (`tick.go:321-323`). In isolation the instinct is
right — non-decrease needs a predecessor. As shipped I disagree, for two
reasons. (1) A predecessor exists and is discarded: the admission probe
returns a count (`internal/cli/add.go:202-205` consumes `Remaining` but
never stores `Count`), and spec §5.1 says a completed run's line becomes
`last_count`; from the user's seat (§12 item 8) a zero-progress job then
stalls on the **4th** completed run (baseline, tick 1, 2, 3), not the
spec's "3 consecutive completed runs" (§6.1, `away-spec.md:159`).
(2) It is asymmetric with the count-less path, which ticks from the first
run and stalls on the 3rd (`tick.go:331-334`) — counted jobs get a free
run that count-less jobs do not. PM should pick one normative rule and
test it from acceptance: preferred — seed `last_count` from the probe at
`add` (one-line cli change), letting tick's nil-baseline remain only for
legacy records; acceptable alternative — count the baseline as stall
tick 1 uniformly. Either way the current silent 4-run behaviour should
not ship undocumented.

### F10 (MEDIUM, spec/Windows) — Refusal message cannot obtain the holder's pid on Windows

Spec §6.2 requires `already running (pid N)` (`away-spec.md:169`).
`holderPID` (`internal/cli/tickall.go:81-93`) re-reads `tick.lock` through
a fresh handle, but the store's own `ReapStale` documentation states that
on Windows a second handle cannot read a `LockFileEx`-held range
(`internal/store/lock.go:258-260`), and the lock covers the whole file
(`internal/store/lock_windows.go:55-62`). On the primary platform the
read is therefore expected to fail and the message degrades to
`already running (pid unknown)`. `TestTickAllSecondInstanceRefuses`
asserts only the `already running (pid ` prefix, so the Windows suite
stays green over the defect. Fix: holder also writes its pid to a separate
unlocked pidfile after acquiring (best-effort), refusal reads that; assert
a numeric pid in the test.

### F11 (MEDIUM, correctness) — Log rotation drops the current line on rotation failure; cross-process rotation races

`internal/log/log.go:67-69`: if `rotateIfNeeded` returns an error, `Log`
returns **without writing** — contradicting its own comment ("keep trying
to append even if rotation failed"). Rotation errors are exactly what
contention produces: intermediate renames ignore errors (`:107-110`),
and on Windows a rename onto an existing destination fails, so two
processes (tick + any CLI command sharing `away.log`, each with its own
`Logger` and in-process mutex only) can drive the final rename to failure
and lose lines until rotation next succeeds — silent observability loss
under concurrency. Single-process behaviour (1 MiB threshold, `.1`–`.3`
kept, UTC lines, one `O_APPEND` write per line) is correct and tested.
Fix: on rotation failure, append to the current file anyway; ideally
serialize rotation cross-process (the store lock primitive exists) or
tolerate rename-onto-existing per-step. Untested: rotation-error path,
two `Logger` instances, missing state dir (first `tick_start` on a fresh
dir can be lost since nothing creates it before the first log).

### F12 (MEDIUM, correctness) — Power-gate error falls through open; gate boundaries untested

Inconsistent failure modes: idle unknown fails closed (`tick.go:200`),
but a `PowerChecker.Status()` error logs `gate_power_error` and **falls
through to run** (`:211-212`). Spec §7.1 makes *unknown battery* (255)
no-restriction via the `Unknown` flag — that is an argument for treating
a checker error as unknown, but it should be a stated decision, not an
accident of control flow, and it deserves the same loud warning §7.1
prescribes for 255. The start-gate expression itself
(`OnAC || Charging || Unknown || Percent >= 35`, `:214`) is the correct
§7.1 start-side rule, including the exact-35 boundary. Boundary coverage
is absent: tests use only `Percent:10` vs AC (`tick_test.go:241-248`) —
34/35, charging-at-10, unknown-at-10, zero-time `LastRealInput` fail-closed
all untested. (Stop-side hysteresis — two consecutive <30% readings 10 s
apart — is out of this wave's start-side scope and correctly absent; the
generic non-cap `KilledBy` branch at `tick.go:285-296` will handle
wave-E battery/activity kills stall-neutrally when they exist.)

### F13 (MEDIUM-LOW, spec) — No per-job/`ui.lock`; UI-first pass can starve CPU jobs

Spec §6.2 requires `jobs.lock` only around mutations **and** a per-job
lock per run (`away-spec.md:167`); brief D11 adds `ui.lock` serializing
UI jobs. Tick acquires neither (`AcquireJobLock`/`ui` never called in
`internal/tick`). The global `tick.lock` does prevent concurrent runs
today, so the practical risk is limited to spec fidelity and to any
future non-tick runner. The UI handling inverts OPEN-9's intent ("one run
at a time; `ui.lock` serializes UI jobs only", `away-spec.md:261`):
`hasUI → uiOnly` (`tick.go:153-155`) runs *only* UI jobs whenever any UI
job is active, so a persistent UI job starves all CPU jobs pass after
pass. `TestRunUIAndNonUIDoNotMix` enshrines this reading. Prefer:
per-job lock around the run, UI jobs additionally under `ui.lock`, CPU
jobs never excluded merely because a UI job exists (sequencing decides
order, both kinds progress across passes).

### F14 (LOW-MEDIUM, spec fidelity) — Crash marker: `run_pid` always 0; reap errors swallowed

Tick persists `RunningSince` but writes `RunPID = 0` before and after
(`tick.go:224-225,254-255`; `omitempty` then omits it from JSON), so the
spec §6.2 marker pair (`away-spec.md:168`) is half-populated and brief
D10's pid+creation-time verification is impossible — the frozen
`job.Job` has no `run_pid_created` field and `runner.RunResult` carries
no child pid, so this is partly a PM contract gap, not builder-only.
Age rule itself (older than `max_run + margin` ⇒ reap, log `reaped`,
stay active) matches spec §6.2/§12 item 13, with a reasonable invented
24 h bound for `max_run=0` (`:420-423`). Two nits: `reapCrashMarkers`
discards the `WithLock` error entirely (`:408`), and because a fresh
marker does not exclude the job from `pickable`, an unreaped job runs
anyway — safe only because holding `tick.lock` proves the predecessor
dead; say so in a comment. Note the interplay with runner limitations
(orphaned make after tick death is the pre-existing exec-wave issue;
targets are resumable/idempotent per §5).

### F15 (LOW, clarifications for PM) — Two stall-machine edges to pin down

(a) Pairwise decrease resets fully even when counts oscillate
(5, 6, 5, 6… never stalls: each drop vs the *previous* run resets,
since `LastCount` is overwritten upward on non-decrease,
`tick.go:324-329`). This reading is spec-literal ("has not decreased"
per run) but PM should confirm it is intended vs net-progress. (b) An
`unknown` completed run does not reset `ConsecutiveTimeouts`
(`tick.go:342-345`), so cap, cap, unknown(exit 0), cap stalls as
`cap-loop`. D33's "same as a killed run" supports the builder; §5's "no
completed run in between" cuts the other way since an exit-0 unknown *is*
a completed run. Either reading is defensible — record the choice.
Also: infra-error runs set `LastRun` (`tick.go:266`) though no run
started, against `job.go:47`'s "last completed or killed run"; cosmetic.

### F16 (LOW, hygiene) — Dead code, ignored args, formatting

`Task.Name` is never consulted (`sched.go:62` — all paths use
`DefaultName`/`userName()`); `Task.timeout()` (`:81-86`) is dead,
duplicated by `run()` (`:88-100`); `scheduler()`'s error return can never
fire (`internal/cli/sched.go:20-26`), leaving dead error branches;
`runEnable`/`runDisable` ignore trailing args and `runTickAll` drops
them in routing (`internal/cli/cli.go:116`), so `away enable junk` /
`away tick-all junk` succeed silently; `tick complete` prints even when
the pass was gated and nothing ran (`tickall.go:65`). `Enable` never
calls `Enable-ScheduledTask` — acceptable since `Register-ScheduledTask`
creates enabled tasks, but an explicit enable after register would make
re-enable-after-disable independent of registration semantics. New files
are CRLF throughout (`gofmt -l` lists all of them); normalize before merge.

## Per-area verdicts

| Area | Verdict | Basis |
|---|---|---|
| Correctness | **CHANGES-NEEDED** | F1 (enable script invalid), F2/F8 (one-shot + unreachable infra rule), F4 (blocked sticky), F6 (duplicate tasks), F7 (lost update) |
| Spec conformance | **CHANGES-NEEDED** | §6.2 long-lived (F2), §6.1 infra/sticky-blocked (F4/F8), §7.1 start gate unwired in production (F3), §8 WakeToRun + update-preserve + parameter names (F1/F5), §6.2 marker pair (F14). Met: §5 cap-loop at 3, killed stall-neutral, D33 unknown via direct `runner.Run`, D29 no-XML architecture, D14 UTC, §11 out-of-scope respected |
| Test coverage | **CHANGES-NEEDED** | Green suite, wrong oracles: fake-PS string asserts encode F1's invalid names and F5's missing `WakeToRun`; no real-PS parse/execution test of any generated script; harness e2e fails (F2); infra production path, blocked retry, name-resolution cases, power/idle boundaries, holder-pid-on-Windows, log rotation failure/concurrent — all untested (F4–F13) |
| Windows risks | **CHANGES-NEEDED** | F1 proven on PS 5.1 here; status property name wrong (F1); scripts rely on last-command exit codes without `$ErrorActionPreference='Stop'` — proven above that a failing cmdlet mid-script still exits 0 when a later command succeeds, so register failures must not depend on statement position; `MultipleInstancesPolicy` readback always false. Mitigations already right: `quotePS` single-quote doubling is injection-safe for both args (exe path, task name incl. `USERNAME`-derived), UTF-8/argv delivery of the simple probe script verified working via real `status`; the double-quote-bearing status-query script remains unverified end-to-end (needs a task to exist — owner-gated smoke). Ambient `powershell`/`make` PATH resolution under a scheduled task (vs captured env, brief D5; `EnvRef` is never set by any wave and tick ignores it, `tick.go:367`) remains a deployment risk inherited from earlier waves. 30 s PowerShell timeouts and whole-file `LockFileEx` are the right primitives |

## Notes on the prompted focus areas

**D1/D33 state machine.** Core fidelity is good: killed checked before
exit code (cap-kill exit 1 ≠ failed), `cap-loop` exactly at 3 consecutive
cap-kills with `ConsecutiveTimeouts` persisted, reset on completed
`yes`/`no`, `unknown` leaves `last_count`/`StallTicks` untouched per D33,
count-less `yes` degrades to tick-counting per D1, nonzero → `failed`
with `Finished` anchored via `ApplyState`. Disagreement is confined to
F9 (baseline) plus the two clarifications in F15. Table test
(`tick_test.go:74-229`) is genuinely good; its gaps are the
acceptance-level stall count (F9) and unknown-vs-cap-streak (F15b).

**Gates (nil `IdleSource`/`PowerChecker`).** Assessed in F3/F12: fail-open
by design for testability, unacceptable for an enable-able production
binary. The in-tick logic when sources *are* wired is correct start-side
(idle fail-closed on zero/future timestamps; power ≥35/charging/AC/unknown
allowed), and gates are re-evaluated per job. Stop-side (§7.1 <30% ×2,
activity grace) is wave E by scope.

**PowerShell correctness / injection / no XML (D29).** No XML anywhere in
production code (grep clean; the only `.xml`/`schtasks` strings are the
test's negative asserts) — D29's architecture is met. Injection via args
is safe: every interpolated value (name, exe, username suffix) goes
through `quotePS` (`sched.go:113-116`), templates are otherwise static,
and `-Argument 'tick-all'` is a literal. Correctness of the cmdlet text
is not (F1, F5, F6): three parameter names and one property name are
wrong against PS 5.1, `WakeToRun` handling contradicts §8 both ways, and
`Enable-ScheduledTask` is unused (harmless). **No real task registration
occurs in tests** — verified: sched tests inject `fakePS`, CLI tests
inject `stubScheduler`/`failingScheduler`, including the updated routing
and status tests. The cost of that safety is that no generated script has
ever executed; add a PS parser-API test (`[Parser]::ParseInput`) and a
parameter-existence assert (both read-only) as the lasting middle ground,
plus an owner-gated create/use/delete smoke for one review-named task.

**Single-instance lock.** Primitive correct (`LockFileEx` via store,
held whole session, OS-released on death, 100 ms refuse window);
lock-ordering vs `jobs.lock` is consistent (tick → jobs) with no
inversion. Defect is only the pid readout (F10) and the missing
`Touch` heartbeat, which is harmless: heartbeat staleness is only
consulted after the OS lock is proven free (`internal/store/lock.go:107-129`).

**Log rotation.** Format, UTC, 1 MiB/3-file rotation, per-line append are
right (D13); the failure path drops lines and cross-process rotation is
racy (F11). Two `Logger` instances in one `tick-all` process (store's via
`openStore`, tick's via `tickall.go:55`) have separate mutexes — share one
instance while fixing F11.

**UTC (D14).** Clean: tick `now()` forced UTC (`tick.go:97-102`),
`LastRun`/`RunningSince`/`Finished` stored UTC, log timestamps UTC,
status converts task times to local for display
(`internal/cli/sched.go:82-85`), reap comparisons are instant-based.
Residual: PowerShell `'o'`-format times without offset (never-run
`DateTime.MinValue`, unspecified-kind locals) fail RFC3339 parsing and
degrade to `never`/`unknown` rather than erroring (`sched.go:240-247`) —
acceptable degradation, worth one test case. `parseStatus` handles
7-digit fractional seconds and offsets correctly (tested).

**Can the e2e tick path hang?** Not indefinitely as shipped — and that is
the problem in miniature. The one-shot tick always terminates (bounded
by gates returning, per-run caps, and store-lock timeouts), so the
harness tick step cannot hang forever; instead it **fails by timeout**:
process exits after one unit, harness polls the full 25 s, job still
`active` (empirical run above; step ctx also caps it at 40 s and the
harness kills the already-dead process). Residual production hang
vectors, all bounded or operator-chosen: `max_run=0` jobs (runner imposes
no cap; PT0S task limit never rescues; §5 explicitly permits 0 — accepted
risk, note it), SMB `os.Stat` latency in `unreachable()` (ctx-blind,
tens of seconds per job worst case), and long multi-job passes at
20 min/job (intended sequential semantics). When F2 is fixed, the loop
must keep ctx-checked sleeps between passes so both the harness step
budget and Ctrl-C remain responsive.

## Recommended fix order

1. **F1+F5+F6 together** (one sched rework): correct cmdlet parameter
   and property names per amended spec §8; create with `-WakeToRun`,
   preserve on update; kill the duplicate-task resolution (single
   canonical name or suffix-first with ownership check); add
   `$ErrorActionPreference='Stop'` to generated scripts (keeping
   explicit `-ErrorAction SilentlyContinue` on probes); tests assert the
   *real* PS 5.1 names plus a parser-API test. Do not enable per F3.
2. **F3**: wire fail-closed gate placeholders + loud `gate_unwired`
   logging in cli tick-all before any task can be registered by users.
3. **F2+F8+F4**: real supervisor loop (re-load/re-pick, ctx-aware
   backoff, queue-empty exit, blocked retry), persisted infra counter,
   harness e2e green as the lasting proof.
4. **F7, F9, F10, F11, F12** correctness round with the tests named in
   each finding; F13–F16 as PM directs.

## Verdict

**CHANGES-NEEDED.** The wave's architecture (seams, D29 cmdlet-only
scheduling, D33 tri-state consumption, UTC, lock primitive, no-XML, safe
test seams) is right and worth keeping, but the shipped artefacts do not
yet run on Windows (`enable` script invalid), do not yet supervise
(one-shot tick; harness red), and do not yet gate (production tick
ungated). A fix fork on PR-sched addressing F1–F3 at minimum, then
F4–F8, should be re-reviewed before merge.
