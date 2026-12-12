# Away Team — Agent Swarm Board

The single board for this project. Task ids, owners, stages, claims, interface changes and handoffs
live here. Prompts and chats are transient; this file survives them.

**Status:** stage 0c — planning. Nothing is built or delegated for implementation until the owner
gives the final go. Four brief reviews and one record review are in (`*.claude-sonnet-5-5…`); brief
v3 is owed (D16–D28 in `progress.md`). This board is the claims/handoff layer only — the plan,
workstreams and decisions live in `initial-prompt.md`.

**Precedence:** follow `initial-prompt.md` §0 (spec → brief → feedback). The `nvimos-meta` proposal
records why/what and points here; review files are advice, not decisions.

---

## 1. Roster and model fallbacks

Free models can run out of credits. When a spawned agent fails with an auth/quota/credit error, the PM
re-spawns the same task on the next model in the chain and records the swap in §7.

| Role | First choice | Fallback 2 | Fallback 3 | Notes |
|---|---|---|---|---|
| PM / integrator | **owner-designated session — pending a single-PM pick** | — | — | brief §7.1 names Muse Ember; the owner's earlier instruction named the DeepSeek session; see `progress.md` §6.7 |
| Reviewer A — Windows APIs, Go, risk | `opencode/deepseek-v4.1-flash-free` | `opencode/flint-v1.1-free` | `opencode/mimo-v2.6-flash-free` | spec-review verdict read first |
| Reviewer B — spec compliance, paths | `google/gemini-flash-latest` | `google/gemini-3.5-flash-lite` | `opencode/seaglass-alpha-free` | |
| Reviewer C — operations, recovery, simplicity | `opencode/muse-ember-1.1-free` | `opencode/tidepool-alpha-free` | `opencode/iceman-free` | |
| W0 spike | `opencode/deepseek-v4.1-flash-free` | `opencode/flint-v1.1-free` | `opencode/mimo-v2.6-flash-free` | owner-gated runs only |
| W1 foundation (A) | `opencode/subq-savant-1.4-free` | `opencode/hy4-flash-free` | `opencode/nemotron-3.5-super-vl-free` | paths, makefile scan, store |
| W2 execution (B) | `opencode/deepseek-v4.1-flash-free` | `opencode/flint-v1.1-free` | `opencode/mimo-v2.6-flash-free` | probe, runner, process tree |
| W3 CLI + slice (C) | `opencode/flint-v1.1-free` | `opencode/muse-ember-1.1-free` | `opencode/tidepool-alpha-free` | |
| W4 tick/sched/power (D) | `opencode/mimo-v2.6-flash-free` | `opencode/hy4-flash-free` | `opencode/subq-savant-1.4-free` | |
| W5 input/UI (E) | `opencode/tidepool-alpha-free` | `opencode/seaglass-alpha-free` | `opencode/nemotron-3.5-super-vl-free` | gated on W0(e) |
| R review | fresh model, never the builder | any free model | — | builder ≠ grader |

**Fallback rule:** one retry on the same model only for a transient transport error; for a credit/quota
error, go straight to the next model. Never silently change the task; the board records which model
produced which artifact.

---

## 2. Phase and gates

| Stage | What | Owner | Gate to leave the stage |
|---|---|---|---|
| 0a | Spec written, feedback collected | owner + reviewers | spec agreed (done) |
| 0b | Brief v1 → v2 → v3 after reviews | PM | v3 folds D16–D28 |
| 0c | Owner's final go | owner | explicit go |
| W0 | Spike: job object, task death, stay-awake, injected flags, locked desktop, task XML | PM + 1 agent | spike report in `progress.md`; nothing merges |
| Freeze | `internal/job` + interfaces + `log`/`dur`/`tick` | PM | compiles, reviewed |
| W1 | Foundation: paths, Makefile scan, store, ids | Agent A | package tests, concurrent-add, corrupt-store, id collision |
| W2 | Execution: probe, runner, process tree | Agent B | timeout/tree kill, parse branches, tripwire |
| W3 | CLI core + vertical slice | Agent C | parser tables + scripted dummy-Makefile e2e |
| W4 | Tick loop, scheduler XML, power | Agent D | fake-driven transitions, XML round-trip |
| W5 | Input hooks + UI jobs, gated on W0(e) | Agent E | decoder + grace state machine |
| R | Fresh-model review of each wave | Reviewer R | re-runs checks, builder ≠ grader |

---

## 3. Claims

One lane per stream, one worktree per lane (`../nvimos-away-team-<stream>`), branch `PR-<stream>` from
local `main`. No two lanes claim the same path.

| Lane | Branch | Owned paths | Claimed | State |
|---|---|---|---|---|
| W0 spike | `PR-spike` | `tool/spike` | not yet | waiting on go |
| W1 foundation | `PR-foundation` | `internal/pathutil`, `internal/makefile`, `internal/store` | not yet | blocked by W0+freeze |
| W2 execution | `PR-exec` | `internal/proc`, `internal/probe`, `internal/runner` | not yet | blocked by W1 |
| W3 cli | `PR-cli` | `cmd/away`, `internal/cli` | not yet | blocked by W1 |
| W4 sched | `PR-sched` | `internal/sched`, `internal/tick`, `internal/power` | not yet | blocked by W2 |
| W5 io | `PR-io` | `internal/input` | not yet | gated on W0(e) |
| shared | — | `internal/job`, `internal/log`, `internal/dur`, `go.mod`, `agent-swarm.md`, `progress.md`, `initial-prompt.md` | PM only | — |

Rules for a claimant: edit only your paths; if a test needs a fixture in another lane, put it in your
own `_test.go` or ask the PM. Report every deviation from the frozen contract.

---

## 4. Interface-change log

Shared shapes change only through the PM, one entry per change (newest last). Builders code against
the latest entry, not against their memory of the prompt.

| Date | Shape | Change | Decided by | Affects |
|---|---|---|---|---|
| 2026-12-12 | `internal/job.Job` | initial contract (see `initial-prompt.md` §3) | PM | all |

---

## 5. Handoff notes

Asynchronous notes between lanes and the PM. Short enough to read in one pass.

- `2026-12-12 PM` — **this board is being retired to claims and handoffs.** Brief v2 (`initial-prompt.md`)
  is the plan and the decision document; `progress.md` §3 is the decision/status record. The old
  lane table (A–E, pre-spike) and the old D-table in §9 are superseded; §9 now points to the brief.
- `2026-12-12 PM` — reviews: Muse Ember returned "ready with changes". DeepSeek and Gemini still
  running. Review findings are advisory; the PM decides and records the decision in the proposal's
  "Decided" section before the owner's go.
- `2026-12-12 PM` — three earlier spec reviews exist: `away-spec.gemini-3-flash-preview#google.md`,
  `away-spec.mistral.md`, `away-spec.deepseek-v4.1-flash-free#opencode.md`. Two of them find the same
  two blockers: the stall guard's `last_count` has no source in the probe contract, and the
  Task Scheduler section cannot be built with `schtasks` alone. Both are resolved in the brief
  (§2.2 D1 status line with count; §2.2 D6 task XML).
- `2026-12-12 PM` — brief review verdicts so far. Gemini Flash Latest
  (`initial-prompts.gemini-flash-latest.md`): **ready with changes** — critical: count source
  (settled), `jobs.lock` scope (settled), **shared interfaces must be frozen as Go types before
  delegating** (accepted; stage 1 grows), regex/hash-format nits (accepted), prune
  terminal-states-only (already in brief §2.1 OPEN-7). Muse Ember
  (`initial-prompts.muse-ember-1.1-free.md`): **ready with changes** — five demands, all
  spec-level, folded into the stage-1 backlog below (crash recovery, UI deferral decision,
  stay-awake + pre-flight deferral, battery/prune/snapshot edges, observability). Muse's core
  proposal worth taking seriously: a **vertical slice first** (A+B+CLI non-UI, manual tick,
  dummy Makefile) instead of five parallel streams.
- `2026-12-12 PM` — Gemini 3 Flash Preview's brief review
  (`initial-prompt.gemini-3-flash-preview#google.md`) re-raises the DeepSeek blockers (count
  source, env capture, long-lived tick, job object, task XML, execution state, UI spike) as if
  they were unaddressed, and cites brief sections (a `Job` struct, per-agent deliverables) that
  do not exist in `initial-prompt.md` — it likely reviewed an older or partly imagined structure.
  Value: independent confirmation that the DeepSeek blockers are the right list; all are already
  settled in the brief (§2.2 D1, D3, D4, D5, D6, D8; §2.3 UI). Its one fresh point — the
  runner must define its stop-check interfaces before Agent E lands — is already stage-1 freeze
  scope. No brief change needed from this review beyond what v2 already owes.
- `2026-12-12` — DeepSeek's own brief review landed last
  (`initial-prompts.deepseek-v4.1-flash-free.md`, 248 lines): verdict **not ready**, same four
  blockers plus D16–D24 in `progress.md` §3.4 — cross-process lock primitive (`LockFileEx`, not
  `O_EXCL` files), `internal/log`/`internal/dur`/`internal/tick` frozen by the PM (logging is needed
  by A/B/C/E but was owned by the last-merged stream), task XML read-merge-write in UTF-16LE (never
  `/F`, which clobbers `WakeToRun`), `StopIfGoingOnBatteries=false` + explicit `ExecutionTimeLimit`,
  `Finished` timestamp for prune, `make -pn` as the variable-scan baseline, MAX_PATH counted in
  UTF-16 units, `ErrWaitDelay` ignored when away killed the tree, `HIBERNATEIDLE`, localized
  `powercfg`/`schtasks`, the 300 ms hook timeout + watchdog, and the RDP/pen/touch injected-bit
  caveat. These are the v3 delta; D1 and D8 remain the owner's.
- `2026-12-12 PM` — **brief v2 is owed before stage 1.** Deltas to fold in (from the two brief
  reviews, PM-accepted): crash recovery (`running_since`/`run_pid` on the job, one stale-lock
  rule: PID+creation/heartbeat, reap-and-log; `jobs.json` schema version + `.bak` +
  quarantine-and-restore), how `cancel` signals a running tick (per-job lock as signal, or
  pidfile + job object kill), probe snapshot includes `.git` and excludes OS/sync artifacts
  (Thumbs.db, OneDrive placeholders), snapshot is a tripwire not a guarantee (documented),
  per-run capped output logs (path on the job) + tick heartbeat/noop lines with
  battery/idle/sleep values, UTC storage / local display, children at
  `BELOW_NORMAL_PRIORITY_CLASS`, UI-job grace shorter than 5 min, hash input strictly
  `dir + "\n" + target + "\n" + sortedVars` (newline only, no pipes), idempotent re-add
  (return existing id). Muse's counter-proposal on UI (defer to v1.1) competes with the brief's
  spike-first gate — decision at D8 stands: spike decides; if it fails, UI is deferred.
- `2026-12-12` — **planning records written outside this repo.** `nvimos-meta` now holds
  `openspec/changes/away-team/` (`proposal.md` with the dated decisions, `tasks.md` with Build and
  Verify) and `backlog/tasks/task-312 - away-team-probe-admitted-job-queue.md` (`Change:` back to the
  proposal). The single progress record is `progress.md` here: phase gates, decision log D1–D15,
  stream table, delegation log, verification log, owner questions, and the sources of the working
  rules (the agent-collaboration playbook, the 2026-12-10 workflow review, the meta proposals on
  agentic planning, verify-agent-work and ops-agent-workflow). `agent-swarm.md` remains the board
  (roster, claims, interface log, handoffs); `progress.md` is the running record. Both are PM-only
  writers; builders and reviewers report, they do not edit them.
- `2026-12-12 muse-ember session (OpenCode)` — owner answers recorded in `progress.md`: D11
  tick = **session pass** (supersedes long-lived), D8 UI = **spike-gated after core**. Dual-PM
  collision (this board names DeepSeek PM; brief §7.1 names Muse Ember; a Sonnet session also
  wrote records here) flagged to the owner for a single-PM pick; no duplicate review round
  launched (Sonnet + DeepSeek + Gemini + Muse reviews already in `.archive/`). Sonnet must-fixes
  on brief v2 entered as `progress.md` D25–D28.

---

## 6. Merge order

`PR-spike` → freeze (`internal/job`, `internal/log`, `internal/dur`, `internal/tick`) →
`PR-foundation` → `PR-exec` → `PR-cli` → `PR-sched` → `PR-io` (only if W0(e) passes). One at a time
into `main`, PM only. Each merged tip must build; the PM tags `pre-join-<lane>` before any rebase.
Integration lands on `main` in this repo (single-repo project), then the meta task/proposal move to
the next status. Full order: brief §5.

---

## 7. Delegation and swap log

One line per spawn, return or fallback swap.

| # | When | Role | Model | Session | Result |
|---|---|---|---|---|---|
| 1 | 2026-12-12 | Reviewer A | `opencode/deepseek-v4.1-flash-free` | `ses_d965b3658ffeTdFPPGN0h4fIqm` | done — `initial-prompts.deepseek-v4.1-flash-free.md` (archived), verdict not ready |
| 2 | 2026-12-12 | Reviewer B | `google/gemini-3-flash-preview` | process `…5804fc63d5fb230e80234135` | done (exit 1, file landed) — `initial-prompt.gemini-3-flash-preview#google.md` |
| 3 | 2026-12-12 | Reviewer C | `opencode/muse-ember-1.1-free` | `ses_d965afea1ffekJ0wvh65SVZ7bW` | done — `initial-prompts.muse-ember-1.1-free.md` |
| 4 | 2026-12-12 | Reviewer B2 | `google/gemini-flash-latest` | — | done — `initial-prompts.gemini-flash-latest.md` (spawned outside my session; kept, it reviews the brief) |
| 5 | 2026-12-12 | Spec reviewers (stage 0a) | `google/gemini-3-flash-preview`, mistral (main session), `opencode/deepseek-v4.1-flash-free` | — | done — the three `away-spec.*.md` files |

---

## 8. Working rules (what we learned, applied here)

Drawn from `nvimos-ops/doc-wip/readme.2026-11-19.agent-collaboration.md` and the ops workflow review.
Only what fits a single Go repo with a PM and parallel builders.

1. **Commit the decision before spawning.** Spec, proposal and the API contract are the shared source
   of truth; builders implement a decision, not argue one.
2. **Write the contract as code-shaped text.** Signatures, types, null/empty semantics, error
   behaviour. A word like "execution" is not a boundary.
3. **Ownership table includes tests and docs.** Name the files each lane must not edit.
4. **Worktree per lane.** Shared checkout only for a tiny change with disjoint files.
5. **One integrator, one merge at a time.** Worktrees stop edit collisions, not ref collisions.
6. **The PM is the message bus.** Agents cannot talk to each other; forward contract changes to every
   running lane in the same turn.
7. **Report deviations, not just summaries.** "What I changed from the contract" first, file list
   second.
8. **Code-complete ≠ merged ≠ verified ≠ programme done.** Four states; the board records which.
9. **Agents do not commit beyond their lane branch; the PM merges and commits the board.** The owner
   keeps the final say on `main`.
10. **Targeted tests while coding, one integrated sweep at a handoff.** Do not turn testing into the
    main activity.
11. **Never run a machine-wide kill/clean/reset.** Read every destructive instruction as if all lanes
    run it at once; scope to "what you started".
12. **Name the bookkeeping owner.** Here: the PM moves proposal/task statuses at integration; builders
    report, they do not edit `nvimos-meta`.
13. **Rules added mid-run go to the running lanes**, and new code is reviewed against them.
14. **Verify from the user's seat.** A builder's "done" is optimistic; the PM reads the files and runs
    the boundary test.
15. **Budget awareness.** Log model swaps; do not re-spawn a finished agent just to re-ask; resume the
    session with a follow-up message instead.

---

## 9. Decisions and open items

**Superseded table removed.** The normative decisions are initial-prompt.md section 2.2 (D1-D14);
the pending v3 findings are D16-D28 in progress.md section 3.4. Do not cite this board for a
decision - it records claims, handoffs and who is working where.

Owner-gated items at the final go: brief section 10 (six questions) plus the single-PM pick and the
spec-v2 question in progress.md section 6.