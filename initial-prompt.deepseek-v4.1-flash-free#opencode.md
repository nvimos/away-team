# Review of `initial-prompt.md` — Away Team build brief (v2)

Reviewer: **DeepSeek V4.1 Flash Free** (`opencode`), 2026-12-12, after the 10:55 revision.
Graded text: `initial-prompt.md` v2 including that revision (434 lines), read against `away-spec.md`,
the three spec reviews and the earlier brief reviews (all since moved to `.archive/`), and
`progress.md`. The brief changed once while this was being written; every finding below was
re-checked against the 10:55 text.
This review replaces the one written against v1
(`.archive/initial-prompt.deepseek-v4.1-flash-free#opencode.2026-12-12_1051.md`). Findings v2 already
fixes (env capture, job object, task XML, dropping `make -n`, the battery API split, the count source,
`blocked` as a state, exit codes, the id rules) are **not** repeated.

"This file wins" (§0) is treated as an intended override. I still flag every place the spec says the
opposite, because the builder is told to read both documents and the spec is never patched.

**Verdict: much closer than v1, still not safe to hand over unchanged.** The decision log is the right
instrument and spike → freeze → five waves is the right shape. What remains is concrete: one literal
self-contradiction that changes validation, three Windows mechanisms that are *named* but not yet
*mechanisms* (make discovery, job-object assignment, the execution-state hold), a new stall-guard hole
created by the fix for the false stall, and a frozen interface layer that five agents will code
against while it is still a list of names rather than signatures.

Filename: the project rule (`initial-prompt.md`, "Project rule" at line 12) wants
`<document>.<agent-tag>.<YYYY-MM-DD_HHMM>.md`. This review is at the un-dated path as requested; the
PM should archive it under the dated name (`…opencode.2026-12-12_HHMM.md`) with the others.

---

## 0. What is right and should not be re-opened

- Decision log with a source column, `spec amendment` labels, and an explicit owner list. That is the
  correct shape, and it makes every disagreement auditable.
- Spike before the freeze, one owner per package, one fork per wave, PM-only `progress.md`, builder ≠
  grader. The coordination section is better than the spec.
- D4, D5, D6, D9, D10, D11, D14 and decisions #5, #7, #9 absorb the two spec reviews that mattered,
  and the short-lock rule (D11) fixes the sharpest practical problem in the spec.
- The vertical slice (W3) and the dummy-Makefile e2e as a *lasting* check are the right way to keep
  five parallel streams honest.

---

## 1. Contradictions

### 1.1 `--max-run 0` contradicts itself in one row (high, one-line fix)

§2.1 #2 says both: "`0` and negatives rejected for `--older-than`/`--max-run`" **and** "`--max-run 0`
means 'no cap' and must be said in `--help`/docs". The rest of the brief agrees with the second
reading (`Job.MaxRun` comment, W2's "`0` = none"). A builder will implement the first sentence and
reject the one value the brief promises to accept. Fix: reject 0 only for `--older-than` and `-t`.

### 1.2 D7's battery table contradicts the acceptance test it keeps (high)

D7 replaces 30/31 with start ≥35 %, stop <30 %, and then says "Spec §12 test 7 cases 29/30/31/32
retained as table tests". Under the spec those cases mean: 30 = start allowed and stop; 31 = start
allowed and keep running. Under D7, 30/31/32/34 all mean *no new start, keep running*. Retaining the
cases without rewriting their expectations makes the brief's own acceptance test fail against the
brief's own decision. W4's list ("29/30/31/32/35 and 255") still has no expected outcomes. Ship the
full expectation table in the brief, not in the test code.

### 1.3 Two spec MUSTs are overridden without the `spec amendment` label (high)

§0 says a deliberate deviation is marked `spec amendment` and needs the owner's yes. Two behavioural
changes are not marked and are not in the §10 owner list:

- **§2.3** makes `GetLastInputInfo` the only v1 input mechanism for both start and stop. Spec §7.3
  says it "must not be used for the grace logic, because it counts injected input". The brief's
  defence ("make jobs don't synthesize any") only rules out *this* tool's injection; RDP input,
  accessibility tools and any other automation on the machine still reset it. As written the stop
  rule also stops being an activity *run*: sampled `GetLastInputInfo` can only say "no input for
  5 min", which lets a user who types once every four minutes keep a job alive forever, and stops it
  for a user who types continuously for five minutes. If v1 accepts the approximation, say so, mark
  it, and state the sampled state machine (poll interval, run start/end rules).
- **D6** replaces the spec's `ONIDLE /I 10` with logon + 15-minute periodic. Spec §7.3 defines
  "idle for scheduling purposes" *by* that trigger ("this matches the task's idle trigger"), so the
  sentence is orphaned by the change. It is also a user-visible behaviour change (wake cadence, see
  2.7) and belongs in §10.

Same class, smaller: §2.3's "UI grace is **shorter** than 5 min" contradicts spec §10's "follows the
same 5-minute activity-run grace … does not stop a UI job immediately", is unmarked, and gives no
number ("stop on first sustained real input" — sustained for how long?).

### 1.4 The stall fix opens a hole: a job that never finishes is never stalled (high)

D2 makes a cap-kill stall-neutral, and D1 counts only *completed* runs. A target whose single run
always exceeds `max_run` (or always finishes but prints no status line while the re-probe still says
`yes`) never increments `stall_ticks`. The job therefore runs at every 15-minute trigger, forever,
gets killed at the cap, and is never `stalled`, `failed` or `done` — 20 minutes of machine time per
quarter-hour, indefinitely, with no state that asks the user to look. Mistral's fix removed the false
stall and left no floor. Add a second counter: N consecutive cap-kills (or M completed runs) with no
count drop ⇒ `stalled`/needs-attention. This is the one place where "killed = neutral" is wrong, and
it is also a battery and disk problem (1.4 + 2.7).

### 1.5 `done` before a run is still unreachable, and §6.1 is not patched

Spec §6.1 says `done` is reached "after a run, or before one". Add-time `no` is a rejection in both
documents, so the second path cannot happen. Nothing in v2 says so; a builder reading both documents
will try to implement it. Either state "add-time `no` is a rejection; §6.1's 'before one' is dead" or
patch the spec.

### 1.6 `blocked` is a state with a reason but no exit, no listing rule, and no ageing (medium)

D5 sets `blocked` on pre-flight failure and says "retried next tick". That is the only rule. Missing:
`list [blocked]` (spec §3 has no such filter), what `resume <id>` does to it (W3 lists `resume` but
not for `blocked`), what `status` shows (W4 prints "stalled-since" only), and what happens when the
share has been gone for a month — `prune` refuses to touch `blocked` (decision #7), so it is an
invisible, unprunable zombie. Add: blocked-since + reason in `status`, a `list blocked` filter, and
"blocked longer than N days ⇒ needs-attention in status".

### 1.7 D10's reap rule resurrects terminal states (medium, state machine)

D10: "marker present but pid dead … clear marker, log `reaped`, leave state `active`". A job the user
cancelled (or that was marked `failed`) in the instant before the tick died comes back as `active`
on the next pass and starts running again. Reaping must clear `running_since`/`run_pid` and leave
`State` untouched, or only reset jobs whose state is still `active`.

### 1.8 A probe timeout has two exit codes (low)

D13 assigns exit 3 to a probe timeout; spec §4.4 makes the timeout an admission *rejection*, which
D13's own table calls exit 1 (and which persists a record with the reason). Pick one and say which is
printed.

### 1.9 D3 cites the review that recommended the opposite (low, but it matters)

D3's source column says "DeepSeek §1.2 + Muse-review", but §1.2 argued for a **long-lived** supervisor
and warned that a short-lived tick makes "the stop check runs continuously" false and ONIDLE
meaningless. The PM chose the session pass — a defensible choice — but the brief presents it as the
review's conclusion. Say plainly: "review recommended long-lived; PM chooses session pass for v1; here
is why the per-run stop check still holds and what degrades between passes". Otherwise the next
reviewer re-litigates it.

The stronger form of the same problem: `progress.md` records D11 as "`tick-all` is long-lived for the
session; a second instance refuses with 'already running (pid N)'". So the brief's session pass
contradicts the project's own decision record, and §10's owner question 2 asks about a default the
brief has already shipped. One of the two documents has to give — the record is the one the PM keeps.

### 1.10 Report paths are ambiguous in a way that leaks into three packages (medium)

Path strategy #4 says report output uses forward slashes; #3 accepts MSYS `/c/…` input. An agent can
therefore print `/c/moo` from `list`, `status` and the error text — which works in Git Bash and fails
when the user pastes it into PowerShell (spec §2 shows the PowerShell prompt). Pin the report form:
drive letter + forward slashes (`Q:/moo/_navigator`), UNC as `//server/share`, never MSYS. It is one
line in `pathutil` and it touches W1, W3 and W4.

### 1.11 `ui.lock` is dead in v1 (low)

Decision #9 plus out-of-scope "intra-tick concurrency" means one run at a time, and D11 means one
tick session at a time. "`ui.lock` still serializes UI jobs across sessions" cannot happen. Ship no
lock, or state the scenario (manual `tick-all` alongside the scheduled one) that would need it —
otherwise it is a stale-lock failure mode bought for nothing.

### 1.12 The `--ui` flag exists before `--ui` jobs do (low)

`Job.UI` is in the frozen record and W3 parses the flag, but W5 is gated and §11 puts UI out of scope
if the spike fails. Then `add --ui` records a job that will run with v1 rules and self-stop on its own
injected input (2.8). Decide the "UI not supported in this build" rejection now, or drop the field
until v1.1.

---

## 2. Decisions that are wrong or unimplementable on Windows

### 2.1 "Git Bash … GNU make on PATH" names a make that does not exist (high)

Git for Windows ships `sh`, `bash`, `sed`, `awk`, `grep` — it does **not** ship `make.exe`. A stock
install has nothing for `exec.LookPath("make")` to find, so decision #1's conjunction is not a real
environment and D5's "resolve `make.exe` at add" fails on the first machine. The distribution also
decides the shell, which is the thing the decision is actually about: MSYS2 `make` locates `sh.exe`
beside itself or on `PATH`; a native `mingw32-make`/GnuWin32 make uses `cmd.exe` unless `SHELL` is set,
and then every POSIX recipe in the user's Makefile breaks. Fix: name the supported distributions, require
`sh.exe` co-located or on `PATH`, resolve both at add, and print a diagnostic that says which of the two
is missing. Add to W0: spawn make from a bare, task-like environment (captured `PATH`, no user profile)
and run one recipe that uses `$(shell)`, a pipe and `&&`.

### 2.2 `make -p` as written runs the default target (high)

D14 and W1 say "`make -p` dump". GNU make's `-p` prints the database **and then executes as usual**;
with no goal it runs the default target. In a job folder that is the real job, started by `away add`
before admission. `-n` turns it into a dry run but still evaluates `$(shell …)`, `$(info …)` and
`include` — and decision #5's tripwire is "around the probe", so the discovery run is outside the only
safety check the design has. Fix: pin the exact argv (the canonical form is `-pRrq` against a null
goal, which loads, prints and exits without building), put the discovery run inside the same
before/after snapshot, cap the dump size, and say whether the user's `VAR=value`s are passed — if they
are, every one appears with origin "command line" and the "reject undefined" rule can never fire.

### 2.3 Job-object assignment is still a race, and the mechanism decides the dependency policy (high)

D4 says "create job object, `AssignProcessToJobObject` on the spawned make". `os/exec` starts the
child running and exposes no thread handle, so make can spawn `sh`/a compiler in the window before
assignment; those children are outside the job and survive `TerminateJobObject` — the exact orphan
class the job object exists to prevent, and the one that produces two concurrent runs writing the same
output. There is no `SysProcAttr` field for a job list. Pick one and put it in the brief: raw
`CreateProcess` with `PROC_THREAD_ATTRIBUTE_JOB_LIST` (Win10 1803+), `CREATE_SUSPENDED` + thread lookup
+ `ResumeThread`, or a helper. Also write the nested-job detection rule (Task Scheduler already puts
tasks in a job), not just "taskkill fallback, logged". W0(a) only proves a detached grandchild dies; add
"assignment is race-free" to the spike. This is also the item that decides whether §3's "no deps"
policy must allow `golang.org/x/sys/windows` — so decide it *before* the freeze.

### 2.4 `SetThreadExecutionState` is per-thread, and Go goroutines migrate (high)

D8 holds `ES_CONTINUOUS | ES_SYSTEM_REQUIRED` "for the run's lifetime". The call applies to the calling
thread. A goroutine can resume on a different OS thread, so the reset can run somewhere else and the
original thread keeps the system awake until the process exits — a laptop that never sleeps again
after the first run. Set and clear on one `runtime.LockOSThread` goroutine, with a release path that
cannot be skipped by a kill, and give it the same "locked-thread discipline" heading as the hook
thread in W5 so both are reviewed together.

### 2.5 The Win32 binding has no owner, and W1 needs it before W2 exists (high for the build order)

`GetSystemPowerStatus`, job objects, `SetThreadExecutionState`, `SetWindowsHookEx`,
`GetLastInputInfo`, `LockFileEx` and a custom `CreateProcess` are all outside stdlib `syscall`. Four
streams need the same loader: W1 (lock reaping needs `OpenProcess` + `GetProcessTimes`), W2 (proc),
W4 (power), W5 (hooks). There is no `internal/win` in the package map, and §3 says extra deps need a
yes. Result: four hand-rolled `NewLazyDLL` helpers, and W1 blocked on a package that lands in W2. Fix at
freeze: one binding style, one package, the dependency approved or explicitly forbidden, and the
minimal process-query helpers placed in W1.

### 2.6 The hook watchdog cannot detect what it is watching for (medium; only matters if W5 runs)

Windows silently removes a low-level hook when the callback exceeds the hook timeout and sends no
notification; the `HHOOK` stays non-NULL. "Unhook-on-timeout watchdog + reinstall" (W5) therefore has
no observable: the only way to know the hook is gone is to inject a marker input and watch for the
callback, which is real input to the foreground window if the injected bit is not honoured, and it is
exactly the thing this design cannot risk. Either write the probe and its side effects down (with a
distinguishable, harmless event), or say "detect on next run only" and accept that a dropped hook
during a run silently degrades the stop check to "no input seen". The 300 ms budget is right; the
remedy is not yet a mechanism.

### 2.7 `WakeToRun` plus a 15-minute repeat wakes the laptop all night to do nothing (medium, design)

D6 sets `WakeToRun=true` and a 15-minute repetition, and `DisallowStartIfOnBatteries=false`. A wake
timer fires the task regardless of the job list, so an idle queue costs ~96 wakeups a night on
battery, each one a process start, a store read and a noop log line. That contradicts the product
promise ("runs when it is worth running") more visibly than it contradicts the spec. Either rewrite the
task XML to disable the wake when the queue becomes empty (and enable it on `add`), or schedule the
next wake at the earliest run that needs it, or accept and document the cost in `status`. Also note the
interaction with 1.4: the always-capping job never stops being "work", so the machine never stops
waking.

### 2.8 A console window every fifteen minutes (medium)

`<Hidden>true>` hides the task in Task Scheduler's UI; it does not hide the process's console. With
`InteractiveToken`, a console subsystem exe launched periodically flashes a window on the user's
desktop, which reads as a bug in an "unattended" tool. Decide now: build a second entry point with
`-H windowsgui` (logs already go to files), launch through `conhost --headless` (Win11), or use a shim.
W0(f) tests registration, not this; add it or the first overnight report will be about flashing
windows.

### 2.9 The task XML is a settings list, not a task (medium)

D6 enumerates the settings that must not be left at their defaults, which is the hard part, but the
XML is invalid or wrong without: `<Command>` as an absolute path (`os.Executable()`, not `away.exe`),
`<Principal>` (`UserId`, `LogonType=InteractiveToken`, `RunLevel=LeastPrivilege`), the trigger's
`<StartBoundary>` and `<Repetition><Interval>PT15M</Interval><StopAtDurationEnd>false>` (no
`<Duration>` = indefinite), `<Enabled>true>`, and `<StartWhenAvailable>` if a missed trigger should
run late. `status` reading `schtasks /Query /XML` back needs the same schema, so give the skeleton in
the brief and let W4 prove it byte-for-byte.

### 2.10 The tripwire is blind to overwrites, and `.git` is the wrong thing to include (medium)

"Directory mtimes + file count" catches create/delete/rename (they touch the parent directory). It does
**not** catch an in-place overwrite — file content writes do not change the directory timestamp on
NTFS — which is the most common dry-run accident (rewriting an output file). "Tripwire, not a
guarantee" does not tell a builder what it is for; say "catches adds and removes; blind to overwrites
of existing files; out-of-tree writes invisible". Separately, decision #5 includes `.git` and attributes
that to Mistral, DeepSeek and the Muse review. The Muse review does ask for it; I disagree, and so does
the mechanism: `.git` is the highest-churn subtree in the folder — a background fetch, a commit or an
IDE status refresh during a five-minute probe rejects a healthy job — and a probe that writes to `.git`
is not the accident this check exists for. Exclude it and keep "out-of-tree writes are invisible".

### 2.11 Two small API traps (low, cheap to fix)

`GetLastInputInfo` returns a 32-bit tick count that wraps every ~49.7 days; compare modulo, or every
job stops once a month with "no input for 49 days". A UNC `Dir` (`\\server\share\proj`) is accepted by
the path strategy but breaks `cmd.exe`-based recipes (UNC cwd is not supported); warn at add.

### 2.12 The stale rule is written as if locks were files (low, but it changes D10)

D11 says the locks are OS-level (kernel locks, released on process death), and D10 says "one stale rule
for all locks: owner pid + creation; reap when dead". Those are two different objects: a dead process
releases a `LockFileEx` lock automatically, so there is nothing to reap; the pid+creation rule belongs
to the *markers* (`running_since`, `run_pid`, and the cancel request files). Say which object each rule
applies to, or W1 will implement existence-based locks with pid reaping on top of kernel locks — which is
the racy thing the design was trying to avoid.

---

## 3. Coverage of the build order

(The brief's build order is §5; §2 is the decision log. Below is §5/W0–W5. For the literal reading —
"does every §2 decision have a step?" — see the last bullet group.)

| Step | What is missing or impossible as ordered |
|---|---|
| §5.0 bootstrap | No `go build`/install line and no location for `away.exe`, though 2.9 needs an absolute path. `.gitignore` is named but not specified. |
| W0 | Mixes v1-core primitives (a–c, f) with UI-only questions (d, e), but §5 freezes `internal/job` after W0. Deferring UI therefore blocks the freeze. Split into W0-core and W0-ui, and add the three missing proofs: make/shell from a bare environment (2.1), race-free job assignment (2.3), and no console window (2.8). |
| W1 | Needs `OpenProcess`/`GetProcessTimes` for D10 before `proc` exists (2.5); needs `StateChangedAt`/`Reason` semantics for `blocked` (1.6), `jobs.json.bak`/`bad-*`, and the lock-object wording (2.12). |
| W2 | `MaxRun` parsing: the duration parser is a W3 deliverable (W3.1) but the runner interprets `MaxRun` in W2. Move the parser into the frozen layer or into W1. |
| W3 | `add` must print power/sleep warnings (W3.2), which needs `internal/power` (W4). `status` (W3.3) needs `internal/sched` (W4) for task state and wake-to-run, and the active-job count (W4). As ordered, W3 cannot meet its own done-when. |
| W3 | The e2e "probe → accept → run → status-line → done" (W3.5) requires the state machine that W4 owns. Either W3 builds the minimal transition set and W4 extends it, or the slice stops at `accepted`. |
| W3 | "A minimal manual `tick-all`" (W3.4) lives in whose package? The tick loop is W4's. Two owners for one command, and the merge order says W3 first. |
| W3/W4 | `status`, `enable`, `disable` are W4 deliverables but the subcommand dispatch and help text are `internal/cli` (W3). Either W3 pre-wires stubs (with "not enabled yet"), or W4 edits W3's package, which the ownership rule forbids. |
| W4 | The battery table has no expected outcomes (1.2). `status` must also surface `blocked` (1.6) and the wake-timer power-plan setting, not just the task's `WakeToRun`. |
| W5 | Not started unless the spike passes — then nothing owns the "UI unsupported" story (1.12), and `Job.UI` stays in the frozen record as dead weight. |
| §6 | Lasting checks are listed without owners or waves. "Cancel during a run" needs `cancel` (W3), the job object (W2) and the tick's polling (W4), so it can only be written at W4 — yet §6 reads as a merge check from the first merge. |
| Decisions with no step | `blocked` lifecycle (1.6); per-run log / env-sidecar / cancel-request lifecycle (they are created in W2/W4, deleted by nobody — `prune` in W3 does not mention them); reaping vs terminal state (1.7); `consecutive_errors` reset rule (threshold is stated, reset is not); `ui.lock` (1.11); the discovery-run snapshot (2.2); user-facing contract docs (§4, item 1). |

---

## 4. Is the brief self-contained for a builder with no other context?

Much better than v1 (Go version, module, package map, record, exit codes, workstreams, done-when). The
remaining gaps, in value order:

1. **The one contract the user must satisfy is described but never given.** `away` is useless unless
   a Makefile target prints `remaining work = yes|no [count=N]` under `DRY=1` and at the end of a real
   run. The brief has no canonical pattern, no docs deliverable, and no exact grammar: case, leading
   whitespace, last-match-wins, `count=` with no digits, `count=1,234`, output on stderr, output
   interleaved with recipe noise. Two packages (W2 parses, W3 rejects) must agree byte-for-byte, and
   the person running `away add` must know what to write. Inline the ~10-line pattern and the grammar;
   give a wave the job of putting both in the README.
2. **The frozen interfaces are names, not signatures** (`Store` Load/Save/WithLock, `Runner`, `Clock`,
   `Battery`, `Idle`). Five agents start from these in parallel. The shapes that decide whether the
   streams compose are exactly the ones not written: what a stop signal is (polled? callback? W2 says
   "injected by the tick loop … polled during the run"), whether `Idle` answers "last real input at" or
   "is an activity run in progress and since when", and what `WithLock` takes and returns. One paragraph
   at the freeze removes the most likely merge conflict in the project.
3. **`away list --json` is promised "wanted by the tests" with no schema.** Tests cannot be written
   first against an unspecified shape; pin fields, state strings, whether `last_count` is `null` or
   absent, and the path form (1.10).
4. **The state directory has drifted from spec §11.** The brief adds `state\env\`, `state\logs\`,
   `state\cancel\`, `jobs.json.bak`, `jobs.json.bad-<ts>`, `tick.lock`. One table, in one place, under
   `%LOCALAPPDATA%\away\`, or the test that overrides the state folder will leak.
5. **The spec is not patched and the precedence is manual.** §0 tells the builder to read both
   documents and work out which paragraphs are dead; 1.3 and 1.5 show that two are dead but unmarked.
   Either a short amendment list at the top of `away-spec.md` in the bootstrap commit, or a supersedes
   table in §2. This is the same gap v1 had and it is the one that scales worst across five agents.
6. **`Job.MaxRun string` with a `"0"` sentinel** is a stringly-typed duration that every consumer must
   parse and that produced 1.1. A typed duration or an int-minutes field with an explicit `0 = no cap`
   removes the whole ambiguity class.
7. **`Fold` is not defined.** It feeds the id hash, so if W1 uses `strings.ToLower` and a later fix
   uses a Windows-correct upcase table, every job silently gets a new id and `cancel`/`resume` by the
   old id stop matching. Say "ASCII case-fold via `EqualFold` semantics, one function, never change
   without a migration".
8. **Fixtures and `testdata` have no convention.** The dummy Makefile (W3), the sleeping-child target
   (W2), the captured `schtasks` XML (W4) and the activity-grace fake (W5) are referenced but not
   located. One line: per-package `testdata/`, never the user's real folder (W2 already says "temp
   trees"; make it the rule).
9. **W0 has no acceptance criteria.** "Prove or kill" is a good instruction; the spike needs a
   one-line definition of proved per item (a, b, c, f and the three added in §3), or the freeze will be
   argued about instead of done.
10. **§7.3 asserts exact `opencode run` flags** (`--model`, `--title`, `--auto`, `--session`). Verify
    them against the installed CLI before the first fork; a wrong flag fails in a way that looks like a
    model problem.

---

## 5. Must fix before the freeze

1. 1.1 (`--max-run 0`), 1.2 (battery expectations), 1.4 (job that never finishes is never stalled).
2. 2.1 (which make), 2.2 (the discovery run builds the target), 2.3 (race-free assignment + mechanism),
   2.4 (execution-state thread).
3. 2.5 (one Win32 binding, approved dependency, helpers in W1) — before W1, not before W2.
4. Mark or revert 1.3's two amendments, and state the sampled input state machine.
5. Reorder the dependency gaps: duration parser before W2, power before `add`/`status` or explicit
   stubs, one owner for `status`/`enable`/`disable`/`tick-all`.
6. §4 items 2, 1, 3 (signatures; status-line pattern + grammar + docs; JSON schema), and the
   log/sidecar lifecycle in the build order.
7. Owner questions: the wake cadence (2.7), the console window (2.8), and `blocked`'s ageing rule
   (1.6) — each changes what the user experiences, not just the code.

---

## 6. Nits

- `omitempty` on `RunningSince` and `LastRun` (`time.Time` is a struct) does nothing; zero serializes
  as `0001-01-01…`, so "zero = not running" has to be an explicit rule, not a tag.
- W3's `list` deliverable omits the spec's `[state]` filter; W3 omits `cancel -i -t <duration>`.
- Spec §3 says `cancel <dir> <target>`; the brief says "cancels all matches, prints them first" — say
  whether it prompts, and what a one-argument *path* means (id/prefix per §3's rule, or usage error).
- `prune --dry-run` should also show the per-run logs, env sidecars and quarantine files it will
  delete (§3, last row).
- The commit trailer names "agent" generically; §7.4 records the model in `progress.md`, so that is
  probably intended — just make it one rule, not two.
- §9 (and §7.5, and R in §4) still name reviews `initial-prompts.<model>#<provider>.md` and
  `review-<wave>.<model>#<provider>.md`, without a date — but the project rule at the top of the same
  file says an un-dated review name means "in `.archive/`", and requires `<document>.<agent>.date.md`.
  The new rule and three old references now disagree; fix the references.

---

**Bottom line:** v2 is a real brief now, and most of the hard decisions are right. The three things
that would still produce a broken tool are (1) the make environment, because the named one does not
exist; (2) the job-object assignment and the execution-state hold, because both are stated as
one-liners that are not true of Go on Windows as written; and (3) the frozen interfaces, because five
agents will invent five shapes for them. Fix those, resolve the `--max-run 0` sentence and the battery
table, and give the stall guard a floor for the job that never finishes — then this is ready for W0.

