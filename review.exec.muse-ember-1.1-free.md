# Review: PR-exec — `internal/runner` (4 commits on `main..PR-exec`)

Reviewer: Muse Ember 1.1 Free (`opencode/muse-ember-1.1-free`)
Date: 2026-12-12
Branch reviewed: `PR-exec` at `d1f07cd` in `../nvimos-away-team-exec` —
`c22936f` (Run + adapter), `aeef2ca` (always-armed watcher, bounded
kill-record wait, Windows env hardening), `0a364dc` (fakemake tests),
`d1f07cd` (`runtime.GOOS` direct). Diff vs `main`: 8 files, all under
`internal/runner/` (804 insertions); frozen `internal/job/job.go` untouched,
as required.

Checked against: `away-spec.md` §4.4/§5/§5.1/§9, `progress.md` §3 decisions
D1 (status line), D7 (env scrub/capture), D22 (PID discipline), D24
(localized-prose principle — the tree's D24 row; applied here to taskkill:
its output must not be parsed), D30 (portability), D31 (sub-make canonical
pattern, added to `progress.md`/spec §5.1 on `main` after this branch forked),
and the frozen `internal/job/job.go` `Runner`/`RunOutcome` contract.

Verification performed (in the exec worktree, read-only):

- `go vet ./internal/runner/...` — clean (Windows).
- `go test ./internal/runner/... -count=1 -timeout 60s` — PASS, 16.1 s.
- `GOOS=linux/darwin go build ./internal/runner/testdata/fakemake` — **FAIL**
  (see F8); `GOOS=linux go vet/build ./internal/runner/` — clean.
- `GOOS=plan9` / `wasip1` build of `internal/runner` — **FAIL** (F8).
- `go test -race` — could not run here (no gcc for cgo on this box); the
  races in F1 are established by code inspection, not detector output.

## Summary

The core shape is right: one OS-agnostic `Run(ctx, Options)` with combined
capture, `DRY=1` probe ordering, cap handling, a `treeKiller` seam (D30), a
`taskkill /T /F` fallback that never parses taskkill output, `WaitDelay`
set, D7 stripping of `MAKEFLAGS`/`MFLAGS`/`MAKELEVEL`, and a compile-time
`job.Runner` adapter. The builder's self-flagged deviations (narrow count
regex, lossy `RunOutcome` mapping) are real and, on inspection, worse than
flagged: the narrow regex rejects the canonical `[count=N]` form outright.

Nothing here is merge-ready for the tick loop yet. The kill watcher is
never stopped on normal completion, races on the result struct, and can
fire a stale-PID kill after `Run` has returned (F1); `killed_by` can be
fabricated from a deadline race (F4); and the adapter cannot distinguish
"unknown" from "no" (F3). Overall verdict: **CHANGES-NEEDED**.

What is sound and should be kept: last-line-wins status parse with
case/whitespace tolerance for the bare `count=N` form; probe command order
`make <target> <vars> DRY=1` (§4.4) and its omission on real runs (§5);
`Cap == 0` = no cap end-to-end (incl. `j.MaxRun.Std()` in the adapter);
`Start` failures wrapped as `ErrIncomplete`; the shared `*bytes.Buffer` for
stdout+stderr is **not** a write race — Go's `os/exec` guarantees at most
one goroutine calls `Write` when both streams are the same comparable
writer, and reads after `Wait` (incl. the `ErrWaitDelay` path, which awaits
the copy goroutines) are safe. The capture race the prompt asked about is
in the result struct, not the buffer (F1).

## Findings (severity-ordered)

### F1 (BLOCKER, correctness/Windows) — Kill watcher never stops; races on `res`; stale-PID kill after `Run` returns

`internal/runner/runner.go:136` — the watcher goroutine blocks on
`<-runCtx.Done()` and is only ever released by context expiry/cancel.
Nothing closes it when the process completes normally:

- **Uncapped runs leak the goroutine.** With `Cap == 0`, `runCtx` *is* the
  caller's ctx and there is no `defer cancel()` (`runner.go:124-130`). In a
  long-lived tick-all (`main` spec §6.2) each completed job leaves one
  watcher armed on the session ctx. When that ctx is finally cancelled
  (`away stop`, Ctrl-C), *every* leaked watcher fires
  `killTree(cmd, &res, …)` on its long-dead PID.
- **Capped runs fire after return.** `defer cancel()` runs after the return
  values are copied, so on normal completion the watcher wakes up *after*
  `Run` has returned and calls `taskkill /T /F /PID <dead pid>` anyway —
  unsynchronized with the caller starting the next job.
- **Unsynchronized `res` mutation.** `killTree` writes `res.Killed`/
  `res.KilledBy` (`runner.go:205-213`) from the watcher while the main
  goroutine reads/writes the same struct at `runner.go:166-172` and in
  `noteLine`. The bounded wait (`runner.go:151-156`) only synchronizes when
  `runCtx.Err() != nil` *at the check* and `watchDone` wins the 10 s select.
  If the deadline/cancel lands between that check and the reads, or if the
  kill exceeds the window (taskkill's own timeout is also 10 s —
  `killer_windows.go:25`, so the two races are boundary-aligned), main and
  watcher access `res` concurrently: a textbook data race, plus the caller
  may already hold the returned copy while a killer is still running.

This is exactly the D22 hazard (progress §3.4 D22: PID reuse/re-parenting;
verify PID + creation time). There is no creation-time capture anywhere —
the watcher fires on a bare integer PID (`killer_windows.go:27`), and on
POSIX the fallback `os.FindProcess(pid).Kill()` (`killer_other.go:26-29`)
targets a possibly-recycled PID as well. Probability per run is low;
blast radius on a session cancel is every stale watcher at once.

Fix direction: select on `runCtx.Done()` vs a `processDone` channel closed
when `Wait` returns; deliver the kill result over a channel (or atomic)
instead of writing `res` from the goroutine; capture the kill reason once
from a single `runCtx.Err()` read; and guarantee the watcher has exited
before `Run` returns (with the killer's own bounded context making that
wait finite). Capture PID + creation time at `Start` if taskkill remains
the Windows mechanism (see F5).

### F2 (BLOCKER, spec conformance) — Status-line regex rejects the canonical `[count=N]` and `, count=N` forms

`internal/runner/runner.go:87` accepts only bare `count=N`:

```
(?i)^\s*remaining work\s*=\s*(yes|no)(\s+count=(\d+))?\s*$
```

Spec §4.4 (`away-spec.md:118`) accepts `(?:,?\s*\[?\s*count\s*=\s*(\d+)\s*\]?)?`
— i.e. `, count=N`, `[count=N]`, and spaces around `count =`. The canonical
Makefile pattern in §5.1 prints `[count=$$n]` (old pattern, exec-tree
`away-spec.md:142-143`; new sub-make pattern, main-tree §5.1 and D31:
`@$(MAKE) -s remaining` where `remaining` echoes `[count=$$n]`). The
harness fixtures on `main` also emit both forms
(`tool/harness/fixture.go:75-81`). All of them fail this regex *as a whole
line*, so `Remaining` stays `"unknown"` and `Count` is nil — not merely a
missing count. The package doc itself advertises `[count=N]`
(`runner.go:10`) while rejecting it.

The comment at `runner.go:83-86` ("wider pattern belongs to the probe
layer") does not save the real-run path: `JobRunner.Run(probe=false)` goes
through the same `Run`, so every canonical real run degrades to
unknown/false (compounding F3). The test at `runner_test.go:94` codifies
the bug — `[count=9]` expected `"unknown"` — and must be inverted. D31
does not otherwise touch this package (the runner parses lines, it does
not generate them; stripping `MAKEFLAGS` at spawn does not impede an
internal sub-make, which sets its own), but D31's canonical output is
precisely the bracket form rejected here.

Fix direction: adopt the §4.4 pattern in `runner.go` (adjust group indices
in `noteLine`), and add positive cases for `[count=N]`, `, count=N`, and
`count = N` to both the table test and `TestStatusLineRegexDirect`.

### F3 (HIGH, correctness/spec) — `JobRunner` adapter is lossy in ways the tick loop cannot recover from, and is effectively untested

`internal/runner/jobrunner.go:7-11` discloses the lossy mapping, but the
claim "the caller degrades the stall guard" is not achievable through the
frozen interface: `StatusYes=false, Count=nil` is simultaneously
(a) a completed run printing countless `remaining work = no`,
(b) a completed run printing **no line at all** (unknown), and
(c) any killed run with no parseable line. The tick loop cannot tell
"done" (spec §6.1: probe reported `no`) from "job never printed the
contract line" — a broken Makefile would be indistinguishable from a
finished one. This is a frozen-contract defect (`internal/job/job.go:77-83`
has a bool where a tri-state is needed), so it needs a PM decision through
the interface-change log: either extend `RunOutcome` (e.g. a
known/unknown flag or the `Remaining` string) or define an adapter
convention (e.g. unknown-and-not-killed returns a sentinel error distinct
from `ErrIncomplete`). As merged, no tick implementation can be correct
on this seam.

Related adapter losses, all silent:

- **Captured env / resolved make ignored (D7, §5).** `JobRunner` is an
  empty struct; it passes no `MakeBin` (→ `"make"` via current PATH, not
  the make resolved at `add`) and `Env: nil` (→ tick process's current
  environment, not the captured sidecar; `j.EnvRef`,
  `job.go:61`, is never read). D7 requires capture at `add`, replay at run.
- **No per-run log.** `RunResult.Tail` is dropped; `RunOutcome` has no log
  field, so `LastRunLog` cannot be populated via this seam (see F7).
- **Stop reasons collapse.** Battery/activity/probe-timeout cancellations
  all arrive as ctx cancel and are labelled `cancel` (or race to `cap`,
  F4); `battery`/`activity`/`timeout` from the §5 vocabulary are
  unreachable through the adapter. The runner comment
  (`runner.go:31-33`) acknowledges the subset, but §12.5 expects the tick
  to record the actual reason — with a ctx-only seam the tick must own
  that mapping itself, which is currently undocumented.
- **Probe cap wrong (§4.4).** `probe=true` uses `j.MaxRun` (default 20 m,
  or none if 0), not the 5-minute probe timeout. A caller could impose it
  via ctx, but then the kill is labelled `cancel`, not a probe timeout.
- **Zero-on-error trap.** On error the adapter returns `job.RunOutcome{}`
  (ExitCode 0, `StatusYes=false`) — a valid-looking "completed, no work"
  result if any caller checks the outcome before `err`. The same zero
  value comes from `Run`'s Start-failure return (`runner.go:133`), whose
  `ExitCode` 0 contradicts the doc's "-1 if never produced a wait status"
  (`runner.go:65-66`).
- **The adapter test does not test the adapter.** `TestJobRunnerAdapter`
  (`runner_test.go:263-274`) calls `Run` directly and asserts
  `Remaining`/`Count`; `JobRunner{}.Run` is never invoked anywhere in the
  tree (only the compile-time assertion at `jobrunner.go:15` touches it).

### F4 (HIGH, correctness/spec §9) — `killed_by` is fabricated on a deadline race, and cap-vs-cancel classification is racy

`runner.go:140-144` classifies by re-reading `ctx.Err()` after waking: if
the caller cancels a moment after the cap deadline fires but before the
watcher is scheduled, a cap-kill is recorded as `cancel` (and vice versa
the fallback below never applies). `KilledBy` drives stall-neutrality and
the `consecutive_timeouts` cap-loop counter (spec §5/§6.1, D26), so this
race changes job lifecycle outcomes, not just labels.

Worse, `runner.go:166-171`: if the watcher failed to record a kill
(taskkill error/timeout, process already dead) but the runCtx deadline
expired and `Wait` returned a non-`ErrWaitDelay` error, the code *invents*
`Killed=true, KilledBy="cap"`. A make process that exits 2 on its own at
the deadline instant is thus recorded as a cap-kill: stall-neutral, real
failure hidden, `consecutive_timeouts` incremented toward a false
`cap-loop` stall. Spec §9 is explicit: "`killed_by` is recorded explicitly
… never inferred from exit codes" — inferring it from deadline+wait-error
is the same category of bookkeeping fiction. Conversely there is **no**
equivalent fallback for caller-cancel (the `ctx.Err() == nil` condition
excludes it), so a cancel-kill whose recording loses the 10 s race yields
`KilledBy=""` with a Windows exit code of 1 — indistinguishable from an
ordinary failure to the tick.

Fix direction: record a kill only on killer success against a verified
process (F1/F5); snapshot the reason atomically at fire time; if the kill
cannot be confirmed, surface a distinct infra error rather than guessing
a reason.

### F5 (MEDIUM-HIGH, spec §9/Windows) — No Job Object primary; taskkill fallback lacks PID+creation-time verification

Spec §9 (`away-spec.md:206-208`) and brief D4 make the Windows Job Object
(`KILL_ON_JOB_CLOSE`/`TerminateJobObject`) primary, with `taskkill /T /F`
only as a fallback verifying PID **and creation time**. This branch ships
only the fallback, without verification (`killer_windows.go:24-33`), and
the comments (`killer_windows.go:19-21`) defer the Job Object behind the
`treeKiller` interface. The interface seam is good D30 practice, but the
consequences must be explicit before tick relies on it:

- If the `away` process dies (crash, kill, Ctrl-C without cleanup), there
  is no `KILL_ON_JOB_CLOSE`: the make tree is orphaned and keeps running
  unattended — the exact failure the Job Object exists to prevent.
- `taskkill /T` snapshots the tree at kill time; a grandchild that
  re-parents, double-forks, or escapes via a detached helper survives.
  (The cap test's spawned child is a direct, still-parented child writing
  to the null device — it would not detect a survivor; see F8.)
- To the branch's credit and per the D24 principle: taskkill output is
  never captured or parsed; success is its exit status only
  (`killer_windows.go:27-31`). That part conforms.

The W0 spike on `main` already proved the Job Object mechanism
(`ca4f28b`); integrating it (or formally deferring it in `progress.md`
with tick blocked on it) is a PM call — silently merging fallback-only as
"§9 done" would not be.

### F6 (MEDIUM, correctness) — `ErrWaitDelay` handling loses the real exit code and swallows non-kill errors

`runner.go:159-177` only extracts `ExitCode` via `*exec.ExitError`. When
`Wait` returns `exec.ErrWaitDelay` — e.g. make exits 0 but a surviving
grandchild holds the pipe past 2 s — the true exit code sits in
`cmd.ProcessState` (0), yet the result keeps the initial `-1`, the error
is suppressed (`runner.go:172` excludes `ErrWaitDelay` unconditionally,
not only "when we killed it" as D22/the comment require), and the run
returns `nil` error with `ExitCode=-1`, `Killed=false`. The tick then
sees a failed-looking completed run. Symmetrically, other non-`ExitError`
wait failures return early at `runner.go:173` **before** parsing/tail —
contradicting the doc promise that only start failures return errors
(`runner.go:89-92`) — and `JobRunner` discards that partial result to the
zero outcome (F3).

Fix direction: read `cmd.ProcessState.ExitCode()` when available; swallow
`ErrWaitDelay` only when the killer recorded the kill; otherwise parse
and return consistently under one documented contract.

### F7 (MEDIUM, correctness/spec §5) — Output capture is unbounded in memory and surfaces only a 10-line tail

`runner.go:113-115` accumulates the entire combined output in a
`bytes.Buffer` for the whole run; only the last 10 lines are kept
(`runner.go:184`). A verbose or looping recipe under a 20-minute (or no)
cap can grow memory without bound in a long-lived, unattended supervisor —
the worst place for an OOM. Brief D9/progress D13 call for a capped
per-run log (~200 KB, path on the job record); this package retains
everything in RAM and exposes almost none of it, and there is no streaming
hook, so §4.4's 20 s/60 s probe progress markers cannot be emitted by a
caller using `Run` either.

Fix direction: a bounded writer (ring tail + capped log sink, discarding
the middle) behind the same `RunResult` shape, sized by the D13 policy.

### F8 (MEDIUM, test coverage/D30) — Coverage gaps, including a non-Windows test build break

Tests pass on Windows (verified above) and the fakemake-table approach is
portable in intent, but:

- **`testdata/fakemake/spawn_other.go:9` does not compile off Windows**
  (`undefined: os` — missing import; verified with `GOOS=linux/darwin`
  builds). The commit message's "one binary serves every case on any OS"
  is currently false; `go test ./internal/runner` on Linux/macOS fails in
  `fakeMake`.
- **D30 build tags too broad:** `killer_other.go` is `!windows`, which
  includes plan9/wasip1 where `syscall.Kill`/`Setpgid` don't exist
  (verified). A `unix` constraint (plus an unsupported-stub) matches the
  stated scope.
- **"Cap kills the tree" doesn't prove tree death** (`runner_test.go:197`):
  the spawned child inherits the null device, writes no heartbeat, and
  its PID/death is never asserted. A surviving grandchild passes this
  test. Spec §12.5 requires confirming the whole tree dies.
- **No `WaitDelay` test** (grandchild holding the pipe), no race-detector
  run in any CI config (there is none in-tree), no cap/cancel
  simultaneous-fire test, no cancel-after-completion test (would catch F1).
- **Env coverage is one variable:** only uppercase `MAKEFLAGS` is asserted
  end-to-end (`runner_test.go:163-172`, via `FAKE_SHOWENV`). `MFLAGS`,
  `MAKELEVEL`, lowercase spellings, and `ensureEnv`'s
  SystemRoot/SystemDrive present/absent/empty cases (F9) have no direct
  tests, despite the `treeKiller` comment claiming tests inject fakes —
  `defaultKiller` is never swapped in any test.
- **Adapter behavior untested** (F3), including `ErrIncomplete` identity
  (`errors.Is`) that tick needs to map missing-make to `blocked`; the
  missing-binary test only checks `err != nil`. No real-Makefile
  integration in this package (GNU make + DRY + sub-behavior is left to
  the harness lane — acceptable if stated, but §12.4/§12.5 remain
  unproven *for this package*).

### F9 (LOW, Windows/env hardening + minors) — Partial hardening and small contract sharp edges

- `ensureEnv` (`runner.go:257-268`) only repairs *absent* SystemRoot/
  SystemDrive. A present-but-empty `SystemRoot=` passes the prefix check
  and stays broken; nothing ensures `PATH` (recipes need it — the tests
  sidestep this by exec'ing fakemake by absolute path with a one-variable
  env). For `JobRunner`'s nil-env path the parent env supplies both, so
  this is a caller-contract sharp edge for minimal captured envs (D7),
  worth one documented line and a test.
- Scrub list is exactly the three progress-D7 names. Brief D5/§5's "etc."
  also includes `MAKE_TERMOUT`/`MAKE_TERMERR` — leaking those into a run
  can redirect make's own output. Low risk; align or explicitly waive.
- No validation of `Options.Dir`/`Target`: empty `Dir` inherits away's
  cwd (a zero `job.Job` through the adapter would run make in the tick's
  cwd); negative `Cap` silently means "no cap". Fail fast as
  `ErrIncomplete` (tick maps that to `blocked`).
- `noteLine`'s hand-rolled count parse (`runner.go:224-230`) silently
  overflows on absurd digit counts; `strconv.Atoi` with an error branch
  is safer.
- `scrubEnv` comment (`runner.go:233-234`, "appends extra entries last so
  they win") doesn't match the replace-semantics of `Options.Env`
  (`runner.go:58-60`); duplicates are passed through to exec dedup.

## Per-area verdicts

| Area | Verdict | Basis |
|---|---|---|
| Correctness | **CHANGES-NEEDED** | F1 (watcher lifecycle/race/stale PID), F4 (fabricated/racy `killed_by`), F6 (`ErrWaitDelay` exit-code loss) |
| Spec conformance | **CHANGES-NEEDED** | F2 (regex vs §4.4/§5.1/D31), F5 (no Job Object, no PID+creation verification vs §9), F3 adapter vs §5/D7 captured env and §4.4 probe timeout |
| Test coverage | **CHANGES-NEEDED** | F8: adapter never invoked, tree-death unproven, non-Windows fakemake build break, no WaitDelay/race/env-direct tests |
| Windows risks | **CHANGES-NEEDED** | F1/F5: bare-PID taskkill with post-return and leaked watchers, orphaned tree on away death; env hardening (F9) is the one partial credit — absent SystemRoot/SystemDrive are correctly re-added |

## Required before READY

1. Stop the watcher on completion; kill result via channel/atomic; no
   `res` writes from the goroutine; no kill attempts after `Wait` returns;
   capture+verify PID creation time if taskkill stays (F1, F5).
2. Adopt the §4.4 status-line pattern (bracket/comma/`count =` forms) in
   the runner itself; invert the codifying test (F2).
3. PM decision on the frozen `RunOutcome` tri-state problem; until then,
   document/enforce an adapter convention and test `JobRunner{}.Run`
   for yes/no/unknown/countless/cap/cancel/missing-binary/probe (F3).
4. Record kills only on killer success; snapshot cap-vs-cancel once;
   no deadline-based fabrication (F4).
5. `ProcessState` exit code + conditional `ErrWaitDelay` swallow (F6);
   bounded capture (F7); fix `spawn_other.go`, narrow build tags, prove
   grandchild death, add the missing table/race coverage (F8).
