# Away Team — Implementation Brief (PM)

**Status:** DRAFT v3 — awaiting the owner's final go. **No code, no delegation, no spike runs
until the owner says go.** (Building the §12 interactive tests is allowed after go; *running*
them is owner-gated, spec §12.)

**Author:** DeepSeek V4.1 Flash Free (`opencode/deepseek-v4.1-flash-free`), written
2026-12-12 11:20 local. Per `CLAUDE.md`, every agent-written file names its author model in the
header or the file name.

**Supersedes:** v2 (`initial-prompt.md`, archived byte-for-byte as
`.archive/initial-prompt.v2.2026-12-12_1120.md`). v3 folds the four Sonnet must-fixes on v2
(D25–D28), the DeepSeek findings D16–D24, the owner's tick-lifetime and UI answers, and the
standing delegation rule. Where v2 and a review disagreed, the decision below wins and the loser
is named. If you are a reviewer and disagree, say so in your review file; the PM decides and
records it in `progress.md`.

## Project rule: dated reviews and `.archive/`

This is a project rule, binding for the PM and every agent.

- Reviews, feedback, reports and superseded drafts carry date and time in the file name:
  `<name>.<agent-tag>.YYYY-MM-DD_HHMM.md`: the date comes after the agent tag (local time,
  when written).
- A review covers one document and is named after it, next to it:
  `<document>.<agent-tag>.YYYY-MM-DD_HHMM.md` (`away-spec.md` is reviewed in
  `away-spec.<agent-tag>.<date>.md`; the brief is reviewed in
  `initial-prompt.<agent-tag>.<date>.md`). Never write into another agent's review.
- Finished or superseded files move to `.archive/`, at the same relative path they had in the
  project (`x/y.md` becomes `.archive/x/y.YYYY-MM-DD_HHMM.md`). No `reviews/` folder.
- Review files named below or elsewhere without a date are in `.archive/` under the same name
  plus the date before `.md`.

## 0. Sources, in precedence order

1. `away-spec.md` — the binding specification. Where this brief deliberately deviates, it is
   marked **spec amendment** and needs the owner's yes at the final go.
2. This brief (`initial-prompt.md`) — binding decisions on every OPEN item, architecture,
   workstreams, coordination (§7). Decision ids are defined and kept in `progress.md` §3; this
   brief restates them for builders and cites them by id only.
3. Feedback (reasoning on record, not binding):
   - `.archive/away-spec.gemini-3-flash-preview#google.2026-12-12_1026.md`
   - `.archive/away-spec.mistral.2026-12-12_0945.md`
   - `.archive/away-spec.deepseek-v4.1-flash-free#opencode.2026-12-12_1032.md`
   - `.archive/initial-prompts.muse-ember-1.1-free.2026-12-12_1047.md` (brief v1)
   - `.archive/initial-prompts.gemini-flash-latest.2026-12-12_1048.md` (brief v1)
   - `.archive/initial-prompt.gemini-3-flash-preview#google.2026-12-12_1049.md` (brief v1)
   - `.archive/initial-prompts.deepseek-v4.1-flash-free.2026-12-12_1051.md` (brief v1)
   - `initial-prompt.claude-sonnet-5-5#anthropic.2026-12-12_1056.md` (brief v2; source of
     D25–D28)
4. Working rules adapted from `~/ws/nvimos-*` (see §8; only what applies to a Go CLI built by
   several agents — Flutter/Neovim specifics deliberately not taken).

---

## 1. Product summary

`away.exe` is a Go CLI for Windows 11. It accepts Makefile jobs (`away <target> VAR=value ...`),
probes them under `DRY=1`, stores accepted jobs, and runs them unattended when the machine is
idle, on AC or above the battery floor, and the user is not actively working. It is a queue in
the spirit of `at`/`batch` with probe-based admission and a stall guard.

Core loop: **probe → accept → wait for idle → run → re-probe (or read the run's own status
line) → repeat until `remaining work=no`, stall, failure, block, or cancel.** Inside one user
session the loop lives in a single long-lived `tick-all` process (D3), so "repeat" means the
next job in the same process, not a new process per pass.

---

## 2. Decisions (binding for this build unless marked OWNER)

> **Decision ids are stable and live in `progress.md` §3.** D1–D14 are the ids this brief
> introduced. D16–D28 are later PM-accepted decisions recorded in `progress.md` §3.4 and cited
> here by id. This brief never renumbers and never mints an id; a changed decision updates its
> single row in `progress.md`, and every citation keeps the same number. The rows below are the
> build-facing restatement, one per id.

### 2.1 The spec's OPEN questions

| # | Question | Decision | Source / note |
|---|---|---|---|
| 1 | Make environment | **Git Bash (Git for Windows) GNU make on PATH.** Invoke the resolved `make.exe` directly, no shell wrapper. Recipes must be POSIX-shell compatible. WSL out of scope (drvfs/CRLF/path translation). | All reviews agree. |
| 2 | `mo` duration | **30 days fixed.** `0` and negatives rejected for `--older-than`/`--max-run`; `--max-run 0` means "no cap" and must be said in `--help`/docs. No fractions. One duration type in code (D21). | All reviews. |
| 3 | Activity-run gap | **60 s**, a named constant. | All reviews. |
| 4 | Injected flags | Keyboard: `LLKHF_INJECTED` 0x10 **or** `LLKHF_LOWER_IL_INJECTED` 0x02 ⇒ injected. Mouse: `LLMHF_INJECTED` 0x01 **or** `LLMHF_LOWER_IL_INJECTED` 0x02 ⇒ injected. Decoder unit-tested; live behaviour confirmed by the §12 spike (W0). **Documented caveat (D23):** RDP sessions, pen/touch, the on-screen keyboard and some touchpad drivers set the injected bit, so such a user looks idle. Treat a sustained non-away injected stream as activity; the exact policy is an open design point for W5, never a silent assumption. | Gemini + Mistral + DeepSeek; D23 from DeepSeek. |
| 5 | Probe modification check | **Include, as a tripwire, not a guarantee.** Snapshot = **directory mtimes + file count** before/after the probe (not a per-file walk). Include `.git`; exclude OS/sync artefacts (`Thumbs.db`, `desktop.ini`, OneDrive temp files) and the Makefile set. Document: the probe is a trusted-target mechanism; out-of-tree writes are invisible. The same tripwire covers `make -pq`/`-pn` discovery, which is not side-effect free (D14). | Mistral + DeepSeek + Muse-review over Gemini (full walk) and brief v1 (per-file, `.git` excluded). |
| 6 | `--max-run` | **Include** as an `add` flag (flags before target only), default 20m. Stored and passed as one duration type, never re-parsed from a string (D21). | All reviews. |
| 7 | Prune default | **30 days, terminal states only** (`done`/`failed`/`cancelled`/`rejected`), **age = time since `Finished`** (the moment the job entered its terminal state — D20), never `active`/`stalled`/`blocked`. Ship `--dry-run` preview. | Mistral + Muse-review; D20 from DeepSeek. |
| 8 | Long-path check | **Warn, do not reject.** Threshold is **≥260 UTF-16 code units** of the absolute path, not `len()` bytes (D21). Makefile output paths are unknowable; warn at add/status, let a real make failure surface. | Mistral + DeepSeek + Muse-review over brief v1/Gemini. *(spec amendment)* |
| 9 | UI vs non-UI concurrency | **No concurrency in v1:** one run at a time per tick session. `ui.lock` still serializes UI jobs across sessions. Revisit only with intra-tick concurrency, which v1 does not have. | DeepSeek/Muse-review refine brief v1. |

### 2.2 Decisions the reviews forced (new)

| # | Decision | Why / source |
|---|---|---|
| D1 | **Status line on every run.** The target prints `remaining work = yes\|no [count=N]` at the end of dry runs *and* real runs; the `count` is computed **after** the work in that same run (D27; canonical pattern §2.5). away parses it from the run's own output when present; after a *completed* run without one, away re-probes once. Killed runs (cap/battery/activity/cancel) print nothing, never re-probe, and are **stall-neutral**. `count=` is optional; without it, stall = 3 consecutive completed runs ending `yes`. With it, stall = 3 consecutive completed runs with count not decreased. **A job that hits its run cap is not stall evidence, but it is not free either:** 3 consecutive cap-kills with no completed run in between ⇒ `stalled` with reason `cap-loop` (D26). `last_count`'s source is this line. | DeepSeek §1.1 (blocker), hybrid fallback keeps existing Makefiles working; D26 from Sonnet, D27 from Sonnet + `progress.md`. **OWNER:** confirm the contract change (including `count`-after-work). |
| D2 | **The stall guard counts only completed runs.** A cap-kill is expected, not evidence of a stall. Cap-kills are counted separately as `consecutive_timeouts`, which reach the limit at **3** and mark the job `stalled` (`cap-loop`) — this is the only path where a kill can stall a job. | Mistral §2; D1 makes the completed-run rule free; D26. |
| D3 | **`tick-all` is LONG-LIVED for the session** (owner decision, 2026-12-12; `progress.md` D11). One process per user runs from logon (started by the task trigger or manually) to logoff, or exits earlier when the queue has no runnable job and no active run (queue-empty exit; the next logon/periodic trigger or manual `tick-all` starts it again). The 15-min periodic trigger is a safety net, not the loop's heartbeat: if a session is already running, the trigger is a no-op (`IgnoreNew`). A second manual instance refuses with "already running (pid N)". Idle/activity/battery are re-evaluated continuously by the session between jobs, never by the OS ONIDLE trigger; between sessions, `GetLastInputInfo` is the start gate. The v2 wording "one session pass, then exit" is **removed** — it contradicted `progress.md` D11 and is superseded. A Windows service / permanent daemon remains out of scope (§11). | Owner via `progress.md` D11/D6; resolves the contradiction Sonnet must-fix 2 named. |
| D4 | **Kill primitive = Windows Job Object** (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, `TerminateJobObject`) per run. `taskkill /T` is only a logged fallback (nested-job failure), and it verifies **PID + process creation time** before killing, because PIDs are reused (D22). "We killed it" is our bookkeeping (`killed_by`), never inferred from the child's exit code. `exec.CommandContext` alone only kills the direct child, so it is never the primary mechanism. When away killed the tree and `Cmd.Wait` returns `exec.ErrWaitDelay`, that is a successful kill, not an infra error — record `killed_by`, ignore the delay error (D22). Tick process death ⇒ the job object closes ⇒ run dies with it ⇒ no orphans, no stale run locks. | DeepSeek §1.4 + Muse-review (orphans); D22 from DeepSeek. Brief v1's taskkill plan is superseded. |
| D5 | **Environment is captured at `add`, replayed at run.** Resolve `make.exe` absolute path at add; store session `PATH` (sidecar under `state\env\`, shared across jobs) converted to native form; run with captured env. On every spawn **strip** `MAKEFLAGS`, `MFLAGS`, `MAKELEVEL`, `MAKE_TERMOUT`, `MAKE_TERMERR` (an inherited `-n` would make real runs no-ops). Pre-flight at tick: folder/Makefile/`make` unreachable ⇒ job becomes **`blocked`** (deferred, retried next tick, consumes no stall tick), not `failed`. **`blocked` is a spec amendment — OWNER.** Remote/removable drive in the job path ⇒ loud warning at add. | DeepSeek §1.3 + Muse-review (pre-flight). |
| D6 | **Scheduler via task XML**, written by `enable` and registered with `schtasks /XML` (one task, logon + periodic triggers; `schtasks /Create` makes only one trigger). **The XML is read-merge-written, never blind `/F`** (D18): re-read the existing task if present, update only away's triggers/settings, write back, then register; `/F` would clobber a user's own `WakeToRun` tweak. The file is written **UTF-16LE with BOM**, as Task Scheduler requires; tests assert the resulting XML (parse it back, check encoding and every setting), not just the exit code. Explicit settings: `<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>`, `<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` (the XML defaults contradict spec §7.1 and would kill the session on unplug), `<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>` (default is 72 h), `<StartWhenAvailable>true</StartWhenAvailable>`, `<WakeToRun>true</WakeToRun>`, `<Hidden>true</Hidden>`, `<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>`. Task name per-user: `away-tick-<username>`. `status` reads the task's own XML back. | DeepSeek §1.6 + Muse-review (periodic trigger); D18/D19 from DeepSeek. |
| D7 | **Battery hysteresis replaces spec §7.1's 30/31:** start a run on battery at ≥35% *and discharging*; stop at <30% with 2 consecutive readings (10 s apart); charging exempts percent rules; reading 255/unknown = no restriction + one warning. Query **`HIBERNATEIDLE`** (and `VIDEOIDLE` where relevant) through `CallNtPowerInformation`/registry; parse **GUID/value lines or the registry**, never localized `powercfg`/`schtasks` prose (D24). **Spec amendment — OWNER.** | Muse-review (start→kill churn at 30/31) + DeepSeek (noise, D24). Spec §12 test 7 cases 29/30/31/32 retained as table tests, plus 255. |
| D8 | **Stay awake during runs:** `SetThreadExecutionState(ES_CONTINUOUS\|ES_SYSTEM_REQUIRED)` for the run's lifetime, released after. Deliberately no `ES_DISPLAY_REQUIRED`. Sleep/lid/hibernate warnings (registry/API read, **not** localized `powercfg` text parsing; D24) at add/status/tick, re-checked at each job boundary. | DeepSeek §1.5 + Muse-review; D24. |
| D9 | **Store hardening.** `jobs.json` wrapper `{schema_version, jobs}`; last-good `jobs.json.bak` kept; parse failure ⇒ quarantine bad file as `jobs.json.bad-<ts>`, restore `.bak`, log loudly (never brick every command). Timestamps stored **UTC**, displayed local; every optional timestamp is `*time.Time` so `omitempty` actually omits it (D28). **`Finished` is set on entering any terminal state and cleared on resume; prune ages from it** (D20). Atomic temp-rename with the spec's 5×500 ms retry. `away.log` size-rotated (`away.log`, `.1`, …), one `O_APPEND` write per line. Per-run output captured to capped log files (`state\logs\<id>-<ts>.log`, last ~200 KB kept), path on the job record. | Muse-review §failure modes + observability; D20/D28 from DeepSeek/Sonnet. |
| D10 | **Crash recovery.** Before starting a run, persist `running_since`, `run_pid`, `run_pid_created` (creation time, to verify the PID later). At session start and at each job boundary: marker present but pid dead-and-verified or older than `max_run`+margin ⇒ crashed run: clear marker, log `reaped`, leave state `active` (stall guard decides from completed runs only). One stale rule for all locks and markers: owner pid + creation time; reap-and-log when dead. | Muse-review §failure modes. |
| D11 | **Locks are cross-process and crash-safe.** The primitive is `LockFileEx` on an opened lock file (via `golang.org/x/sys/windows`) or a named mutex — **never `O_CREATE\|O_EXCL` sentinel files**, which leak on crash and wedge the queue (D16). The lock releases when the handle/process dies, so a leftover `.lock` file is harmless; the stale rule (PID + creation time, heartbeat where the holder is long-lived) applies to the *metadata* inside, not to the file's existence. `jobs.lock` only around load→mutate→save (never across a run, never across a probe). Per-job run lock held for the run. One global `tick.lock` per session (`IgnoreNew` covers the scheduler; a second manual `tick-all` gets "already running (pid N)"). `list`/`status` never block. **Cancel of a running job:** `cancel` flips state under `jobs.lock` + writes `state\cancel\<id>.req`; the session polls it every ≤10 s during the run and kills via the job object. Worst-case cancel latency 10 s — documented. | DeepSeek §1.2/§3.4 + Mistral + Muse-review; D16 from DeepSeek. |
| D12 | **Non-UI runs at `BELOW_NORMAL_PRIORITY_CLASS`** so a returned-to machine is usable; document it. | Muse-review. |
| D13 | **Exit codes:** 0 ok · 1 rejected/no-match/failed · 2 usage · 3 timeout (`cancel -i`, probe) · 130 Ctrl-C. Ctrl-C: during probe ⇒ no record written; at cancel prompt ⇒ cancels nothing; during `tick-all` ⇒ kill current run via job object, exit clean. | DeepSeek §3.3. |
| D14 | **Makefile variable discovery via make itself — `make -pq`, never bare `make -p`.** `-p` prints the database and then **builds the default target**, so an `add` could execute real work; `-q` prints the same database and stops before building (D25). `make -pn <target>` is the allowed target-existence baseline. Both still evaluate `$(shell …)`, `$(MAKE)` lines and `+` lines, so **every discovery invocation runs inside the probe tripwire** (decision #5, same exclusions) — never against the user's real tree without it. A regex scan of the Makefile set is a **fast path**: it may add candidate names and explain absence, but never rejects a name make reports defined (D21). Rejection requires make to report the name undefined **and** the name absent from all file text. Accept env-only names (e.g. `JOBS`). `DRY` stripped in any case. No localized English text is parsed: admission classifies on exit code + status-line presence and quotes make's stderr. The separate `make -n` target check (spec §4.3 step 2) remains **dropped** — redundant with the probe and keyed on localized text. | DeepSeek §2 table + Mistral/Gemini §3.4 + Sonnet must-fix 1; D21/D25. *(spec amendment)* |

### 2.3 UI jobs and input hooks — spike-gated, after the core slice

v1 core (CPU jobs) ships **without** low-level hooks: start gate = `GetLastInputInfo`
(≥10 min), stop check = polling it during runs. `--ui` and the `WH_KEYBOARD_LL`/`WH_MOUSE_LL`
tracker are workstream W5, started only if the W0 spike proves: injected-flag behaviour for
SendInput/SendEvent, hook interaction with AHK, and — decisive — whether injection works at all
on a **locked** desktop (DeepSeek §3.1: it is discarded there, and a present-but-idle user is
the opposite failure).

UI grace is **shorter** than 5 min (stop on first sustained real input; Muse-review). Hook time
budget is **300 ms** (the effective `LowLevelHooksTimeout` default): the callback must only
timestamp and classify, `runtime.LockOSThread()` on the hook thread, and a **watchdog reinstalls
the hook** after a silent timeout/unhook (D24). The RDP/pen/touch injected-bit caveat (D23) is
documented in `--help` and the spec's limitation list; a sustained non-away injected stream
counts as activity, with the final policy settled in W5 before that stream starts.

**OWNER:** UI-after-core ordering — **answered 2026-12-12: yes** (`progress.md` D8).

### 2.4 Path-management strategy (unchanged from v1, binding)

1. Internal state/persistence: absolute, cleaned **Windows** paths in `jobs.json`.
2. Case-fold for identity only; keep original casing for storage/display.
3. Input accepts `C:\…`, UNC, and MSYS `/c/…`; one normalization function.
4. Terminal/report output: **forward slashes**.
5. Task Scheduler / OS calls: native backslashes.
6. All conversions in `internal/pathutil` — one owner.

There is **no config file**. v2's rule 6 ("Config: accept both, write `/`") was a phantom and is
deleted (Sonnet should-fix); the tool reads only its state store and the environment.

### 2.5 Canonical job Makefile pattern (the status-line contract, D1/D27)

Job Makefiles must be resumable/idempotent (spec §5) and must end every run by printing the
status line **after** the work. The reference pattern:

```make
# Recursive '=' (not ':='): the shell runs where the variable is expanded,
# i.e. on the last recipe line, after the work command has finished.
PENDING = $(shell find work -name '*.todo' 2>/dev/null | wc -l)

all:
	./process-one-job            # does one unit of the work
	@n=$(PENDING); \
	 if [ "$$n" -gt 0 ]; then echo "remaining work = yes [count=$$n]"; \
	 else echo "remaining work = no [count=0]"; fi
```

**Why it must look like this:** make expands a recipe line just before running it, so the final
line's `$(PENDING)` is evaluated *after* `./process-one-job`. A `PENDING := $(shell …)` at the top
of the file, or any use in a prerequisite list or `$(info …)`, is evaluated at parse time — before
the recipe — and produces a stale count (Sonnet tested exactly this: all files cleared, still
`count=3`). A second invocation (`@$(MAKE) -s remaining`) after the work also works, but `$(MAKE)`
lines run even under `-n`, so the counter target must be side-effect free; the recursive variable
is the preferred form. Both DRY and real runs use the same line: under `DRY=1` (`make -n`) the
work did not happen, so the line truthfully reports the current, pre-work state; on a real run it
reports the post-work state. away accepts jobs whose dry probe says `yes`, and treats a completed
real run's line as the new `last_count`.

---

## 3. Architecture and ownership

Go module `github.com/jazzo/away` (adjust if a real remote is chosen at bootstrap).
Go 1.23 windows/amd64 is on the machine; no extra deps without PM approval (stdlib +
`golang.org/x/sys/windows` only, and even that needs a yes — it is required for `LockFileEx`,
D11/D16).

```
cmd/away/main.go              ← PM wiring only
internal/job/                 ← PM: shared types + interfaces, frozen AFTER W0 spike
internal/log/                 ← PM: line logging + rotation, frozen BEFORE delegation (D17)
internal/dur/                 ← PM: the one duration type/parser, frozen BEFORE delegation (D17)
internal/tick/                ← PM: session-loop contract + skeleton (D17); W4 fills the body
internal/pathutil/            ← W1
internal/makefile/            ← W1
internal/store/               ← W1
internal/proc/                ← W2 (job object, env capture/strip)
internal/probe/               ← W2 (status-line runner: dry + real)
internal/runner/              ← W2
internal/cli/                 ← W3
internal/sched/               ← W4 (task XML)
internal/power/               ← W4 (pure decisions + Win32 impl)
internal/input/               ← W5 gated (hooks) / W4 subset (GetLastInputInfo tracker)
tool/spike/                   ← W0 (one-off checks; owner-gated to run)
```

**Freeze order (D17).** `log`, `dur` and the `tick` contract are shared by streams that merge
before W4: A/B/C/E must log, B needs durations (W3 owns only the CLI surface), and the tick loop's
stop-check shape is what W2 codes against. The PM therefore writes and freezes `internal/log`,
`internal/dur` and the `internal/tick` types/skeleton together with `internal/job`, after W0. W4
fills in the tick body; it does not own the shape.

### Frozen shared contract (`internal/job`, PM-written after W0, changes PM-only)

```go
type State string // "active","blocked","done","stalled","failed","cancelled","rejected"

// Duration is the one duration type (D21): CLI, store and runner share it.
// JSON is a Go duration string ("20m", "0s"); 0 means "no cap" only where documented.
type Duration time.Duration

type Job struct {
    ID                string    `json:"id"`
    Dir               string    `json:"dir"` // Windows absolute, original casing
    Target            string    `json:"target"`
    Vars              map[string]string `json:"vars"` // Makefile spelling, no DRY
    UI                bool      `json:"ui"`
    MaxRun            Duration  `json:"max_run"` // 0 = no cap
    State             State     `json:"state"`
    StateChangedAt    time.Time `json:"state_changed_at"` // UTC; stalled-since display
    Finished          *time.Time `json:"finished,omitempty"` // terminal-state entry; prune anchor (D20)
    LastCount         *int      `json:"last_count,omitempty"` // nil = count unknown (D1)
    StallTicks        int       `json:"stall_ticks"`
    ConsecutiveTimeouts int     `json:"consecutive_timeouts"` // cap-kills since last completed run (D26)
    ConsecutiveErrors int       `json:"consecutive_errors"` // tick probe/run infra errors; failed at 3 (not 1)
    RunningSince      *time.Time `json:"running_since,omitempty"` // UTC, nil = not running (D10)
    RunPID            int       `json:"run_pid,omitempty"`
    RunPIDCreated     int64     `json:"run_pid_created,omitempty"` // FILETIME ticks (D10)
    Created           time.Time `json:"created"` // UTC
    LastRun           *time.Time `json:"last_run,omitempty"` // UTC
    LastError         string    `json:"last_error"`
    Reason            string    `json:"reason"`
    KilledBy          string    `json:"killed_by,omitempty"` // cap|battery|activity|cancel|timeout (D4)
    LogPath           string    `json:"log_path,omitempty"` // per-run capped log (D9)
}

// RunOutcome is what the runner reports back to the tick loop.
type RunOutcome struct {
    ExitCode      int
    StatusKnown   bool   // a status line was seen (run output or re-probe)
    RemainingWork *bool
    Count         *int
    LastLines     []string // stdout+stderr merged, capped
    Killed        bool
    KillReason    string // cap|battery|activity|cancel (D4)
    TimedOut      bool   // hit MaxRun and was killed => consecutive_timeouts++ (D26)
}
```

`Finished` is set when the job first enters `done`/`failed`/`cancelled`/`rejected` and cleared
when it leaves that state (`resume`, re-add after `rejected`). `prune` compares `now - Finished`,
never `Created` — v2's anchor would delete a job that failed yesterday (D20). Every optional
timestamp is a pointer; `omitempty` on a `time.Time` value is a no-op (D28).

Other PM-owned shared pieces: `Store` interface (Load/Save/WithLock over `LockFileEx`, D11),
`Clock`, `Battery`, `Idle` interfaces (fakeable — battery/activity decisions are pure functions
of injected values; the Win32 wrappers are thin). `away list --json` is in v1 (cheap, scriptable,
wanted by the tests). `away logs` and `away stop` are v1.1 stretch, noted in `progress.md`.
Rejected records capped (keep last 100) so typos don't become permanent list entries.

**Id rules (spec §4.1, tightened):** 6 hex chars of SHA-256(`foldedDir\ntarget\nsortedVars`);
on collision extend by 2 hex chars until unique, persist actual length. `cancel <id>` accepts an
exact id or a unique prefix. Re-`add` of an existing id updates `ui`/`max_run`, keeps state,
does not re-probe a terminal/stalled job (that's `resume`). Two positional args to `cancel` =
dir+target (cancels all matches, prints them first); one arg = id/prefix.

### Ownership rules

- An agent edits **only** its workstream's packages and tests. Never `internal/job/`,
  `internal/log/`, `internal/dur/`, `internal/tick/`, interfaces, `go.mod` deps, or
  `progress.md` (PM-only — single writer, no merge conflicts) — interface changes are
  *requested* from the PM in the agent's reply.
- One fork per workstream (§7.2). The PM merges in build order (§5), then a **different-model**
  reviewer grades the merged tree (builder ≠ grader).

---

## 4. Workstreams

### W0 — Spike (PM + 1 agent, owner-gated runs, before the freeze)

Prove or kill the risky primitives; output is `tool/spike/` one-off checks + a spike report
section in `progress.md`. Questions: (a) Job Object kills a detached grandchild; (b) tick
process death kills the run; (c) `SetThreadExecutionState` holds off sleep mid-run;
(d) injected flags for AHK SendInput/SendEvent/SendPlay, kbd+mouse; (e) injection while the
desktop is locked — UI go/no-go; (f) one XML task with logon+periodic triggers and the D6
settings registers as a standard user. **Nothing here merges as product code**; proven
mechanisms get reimplemented cleanly in W2/W4/W5.

**Narrowed gate (PM, v3):** only (a) and (b) block W1 — they decide the process/kill shape the
frozen contract encodes. (c)–(f) run in parallel with W1/W2; (e) gates only W5. This is Sonnet's
"W0 blocks too much" point, accepted.

### W1 — Foundation (Agent A)

1. `pathutil`: `Normalize`, `Fold`, `ToReport` (forward slashes), `ToWindows`; MSYS `/c/x` →
   `C:\x`; UNC passthrough. Table tests. Long-path helper counts **UTF-16 code units** (D21).
2. `makefile`: `make -pq` discovery (D14/D25) inside the tripwire, regex fast path, case-
   insensitive spelling match, unknown-var rejection text, strip `DRY`. Tests incl. env-only,
   `export`/`override`/`+=`, included-file fallback behaviour (documented limitation stays
   documented), and a test proving discovery does **not** build the default target.
3. `store`: wrapper schema + `.bak` + quarantine-restore (D9); atomic rename, 5×500 ms retry;
   **`LockFileEx`/named-mutex** cross-process locks, short sections (D11/D16); stale-metadata
   reap (PID + creation time); ids per §3 rules. Uses PM-frozen `log`.
4. Done when: package tests green; concurrent-add test; corrupt-store recovery test; stale-lock
   reap test; id collision test; temp/process cleanup verified before/after.

### W2 — Execution (Agent B)

1. `proc`: spawn with captured env (D5: strip make vars, resolved make path), Job Object (D4),
   merged stdout+stderr to capped per-run log (D9), `WaitDelay` 2 s, below-normal priority (D12);
   `exec.ErrWaitDelay` after our own kill is success, not an infra error (D22).
2. `probe`/`runner`: one status-line runner used with and without `DRY=1` (D1, §2.5); 5m probe
   cap, progress markers 20 s/60 s to stderr; real-run cap = job `max_run` (default 20m, `0` =
   none), taken as `job.Duration` with no re-parse (D21); directory-mtime+count tripwire
   (decision #5); stop reasons injected by the tick loop (cap/battery/activity/cancel-file)
   polled during the run. Reports `TimedOut` separately so the loop can count D26.
3. Done when: timeout-kill, detached-child kill, PID+creation verification in the fallback,
   `ErrWaitDelay` path, kill-reason bookkeeping, status-parse branches
   (yes/no/count/absent/garbage), tripwire catch + false-positive exclusions tested (on **temp
   trees**, never the user's real folder).

### W3 — CLI core + vertical slice (Agent C)

1. Parsing: subcommand vs implicit `add`; flags before target only; a target/var that looks
   like a flag is a usage error (exit 2). Duration parser from PM-frozen `internal/dur`
   (decision #2, D21). `cancel -i` selection parser (spec §3.2) + 180 s prompt timeout (exit 3),
   non-TTY error immediate.
2. `add` pipeline: folder/Makefile → vars (D14) → long-path **warning** (UTF-16 threshold) →
   power/sleep warnings → probe → accept/reject (rejected persisted with reason; last-100 cap).
   Env capture (D5).
3. `list` (grouped + `--json`), `status`, `cancel` (id/prefix, dir+target, `-i`), `resume`,
   `prune --dry-run` (decision #7 filters, age from `Finished`).
4. A minimal manual `tick-all` (no scheduler/power/input yet) so the slice
   `add → tick-all → list` runs end-to-end against a dummy Makefile. It uses the frozen
   `internal/tick` loop, not a throwaway.
5. Done when: parser table tests (incl. `--max-run 0` and a rejected negative); scripted e2e on a
   temp dummy Makefile proves probe→accept→run→status-line→done, with the §2.5 pattern and a
   red-first test of the stale-count bug. This e2e is the lasting "use it like a user" check.

### W4 — Tick loop, scheduler, power (Agent D)

1. `tick-all` **long-lived session** (D3): pre-flight → `blocked` on infra failure (D5); start
   gates (idle via input tracker, battery D7, UI lock, sleep re-check D8); sequential runs; the
   loop continues until logoff or a queue-empty exit; stall per D1/D2 and `cap-loop` per D26;
   `failed` only on nonzero exit or 3rd consecutive infra error; cancel-file polling; decision-
   context logging (battery/idle/sleep/lock values + start/end/noop heartbeat).
2. `sched`: `enable` reads-merges-writes task XML (D6/D18) in UTF-16LE and registers it;
   `disable` disables (never deletes — reversible); `status` parses `schtasks /Query /XML` back
   and prints task state, last/next run, wake-to-run state, active-job count + stalled-since,
   warnings. `shutdown` on logoff leaves the queue durable, nothing stuck `active` (crash rules
   D10 apply).
3. `power`: pure `AllowStart(ac, charging, pct)` / `ShouldStop(...)` (D7) table-tested at
   29/30/31/32/35 and 255; Win32 impl (`GetSystemPowerStatus`, `HIBERNATEIDLE`/lid via
   registry/API — no localized `powercfg` text parsing, D24); `SetThreadExecutionState` hold
   (D8).
4. Done when: fake-clock/fake-battery tick drives every state transition in tests, including
   cap-loop at 3 and a queue-empty exit; XML round-trips through a parser test against captured
   `schtasks` output, asserting encoding and every D6/D19 setting.

### W5 — Input hooks + UI jobs (Agent E) — gated on W0(e)

`input`: `LockOSThread` thread, message loop, both LL hooks, injected filter (decision #4),
**300 ms budget**, unhook-on-timeout watchdog + reinstall (D24); `WH_*` decoder tests; activity-
run state machine (60 s gap, 5 min grace; UI grace shorter per §2.3) behind the `Idle` interface
with an injectable event source so grace is unit-testable without real hardware (real input
cannot be synthesized — synthesized input *is* injected). RDP/pen/touch injected-bit caveat
(D23): sustained non-away injected input is activity; documented and covered by a decoder/state
table case. `ui.lock` via the store lock rules (D11/D16). Not started until the spike says go.

### R — Review (fresh agent, different model from each builder)

Grades the merged tree in a context that never saw the builders' reasoning: re-runs the
lasting checks, reads code against spec+brief, tries to break the slice with the dummy
Makefile, writes a dated review next to the artefact — for the brief
`initial-prompt.<model>#<provider>.YYYY-MM-DD_HHMM.md`, for code
`review-<wave>.<model>#<provider>.YYYY-MM-DD_HHMM.md`. The PM folds fixes back as follow-up
commits on `main` or a fix fork; every correction becomes a lasting check in the same change
(§8). Reviews are never edited by another agent, including the PM.

---

## 5. Build & merge order (PM)

0. **Bootstrap (PM, at owner go):** `git init` in this folder (it is currently inside the
   `C:\Users\jazzo` home repo — untracked, dirty parent; **never** commit away files through
   the parent repo), branch `main`, `.gitignore` (state, logs, spike outputs), initial docs
   commit. No push until the owner asks.
1. W0 spike → PM freezes `internal/job`, `internal/log`, `internal/dur`, `internal/tick` +
   interfaces from what the spike proved (D17). W1 may start as soon as W0(a)/(b) report; the
   rest of the spike runs in parallel.
2. W1 foundation (fork) → merge.
3. W2 execution (fork from updated `main`) → merge.
4. W3 CLI + slice (fork) → merge; PM verifies the e2e slice personally.
5. W4 tick/sched/power (fork) → merge.
6. W5 input/UI **only if** W0(e) passed.
7. R review wave → fix fork(s) → PM re-verifies → owner-gated §12 live runs → v1 tag only if
   asked.

---

## 6. Verification (spec §12, owner-gated)

Lasting checks (run by PM at every merge): `go build/vet/test ./...` (covering files while
iterating, full suite at merge), the dummy-Makefile e2e, parser/battery/store/stall tables.

Added in v3, all lasting: `make -pq` never builds the default target (tripwire + a counter in
the dummy Makefile), and bare `-p` is absent from the tree; the §2.5 count-after-work pattern
shown red once with `:=`; `cap-loop` stall at 3 consecutive timeouts (fake clock); task XML
round-trip asserting UTF-16LE and the D6/D19 settings; MAX_PATH at 259 vs 260 UTF-16 units;
`ErrWaitDelay` after our kill; stale-lock reap with a dead PID; hibernate/255 parse from
GUID/value text and from the registry; JSON round-trip of `*time.Time` and `Duration`.

One-off checks (built, not run without the owner's explicit go in that request): injected-flag
live tests, hook-interaction, locked-desktop, scheduling on the real machine, activity grace
with real hardware, RDP/pen/touch injected-bit observation. Every result is recorded in
`progress.md` stating exactly what was checked; boxes not covered stay open. A retired one-off
moves to `tool/spike/archive/` (not deleted at once).

### 6.1 Test plan and verification discipline

Source of the discipline: `~/ws/nvimos-ops/CLAUDE27.md` ("Building with agents: verification
first"). We adopt its five rules as targets and reference them by name; where we do not yet
comply fully (noted below), the rule still states the bar a reviewer may hold work to.

- **Written with the code, by the builder.** Pure logic is table-driven (duration, selection,
  status line, path normalization, variable discovery). Every OS touchpoint sits behind an
  interface with a fake: `Clock`, `Battery`, `IdleSource`, `Scheduler`, `FileSystem`. The
  spec's tables become tests directly: battery 29/30/31/32 % as
  `(ac, charging, percent) -> allowStart/shouldStop`; stall transitions as a state table;
  cancel selections `1 2 3 4 / 1,2,3,4 / 1-4 / 20-10 / out-of-range` verbatim.
- **Fast by construction.** Full suite target: under 60 s. Slow process tests (tree kill with
  a sleeping child, probe timeout at shortened caps) get a build tag so the everyday loop is
  `go test ./...` and the heavy ones run at wave boundaries. Fake clocks everywhere; no real
  waits in the suite.
- **Performance tracking.** `go test -json` parsed into a per-package duration TSV under
  `%LOCALAPPDATA%/away/test-times/` with a slowest-first query — the cheap version of the ops
  test-times store. App-level performance in v1 is spike-measured, not CI-gated: hook callback
  latency (300 ms budget), tick process memory, tick startup.
- **The builder does not grade.** Every wave is reviewed by a fresh-context agent on a
  different model than the builder (pairings tracked in `roster.md`). The reviewer runs and
  reads the tests and answers one question: does this test prove the behavior, or restate the
  code? A test that restates the implementation is rejected.
- **Every correction becomes a check.** A found bug ships with the test that fails without the
  fix, and the thing is broken on purpose once to see the check go red.
- **Done means proven.** Builder reports name the behaviors covered, the tests that prove them,
  and what was NOT verified. "All tests pass" alone is not a proof statement.
- **Verify from the user's seat.** At every merge the PM drives the built `away.exe` end to end
  against a dummy Makefile in a temp folder: add -> probe -> tick with fake idle -> status ->
  cancel. The one thing only the owner can verify — a real overnight run that stops when they
  come back — gets a one-page manual checklist after the vertical slice works.
- **Partial compliance, declared:** we do not yet have the ops project's release-walk, feature
  map, or outcome tracking (revert share, perf trends). CLAUDE27 remains the reference standard
  a reviewer can invoke; gaps are closed as they bite, not pre-built.

---

## 7. Coordination protocol

### 7.1 Who is who

- **PM:** the owner-designated session. The PM thread stays free for the owner's input: it
  delegates, merges, answers, asks, and reports fork results in a few lines. The PM does not
  grade its own merged work — reviewer R is always a different model.
- **Free-model roster** (verified 2026-12-12 via the model catalog, all $0):
  `opencode/muse-ember-1.1-free` (PM candidate in v2), `opencode/deepseek-v4.1-flash-free`,
  `opencode/flint-v1.1-free`, `opencode/mimo-v2.6-flash-free`,
  `opencode/nemotron-3.5-lightning-free`, `opencode/nemotron-3.5-super-vl-free`,
  `opencode/hy4-flash-free`, `opencode/iceman-free`, `opencode/big-pickle`,
  `opencode/seaglass-alpha-free`, `opencode/tidepool-alpha-free`,
  `opencode/subq-savant-1.4-free` (beta — avoid for build work),
  `google/gemma-4-31b-it`. Cheap non-free fallback if a free model stalls twice:
  `google/gemini-flash-latest`, `deepseek/deepseek-flash` — PM asks the owner first.
- The **single-PM pick** is still open (`progress.md` §6.7); until the owner picks, shared files
  take surgical, attributed appends only.

### 7.2 Forks (one per workstream, beside the repo)

```
git worktree add -b PR-<slug> ../nvimos-away-team-<slug> main   # from LOCAL main/head, never origin
```

- First action in a fork: `git status` — any pre-existing change is work on no branch;
  stop and tell the PM, never `--force` it away.
- Agent edits only its packages (§3); interface changes go through the PM.
- Agent commits as it goes: one commit per feature/fix (§8 commit rules). It never merges,
  never pushes, never touches another fork.
- After PM merge: `git status` clean-check, then `git worktree remove --force` (only the
  fork's build noise is lost) and `git branch -d PR-<slug>`.

### 7.3 Launching an agent (headless OpenCode)

From the fork directory, as a background shell job started by the PM:

```
opencode run --model <provider/model> --title "AWAY-<stream>-<n>" --auto "<task: read initial-prompt.md §<workstream>, …>"
```

- `--auto` (auto-approve permissions) is used **only** inside the agent's own fork worktree,
  never in the main checkout.
- PM records in `progress.md`: model, fork, branch, session title/id (for follow-ups via
  `opencode run --session <id> "<msg>"`), start time. The agent's reply must contain (§7.4);
  PM verifies the fork's commits and test output itself — the agent's word is not proof.
- Fallback if the CLI agent fails twice: PM delegates via its in-session subagent tool with
  the same prompt and model. Recorded in `progress.md`.

### 7.4 Agent reply contract (every fork, every review)

Packages/files touched · commits (hash + subject) · tests run (exact commands, result,
duration) · **what good looked like and the evidence** · what was *not* checked · open
questions · interface-change requests · anything it could not do. "All tests pass" alone is
not a proof (CLAUDE27: builder does not grade).

### 7.5 Recording progress

`progress.md` is the single record, **PM-only writer**: phase/gate status, **the decision ledger
(D1–D28, the only place ids are defined or changed)**, stream table (model, fork, branch,
commits, tests+proof, review, merge), verification log (lasting checks w/ last result; one-offs
w/ owner-gate state), the delegation log, open questions for the owner. PM updates it the same
turn a fork returns. Reviewers write only their dated review file and never edit another
agent's files or review. Reviews are named per the project rule at the top:
`<document>.<agent-tag>.YYYY-MM-DD_HHMM.md`; code reviews `review-<wave>.<model>#<provider>.<date>.md`.

### 7.6 Coordination and delegation (owner's standing rule, 2026-12-12)

Binding for the PM and every agent. The PM may not do owner-requested work itself when an agent
can do it.

1. **Every owner-requested task is delegated to an agent** — `opencode` when local spawning is
   available, the in-session subagent tool when it is not. The PM keeps the thread, the merge,
   the record and the questions; it does not write the workstream code.
2. **At most 4 agents run concurrently** (owner, 2026-12-12; was 3). A fifth request waits for a
   slot; the PM starts it in the same turn a slot frees. Slots are role-agnostic — any mix of
   builders, reviewers and spike agents; Vibe headless instances (`vibe -p`) fill a slot like
   any other agent. The PM does not occupy a slot. Concurrency is measured across the whole
   project, not per workstream.
3. **Every written file carries its author model** in the file name or the header, per
   the project rule at the top (e.g. `.archive/away-spec.deepseek-v4.1-flash-free#opencode.2026-12-12_1032.md`,
   or an `**Author:** <model> (<provider/model>)` line). An unsigned file is treated as
   unattributed and may not be merged on its word.
4. **The PM records every spawn and result** in `progress.md`'s delegation log: when, role,
   model, session id/title, outcome (done / failed / swapped), and what it produced. A
   follow-up message to the same session is a new log line; a re-spawn is not silent.
5. **Reviewers never edit another agent's review.** Reviews are append-only artefacts of their
   author; corrections are a new dated review or the PM's decision in `progress.md`. The PM
   folds accepted findings into the brief/build, never by rewriting the reviewer's file.

### 7.7 Watching agents: progress reports and stall detection (owner's rule)

Binding for the PM and every agent. Every spawn prompt repeats the report duty.

1. **The agent reports every 5 minutes**, and when it starts and finishes a task. One line,
   appended to its own log `state/agents/<task>.<agent-tag>.log`, with the absolute path given
   in its prompt: `time · current task · last thing finished · next step · blocker or "none"`.
2. **The PM checks every running agent every 5 minutes**: the report, and real activity
   (session log growth, CPU time, changed files). A report alone is not proof of progress.
3. **Stalled** means two checks in a row with no new report or no activity, or the same task and
   last-finished item three times. A quota, credit or rate-limit error counts at once. A long
   test run is not a stall if the agent reported it, with its timeout, before starting.
4. **On a stall** the PM records it in `progress.md`, stops only the process it started, checks
   what was left half-written, and restarts on the next model in the chain.
5. **Times come from the system clock**, never estimated.
6. **No parallel agents over a file dependency:** an agent that rewrites or moves a file runs
   alone with respect to agents that read it.

---

## 8. Working rules (adapted from `~/ws/nvimos-*`; sources in `progress.md`)

- **Plan before code; commit per feature.** Message `area: what changed`, body says why.
  Task naming adapted from nvimos-relay: PM-minted ids `AWAY-<n>` recorded in `progress.md`;
  a commit belonging to one names it twice — `#AWAY-<n>` hash line in the body, then
  `Task: AWAY-<n>` trailer, and last, exactly once:
  `Co-Authored-By: agent <agent@it-agent.no>` (no other name/address, ever).
  Add only your own paths (`git add <paths>`, never `-a`). Push only when the owner asks.
- **Done means proven** (CLAUDE27): state the proof for the change, what good looks like,
  and what was not checked. **Builder does not grade** — fresh-context second model (R).
  **Every correction becomes a check** — a lasting test in the same change, shown red once
  on purpose when practical. **One-way doors** (prune, scheduler delete, store overwrite)
  get reversible forms: dry-run, disable-not-delete, quarantine-not-delete.
- **Use it like a user:** the dummy-Makefile e2e drives the built `away.exe` the way a
  person would; save the steps so the next check runs the same way.
- **The owner's machine and keyboard are not test fixtures.** Interactive/live checks
  (spec §12, spike live runs) are built but run only when the owner asks in that request.
  Building a test is not permission to run it.
- **Tests:** two-level timeouts (per-test + shell call of a few minutes); run only the
  covering files while iterating, full suite at PM merge; a flake is re-run as its single
  file before being called a regression. **A test cleans up after itself** — temp dirs,
  processes, daemons registered with cleanup in the same change; PM checks temp/process
  counts before/after a suite run. No test writes to the user's real state folder
  (`%LOCALAPPDATA%\away` is overridden to a temp dir in tests).
- **No Makefile targets invented by agents** (nvimos-ops rule): away's own build/test runs
  as direct `go` commands. A target is added only when the owner asks or the brief is
  amended. Job Makefiles are the user's domain — away only reads/probes/runs them.
- **Files:** edit with file tools, LF endings; scripts only for mechanical multi-file
  changes. Chat reports are short summaries (what changed, where) — no diffs pasted back.
- **Not taken from nvimos:** Flutter/Dart/Neovim/relay specifics, test-times infra
  (PM records durations in `progress.md` instead — the cheap version), the meta repo's
  auto-push rule, "work directly on main, no branches" (superseded here: multi-agent forks
  are the whole point), audible-wizard (only if the owner asks at a batch boundary).
- **Owner rule (2026-12-12) — no scripting for text edits, ever.** Agents must not use Python,
  heredocs, sed/side-effect scripts, or any interpreter round-trip to edit or create text files:
  use the editor tools (read + edit + write). A heredoc always feels like a good option; it is
  not one. Text-file edits take seconds; a hung interpreter takes minutes and has stalled this
  project repeatedly. If a change seems to need a script (mechanical change over many files),
  ask the PM first. Every shell command runs with a timeout well under the tool maximum; a
  command that can hang gets `timeout --foreground`, never a bare call.

---

## 9. Reviews of this brief

v2 was reviewed in fresh contexts by reviewers other than its author. The binding v2 review is
`initial-prompt.claude-sonnet-5-5#anthropic.2026-12-12_1056.md`; the v1 round is in `.archive/`
(§0). v3 folds every must-fix from both the v1 round and the Sonnet review, plus D16–D24 from
`progress.md` §3.4; the traceability is by id in `progress.md`, not by re-argument here.

Before the owner's final go, a fresh model that is not the PM gives v3 one pass on
Windows-API/Go/concurrency correctness and on spec compliance/omissions/coordination, writing
`initial-prompt.<model>#<provider>.YYYY-MM-DD_HHMM.md`. The PM compares, folds what survives,
and records disagreements in `progress.md`. (The Muse Ember review of v1 and the Sonnet review
of v2 stay as the other opinions.)

## 10. Open decisions for the owner (at final go)

1. **D1 status-line contract** — confirm the added `count=N` (optional), killed runs
   stall-neutral, `count` computed after the work (§2.5), and the `cap-loop` stall at 3 (D26).
2. **D3 tick lifetime** — **answered 2026-12-12: long-lived for the session** (logon → logoff,
   or a queue-empty exit; periodic trigger as safety net). The one-pass wording is removed.
3. **§2.3 UI/hooks after the core slice, spike-gated** — **answered 2026-12-12: yes.**
4. **D5+D7 spec amendments** (`blocked` state; battery 35/30; HIBERNATEIDLE) — yes?
5. **D14 discovery** — dropping the separate `make -n` admission step and using `make -pq` /
   `make -pn <target>` only — yes?
6. Review round first (fresh agent on this v3), or straight to bootstrap+W0?
7. **Single-PM pick** — three sessions wrote in this folder on 2026-12-12; pick one before
   stage 1 (`progress.md` §6.7).
8. **Spec v2** — write the amendments (long path warn, `blocked`, battery 35/30, no `make -n`,
   status line, long-lived tick) into `away-spec.md` before the build, or keep the brief as the
   only place they live?

## 11. Explicitly out of scope

WSL make · non-Windows OSes · a Windows service or permanent supervisor daemon (the session
process is long-lived but dies at logoff) · intra-tick concurrency · progress tracking inside a
target (targets must be resumable/idempotent, spec §5) · project-folder relocation (`away move`
is a later idea) · notifications/toasts (v1.1 candidate).
