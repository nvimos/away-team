# Review — PR-spike (`internal/spike`), Away Team W0

**Reviewer:** Muse Ember 1.1 Free (`opencode/muse-ember-1.1-free`), 2026-12-12
**Branch:** `PR-spike` in `../nvimos-away-team-spike`, 2 commits on base `e5b877c`
(stage-1 freeze): `554ef5f` Q1 job-object kill proof, `fdcc600` Q2 sleep holder.
**Checked against:** `progress.md` §3 decision ledger (esp. D6/D8 local aliases,
D22, D24, D29, D30), `away-spec.md` (v2, esp. §7, §9, §12), `initial-prompt.md`
(brief v3 §4 W0, cited as "brief"). Current `main` is `0f318b5` (PR-foundation
merged); this branch predates it, paths disjoint.
**Independently verified by this reviewer:** `go vet ./internal/spike/...` clean;
`go test ./internal/spike/... -count=1` — all 6 tests in `kill` PASS in 10.9 s,
including the real make→spawner→detached-sleeper proofs; linux cross-build
verified to fail (S3). The Q1 tests are real process proofs with
alive-before-kill assertions, not restatements — that part is strong.

**Overall verdict: CHANGES-NEEDED as a W0 branch; the Q1 mechanism itself is
proven.** Merge disposition should be: relocate to `tool/spike/` (or archive
after W2 copies the mechanism), record Q3–Q5 as open, and do not mark W0 done
on this branch alone. Per the brief's narrowed gate (brief:290-292, only
(a)/(b) block W1), Q1 is sufficient to justify the W2 process shape.

---

## Summary of what the branch does

- `internal/spike/kill/` (Q1, the blocking question): starts real `make.exe`
  **suspended**, assigns it to a `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` Job
  Object, resumes via `NtResumeProcess` (`start_windows.go`). `spike.mk` runs a
  spike-built spawner that launches a `DETACHED_PROCESS|CREATE_NEW_PROCESS_GROUP`
  sleeper and exits, leaving a genuinely parentless grandchild. Tests prove:
  (a) `TerminateJobObject` kills the detached sleeper after make/spawner exit;
  (b) the kernel kills it when the job-owning supervisor process exits with the
  handle still open (the tick-death case); (c) the `taskkill /T /F` fallback
  gated by PID + FILETIME creation-time `Identity.Verify()` kills the tree and
  refuses a mismatched/recycled PID without touching the process;
  (d) nested-job assignment refusals are classified (only `ERROR_ACCESS_DENIED`
  on an already-in-a-job process) and reported with the fallback named.
- `internal/spike/sleep/` (Q2): `Hold()`/`Release()` wrapping
  `SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED)` — deliberately no
  `ES_DISPLAY_REQUIRED` — plus `cmd/hold`, which `runtime.LockOSThread`s for the
  hold. Code built and vetted only; **not run**, correctly owner-gated.
- `internal/spike/CHECKLISTS.md`: the owner-gated live procedure for Q2 only
  (shorten AC standby timeout, watch Kernel-Power event 42 + `powercfg /requests`,
  restore every setting). `kill/README.md` documents shape, proofs, host note,
  and non-goals honestly. Stdlib only; `go.mod` untouched (PM-owned) — correct.

## Findings (severity order)

### S1 — HIGH: W0 scope is incomplete — Q3–Q5 (injected flags / hooks) do not exist
The branch delivers Q1 (kill) and Q2 code+checklist. There is no keyboard
injected-flag check, no mouse check, no hook-interaction/locked-desktop
check, and no decoder/harness code at all (`internal/spike/` contains only
`kill/`, `sleep/`, `CHECKLISTS.md`, and the checklist covers Q2 only,
lines 22-90). This matches the recorded deviation in `progress.md:179`
(exit 1 cut Q3–Q5 off; "folds into wave E"), but the branch itself never says
so: a reader of `CHECKLISTS.md` could infer the live checks are complete.
Spec §12 items 1–3 and 6 (injected kbd/mouse, hook interaction, activity
grace) therefore remain open and unbuilt, and brief W0(d)/(e) still gate W5
(brief:283-288, 361-369). The PM record must keep Q3–Q5 open; the checklist
file should say "Q3–Q5 not built" in-tree. Note W0(f)'s XML task is correctly
absent — superseded by ledger D29/spec §8 (PowerShell `ScheduledTasks`
cmdlets, no XML anywhere; `away-spec.md:196-199`, frozen `job.go:121-127`) —
but no D29-shaped replacement check is noted either; leave that proof to W4
explicitly rather than resurrecting brief D6's stale XML wording.

### S2 — HIGH: wrong tree location; "nothing merges as product code" is violated by placement
Brief ownership puts W0 at `tool/spike/` (brief:194, 282) and states the spike
output merges as nothing — proven mechanisms are reimplemented in W2/W4/W5,
retired checks move to `tool/spike/archive/` (brief:287-288, 418). This branch
instead lands importable `away/internal/spike/kill` (imported by
`cmd/supervisor/main.go:16`), where a `--no-ff` merge would ship it as internal
product tree occupying W2's `internal/proc` conceptual space. The README's own
non-goal ("W2 reimplements", `kill/README.md:50`) is the right intent; the path
contradicts it. Relocate to `tool/spike/` before merge (adjusting the one
import), or merge only as a to-be-archived spike — do not leave it in
`internal/`, and W2 must not import it.

### S3 — MEDIUM-HIGH: Windows-only package with no stubs breaks non-Windows builds
All implementation files are `*_windows.go` with no build-tagged stubs, while
the tests are unconstrained. Verified: `GOOS=linux go build ./internal/spike/...`
fails with "build constraints exclude all Go files …/sleep". As throwaway
`tool/spike` code that is acceptable; as `internal/` code it contradicts
ledger D30 / spec §2 portability (core OS-agnostic behind adapters;
`away-spec.md:52`, `progress.md:101`). Relocation per S2 resolves most of this;
if any of it stays under `internal/`, it needs an OS-split with a non-Windows
fallback like the foundation store's `lock_other.go` pattern. Stdlib-only
(lower-level `syscall`/LazyDLL instead of proposed `x/sys/windows` use) is
consistent with the no-new-deps rule either way.

### S4 — MEDIUM: `sleep.State()` mutates the very state it claims to read
`State()` (`sleep/sleep_windows.go:42-48`) queries by calling
`SetThreadExecutionState(ES_CONTINUOUS)` — which *clears* any continuous
request on the calling thread. `cmd/hold` is safe only because it calls
`State()` before `Hold()` (`hold/main.go:26-34`); the API invites a W2/W4
caller to "check" state mid-run and silently drop the hold. Rename/document
as destructive, or drop `State()` from the production-shaped API and keep it
spike-only with a warning that it must never be called between Hold/Release.

### S5 — MEDIUM: nested-job refusal is classified but never observed live
Honestly documented (`kill/README.md:41-46`): this host permits nested
assignment (test process itself in a job), so the refusal path is covered only
by the synthetic classification table (`assign_test.go`). That's acceptable
spike evidence, but W2 must not treat detection as proven on refusing hosts.
Related test-hygiene point: `TestTerminateJobObjectKillsDetachedTree` hard-
`Fatalf`s on a nested refusal (`kill_test.go:144-148`) rather than skipping —
right for a one-off spike proof, wrong for a lasting suite in restricted-job
CI; decide at relocation (S2).

### S6 — MEDIUM: `NtResumeProcess` is an undocumented-API dependency for W2
Resuming via `NtResumeProcess` (`start_windows.go:49-64`) is well motivated
(Go's `os/exec` has already closed the primary-thread handle), and the
suspended-assign-resume order closing the spawn-before-assign race is the
correct production pattern. But W2's clean reimplementation should prefer
retaining the thread handle (`CreateProcess`/`ResumeThread`) or carry an
explicit fallback rationale — undocumented `ntdll` entry points are a
long-term maintenance risk the handoff note should name.

### S7 — MEDIUM-LOW: coverage gaps around the proven core
Gaps, none invalidating Q1: no test for `Job.Close()` as the kill primitive
(supervisor owner-exit covers kernel close, not explicit close); no test that
a failed `StartInJob` assignment kills the suspended child instead of leaking
it (`start_windows.go:35-45`); no sleep-package tests at all (appropriate for
an owner-gated live check, but the "never `ES_DISPLAY_REQUIRED`" invariant
rests on an unused constant, `sleep_windows.go:21`, which no compiler rule
guards); and the branch never mentions brief D4/D22's `ErrWaitDelay`-after-
kill or below-normal priority (brief:310-312) — correctly W2's problem, but
the README non-goals (`kill/README.md:48-53`) should name them so W2's
checklist inherits them.

### S8 — LOW: identity captured after refusal has a micro race
`AssignPID` captures the fallback `Identity` only after assignment fails
(`jobobject_windows.go:177-180`); in the microseconds between refusal and
capture the PID could die and be recycled, after which `Verify()` would
faithfully verify the *wrong* process. W2 should capture identity at start
(and persist `run_pid_created` per brief D10) before assignment. The
acknowledged verify→`taskkill` non-atomicity (`identity_windows.go:99-103`,
`kill/README.md:50-52`) is inherent to `taskkill` and correctly disclosed —
job object primary, fallback narrowed — no change needed beyond keeping that
disclosure in W2.

### S9 — LOW: test cleanup uses identity-free `taskkill`
`cleanupKill` (`kill_test.go:109-118`) kills bare PIDs from pidfiles. Fresh,
test-owned PIDs make this low-risk in practice, and the 600 s self-expiring
sleepers bound leaks if the test binary is hard-killed; `TestMain`'s helper
build with its own 3-minute context timeout (`kill_test.go:48-55`) is good
hygiene. Noted for consistency with the D22 discipline, not blocking.

### Positives worth recording
The alive-before-kill assertions (`kill_test.go:158-167,197-203`) make the
proofs non-vacuous; the mismatch-refusal test proves the process survives a
refused kill (`identity_test.go:48-71`); `KillVerifiedTree`'s 15 s context and
hidden window, and including localized `taskkill` output only as raw error
text (never parsed, per D24), are correct; the Q2 checklist restores every
setting it touches and honestly lists what it does not prove (lid/hibernate/
Modern Standby, `CHECKLISTS.md:84-90`); Q2 was built but not run, honouring
the owner gate.

## Per-area verdicts

| Area | Verdict | Why |
|---|---|---|
| Correctness | **READY** (for Q1 as built) | Suspended-start/assign/resume, kill-on-close, owner-exit, and verified-fallback proofs all pass independently; no defect found in the Q1 mechanism. Caveats S4/S8 are handoff risks for the W2 reimplementation, not defects in the proof. Q2 code is correct-shaped but deliberately unrun. |
| Spec conformance | **CHANGES-NEEDED** | Incomplete W0 (S1: Q3–Q5 absent, §12.1–3/6 open), wrong location vs brief `tool/spike/` + nothing-merges rule (S2). Correctly avoids XML per D29, but doesn't record the D29 replacement either. |
| Test coverage | **CHANGES-NEEDED** | Q1 proofs are genuine and strong; refusal path synthetic-only (S5), Close/assign-failure/sleep invariants untested (S7), and a lasting-suite host policy undecided (S5). |
| Windows-specific risks | **CHANGES-NEEDED** | Non-Windows build break if merged under `internal/` (S3, verified); undocumented `NtResumeProcess` handoff (S6); inherent `taskkill` verify/kill race accepted but must stay documented (S8). Q2 live behaviour (Modern Standby etc.) unproven by design until the owner runs the checklist. |

## Recommended disposition

PM: accept Q1 as proven for the W2 shape (brief's narrowed gate), relocate the
spike to `tool/spike/` before merging (S2), stamp Q3–Q5 open in the checklist
and `progress.md` (S1), carry S4/S6/S7/S8 into the W2 brief as explicit
handoff items, and schedule the Q2 live run only on the owner's go.
