# CLAUDE.md — Away Team (`away`)

Rules for any agent session working in this repo. Read `progress.md` (§3 decision
ledger is the single source of truth) and `away-spec.md` before doing anything.

## Reply style (Project Director, 2026-12-14)

- Tone and formatting: follow `~/.claude/CLAUDE.md` "Reply voice: Data" and "Reply
  layout" (Project Director, 2026-12-16). The rules below still apply.

- Reply terse: short, brief, to the point. No elaboration, no preamble,
  no restating the question. Bullets and commands over prose.
- Keep bullet sentences to 88 columns. Do not let a line wrap: split a long
  sentence into sub-items instead.
- Front-load each sentence: the most important information comes first.
- Use direct, plain language: no metaphors, imagery, or decorative jargon.
  State exactly what is meant; advanced vocabulary is fine when it stays clear.
  Do not simplify content — explain real details in plain terms.

## Terminology (Project Director, 2026-12-14)

- Use "probe" (input-hook probe / input device probe), not "spike".
- `make research-probe` is an interactive test runner, not a "harness".
- Project files/specs use the renamed paths: `tool/probe/` (legacy `tool/spike`
  removed), `research.gui-subsystem-haiku.md`, `help-layout.md`.

## Log/list output conventions (Project Director, 2026-12-15)

- Run tables (Project Director, 2026-12-15, supersedes the old line form):
  - `away runs`: `exit  id  start  age  dir  target`.
  - `away logs -l`: `id  start  age  bytes  dir  target`.
  - `away info` tables use the same order, plus `vars` (and `path` for logs, home as `~`).
  - Only the id is coloured, with the job directory's palette colour (Project
    Director, 2026-12-15, TASK-348; target is plain).
  - One header row naming the columns; `-r` reverses data rows only.
  - Columns aligned to the widest value; exit, age and bytes right-aligned; dir
    right-aligned.
  - start is the UTC start `YYYY-MM-DD-HHMM`, never the raw filename.
  - age is `Ns ago` under 1 minute, `Nm ago` under 1 hour, else `Nh ago`;
    `away info` omits "ago" (`Ns`, `Nm`, `Nh`).
  - dir/target/vars come from the store, else the log header; `-` only if unknown.
- Palette: no red, no green; they read as failure/success (Project Director,
  2026-12-15, TASK-348).
- Colours: only the id, in the job directory's palette colour; target, start and
  dir are plain; padding sits outside colour codes; no colour on a non-TTY or with
  `NO_COLOR`. `away list` colours `id:` with its directory colour.
- `away logs -l` ends each row with the log `path` (home as `~`); there is no
  `logs dir:` line (Project Director, 2026-12-15, TASK-370).
- `away logs -v/--verbose` works with and without `-l` and streams all matched logs
  oldest -> newest (newest at bottom); `-r/--reverse` reverses content/list order.
  `-v`/`-r` with `-N` or `--prune`, and `-r` without `-l`/`-v`, are usage errors.
- See `away-spec.md` §3 for the full contract and `help-layout.md` for help output.

## Milestone and feature freeze (Project Director, 2026-12-15)

- Override (Project Director, 2026-12-15, later): disregard the freeze until
  release 26; there are no users yet. After release 26, freeze only significant
  changes. Approved `internal/job` addition: `Checker` field (TASK-355).

- Active milestone from 2026-12-16 (Project Director, D62): `release26` (m-0, due
  2026-12-28). Approved: `away-spec-gaps`, `away-resume-kinds`, `away-loop-guard`.
  `away core stable` (m-5) is complete; tag `v1.0.0` on `76cf6da`.
- Former active milestone: `away core stable` (backlog milestone m-5, due 2026-12-31).
  Finish its open tasks first: test suite (TASK-335), input-hook probe runner and
  live checks (TASK-337/TASK-338), one GUI-subsystem `away.exe` (TASK-342).
- Resume agents work the milestone tasks first and stop when they are complete.
- No new feature work until the milestone is complete and a stable tag/version exists.
  Further features are restricted/deferred to 2027 Q1 (milestone Q1 2027 / m-3) or
  later unless the Project Director explicitly approves.
- `*.exe` is gitignored from 2026-12-15. Removing previously committed binaries from
  git history is TASK-344, to be done only after the stable tag (Q1 2027).

## Makefile (Project Director, 2026-12-16)

- The Makefile stays bash-based (`SHELL := bash`); this overrides the global pwsh rule.
- `##@` section headers are not required.
- Variables and parameters we define are lowercase; names from the environment or
  set by something else stay uppercase (`SHELL`, `GOEXE`, `HOME`).
- Keeping `make help` current:
  - Every target has `## description` on its rule line; `help` lists only those.
  - A target that should stay unlisted has `# no-help: <reason>` on the line above.
  - A change that adds, renames or changes a target or its parameters updates the
    description in the same commit; parameters are named there (`real=1`).
  - No test enforces this (Project Director, 2026-12-16).
  - Review: run `make help` and compare it with the diff before committing.

## Naming the user (Project Director, 2026-12-14)

- Call the user "Project Director" in replies and new text. Do not use
  "owner", "OP", or "PC".
- Existing recorded decisions and lines that say "(owner, <date>)" or
  "(OP, <date>)" stay as written; new decisions use "(Project Director, <date>)".

## Roles

- One PM (the main Vibe session) owns merges, the decision ledger, spec amendments,
  and the delegation log. Everything the owner asks for is delegated to an agent;
  the PM verifies, merges, and records.
- Max 4 concurrent agent slots, role-agnostic (build / review / spike). The PM
  occupies none. Spawning is via `opencode run -m opencode-go/<model>` only:
  use the paid OpenCode Go models; do not call other providers directly
  (`deepseek/*`, `google/*`, `xai/*`, `github-copilot/*`) and do not use the
  free-tier `opencode/*` models (OP, 2026-12-14, D58). The old `vibe -p`
  route stays only as history (Vibe is quota-dead; `VIBE_CWD`, there is NO
  `--cwd` flag).
- Role choice follows the strengths notes in `roster.md` (sourced from
  `~/Notez26/roster-free.strengths.txt`): only strong builders build; do not
  hand all review/second-opinion/reflection work to one model or family —
  rotate among capable models with some randomness until refined (OP,
  2026-12-14, D58). Price table: `roster.md` "OpenCode Go price list" (input-first
  order; Go monthly limit; cache read; MiMo-V2.6-Pro allowed 2026-12-14). Prefer
  models cheaper on input when input volume dominates; avoid unavailable/expensive
  models unless the Project Director approves.
- Claude CLI PM sessions (Project Director, 2026-12-15): builders are Claude subagents
  on `sonnet`, effort `low`; every other role uses `haiku`, effort `low`.
  - Also consider the OpenCode Go roster for each role; do not use Claude-only models.
  - In `away-resume` and other resume or build-out runs, the resume instructions and
    the OpenCode Go roster decide. Details: `roster.md` "Claude CLI sessions".
- Every spawn is logged in `progress.md` §4 delegation log with **date, role,
  model, process id, and result**. Roster/performance notes go in `roster.md`.
- **Failure logging rule (Project Director, 2026-12-14):** a delegation that
  fails for any reason — timeout, provider protocol error, quota/token limit,
  model restriction, scope refusal, or no output — is logged in the same turn
  as a `progress.md` §4 row with the cause and whether any work was done.
  This covers subagent-tool delegations too, not only CLI spawns. Model
  availability failures also go in `roster-events.tsv` / `roster.md` so later
  delegation decisions see them.
- **Prompt archive rule (owner, 2026-12-13):** every agent's task prompt is kept
  on disk, git-ignored and never committed (OP, 2026-12-22), in the main checkout
  at `.prompts/<ymd-hm>-<builder-agent>-<task>.md` (timestamped to
  the minute, e.g. `2026-12-13-0120-states-builder-running-scheduled-split.md`),
  with the agent's final message/response/summary appended in a separate
  section after completion, and any review/testing summaries, conclusions, and
  verdicts for that lane in their own section too. One file per spawn; the PM
  writes the file, agents never do. If a prompt or response is unrecoverable,
  archive the stub with an explicit note rather than dropping the lane.
  Archiving is automatic and unconditional: it is a standing background part of
  every delegation, done without asking the owner and without mentioning it —
  the owner never needs to request it or approve it.

## Coordination across sessions (Project Director, 2026-12-14)

- The claim/merge/handoff protocol lives in `agent-swarm.md` (§3 handoff
  protocol, §5 active lanes); this section is the short list of hard rules.
- Multiple PM/agent sessions share one working tree and one set of worktrees.
  Before any stash, merge, commit, worktree creation, or branch deletion,
  run `git status --short` and `git stash list`; if in-flight work is present
  (modified tracked files, stashes, or unmerged worktrees), stop and coordinate
  instead of overwriting it. Never stash, pop, or drop a stash that belongs to
  another session without recording it in `progress.md` §4.
- Claim first: write a lane row in `agent-swarm.md` §5 (lane name, branch,
  owned paths) before editing `main`; stage explicit paths only, never
  `git add -A` / `git add .`.
- Verify on a clean worktree: never stash another session's WIP to get a
  testable tree — use the lane's own worktree or add one from `main`.
- Worktree location (Project Director, 2026-12-14): new lane worktrees go
  under `../nvimos-away-team.ws/<lane>` (sibling folder of the main checkout
  with the `.ws` suffix), not as siblings named `../nvimos-away-team-<lane>`.
  Existing worktrees stay where they are; apply this to new lanes only.
- Help output layout (Project Director, 2026-12-14): follow `help-layout.md`
  (commands in one column, flags ~4 columns right of the first argument,
  descriptions aligned per section). Every defined command and current flag
  must appear in help; tests cover presence only, never column positions.
- Usage forms (Project Director, 2026-12-15, TASK-369): never join forms with
  ` | `. Stack one form per line under `usage:`, ordered by likeness; each
  shared flag gets its own column and a missing flag leaves a gap:
  ```
  usage: away logs <id>          [-N] [-v] [-r]
         away logs -l [<id>|.]        [-v] [-r]
         away logs --prune --keep N
  ```
- `make install` requires a clean tree (`git status --porcelain` empty) and
  green `go vet ./...` + `go test ./...`; a dirty tree makes the stamped git
  hash a lie. Only the PM installs after merges.
- **Model selection and automatic fallback (Project Director, 2026-12-14):**
  pick from `roster.md`; never use a model on the Expensive models list without
  explicit instruction. When the chosen model fails (token/quota exhaustion,
  provider protocol error, timeout, no output), automatically fall back to the
  next capable model in the chain and log each failed attempt in `progress.md`
  §4 (plus `roster-events.tsv` for model-limit failures). Do not stop to ask
  unless the whole chain is exhausted. The earlier contributor-only restriction
  is lifted when contributor models are exhausted or failing; prefer the
  strongest available non-expensive model for each role.
- A worktree or `PR-*` branch with no lane row may belong to another live
  session: report its state (ahead/behind, trial merge), but do not rebase,
  merge or edit it until the Project Director says whose it is (Project
  Director, 2026-12-15).
- Changes to shared files (`CLAUDE.md`, `progress.md`) go mid-file, not at the
  end: two branches appending at the end of the same file conflict on merge.
- In-flight work that is broken or split across stashes must be recorded in a
  `fix-seshion.<agent>-<ymd>-<hhmm>.md` handoff file in `doc-wip/` (template:
  `doc-wip/fix-seshion.template.md`; `doc-wip/` is gitignored), listing the
  stashes, the broken state, and a recommended resolution, before any further
  destructive git operation. A superseding handoff marks the old one
  `SUPERSEDED by <file>` at the top.

## Roster upkeep (owner, 2026-12-13)

- `roster.md` is plain bullet lists, one dated entry per fact (the former table
  form was dropped, 2026-12-14); per-model capability notes live in the section
  for that model.
- An agent that is out of credits, tokens or quota comes off the active roster
  at once: move it to the "Suspended" section of `roster.md` with the reason and
  when to retry. Do not spawn suspended agents. Move one back once a small test
  call succeeds.
- Record every suspend, resume and test call as a line in `roster-events.tsv`
  (tab-separated, append only): local time, agent, `suspend`/`resume`/`ok`,
  limit window (`minute`, `hour`, `5h`, `day`, `month`, `unknown`), retry time,
  error. Put `~` before an estimated time.

## Proposal review strategy (owner, 2026-12-13, general)

- Every formulated openspec proposal gets a fresh-context agent review before
  implementation. The PM reconciles the feedback: points the PM agrees with
  are folded in as implementable decisions; points the PM disagrees with are
  marked OPEN-DISAGREEMENT in the proposal, with both positions stated.
- OPEN-DISAGREEMENT items never block implementation; the owner may rule on
  them later. When the owner asks to implement a proposal, implement the
  agreed parts and note in the proposal what was implemented and what
  remains open.
- Reviews (prompt + final message) are archived under `.prompts/` per the
  prompt archive rule.

## Tasks and proposals (owner, 2026-12-13)

- Mixing Backlog.md tasks and OpenSpec is fine; what matters is that ops finds
  both. They live in `../nvimos-meta` (`backlog/tasks/`, `openspec/changes/`).
- Anything new, including something added to an existing proposal, gets its own
  Backlog.md task (label `project:away`) that names its change. Backlog task
  updates in `../nvimos-meta` are normal project bookkeeping.
- When work lands: tick its `away-tasks.md` box, set the backlog task status `Done`,
  and update the `agent-swarm.md` lane row. Uncommitted files from other sessions
  stay untouched (stage explicit paths only).

## away-tasks.md upkeep (owner, 2026-12-13)

- When a proposal is APPROVED, its unfinished work is added to
  `away-tasks.md` as checkbox tasks (one line + "Done when:") at approval
  time — approval without updating the task list is a miss. When work is
  implemented, tick the box only after it is tested and committed.
- `make away-refresh` re-syncs the list mechanically from the openspec
  proposals (see openspec away-tasks-refresh); prefer it over hand-editing
  when it exists.
- `make away-sync` (`tool/away-sync.sh`) runs before `away-resume wet=1`
  (Project Director, 2026-12-15): it appends open `project:away` backlog tasks
  whose milestone is active (due today or later) and unfinished `away-*`
  OpenSpec changes referenced by those tasks to `away-tasks.md`. It only adds
  boxes, never ticks; tasks with no milestone or a past-due milestone are
  skipped.

## Hard rules for spawned agents (put these in every prompt)

- Own only the paths in your scope. `internal/job` is a frozen contract — never
  edit it; report a deviation instead. Spec changes go through the PM only.
- Zero third-party dependencies is a strong preference, not a red line: keep
  `go.mod` dependency-free where the stdlib suffices, but a well-maintained
  package is allowed when it clearly beats hand-rolling (owner, 2026-12-12).
  State the trade-off in the final report when adding one.
- **Strong preference, not a red line:** avoid editing text files with heredocs,
  `python`, `sed`, or `perl` batch rewrites — agents tend to get stuck on shell
  quotation. Use editor tools. If a single mechanical substitution is genuinely
  simpler with one of those, it is allowed; verify by diff afterwards.
  A scripted edit that ran fast and succeeded is not a deviation: do not report
  it (Project Director, 2026-12-15); the objection is heredoc failures and slow,
  many-step edits.
- Wrap every shell command in an explicit timeout.
- Commit per logical feature. Message trailer: `Built by: <agent>` (plus
  `Co-Authored-By: agent <agent@it-agent.no>` for opencode agents). **Never push.**
- Final report is deviations-first: deviations, what you built, test results
  (commands run and output read, not claims).

## Workflow (builder → reviewer → fixer → merge)

1. PM creates a worktree + branch `PR-<lane>` from main, tags `pre-join-<lane>`
   before any rebase. One lane at a time merges: foundation → exec → cli → sched → io.
2. Builder implements; PM independently verifies (`go vet ./...`, `go test ./...`).
3. A *different* model reviews, writing `review.<lane>.<model>.md` in the main
   repo (reviewers never edit code or each other's reviews). Cross-model review
   is mandatory — same-family review pairs have correlated blind spots.
4. Blockers are fixed on the same branch by a fixer. A separate verifier agent
   (not the builder, fixer or reviewer) then proves the behaviour by building
   the binary and using it as a user would, with a temp `LOCALAPPDATA`; the PM's
   own checks do not replace it (owner, 2026-12-13). Only then is it merged
   `--no-ff` by the PM with a merge message naming the review. Worktree and
   branch are deleted after merge.

## Testing discipline

- Tests must prove behaviour (real processes, real make) not restate code.
  No test writes to the user's real `%LOCALAPPDATA%\away` — override
  `LOCALAPPDATA` in e2e. `AWAY_FAKE_IDLE=1` is the frozen fake-idle seam (D32).
- Slow real-process tests live behind the `slow` build tag.
- Build a helper binary (fakemake) once per test run (`buildFake`), never once per test.
- A new or changed subcommand goes into `away-spec.md` section 3 and the help text in the same commit.
  Help stacks (D53, `helpSections` in internal/cli/help.go): `-h` is bare bones
  (at most 24 lines), `-hh` one line per command, `-hhh` adds short notes; full
  documentation goes in the section's `full` text or the per-command `--help`
  (`commandHelp` in internal/cli/usage.go). Update every level a change touches.
- Default fast suite: `make test` (`go test ./... -timeout 15s`). Extended:
  `make test-slow` (`go test -tags slow ./... -timeout 300s`).

### Timeouts (adapted from nvimos-ops)

- Every run has a timeout at two levels: per package via `go test -timeout 15s`,
  and per shell command via the tool timeout (a few minutes, never the 10-minute
  max; file ops get 10 s).
- Never wait on a hung test: kill it and rerun one package at a time while
  iterating.
- Run only the packages/files covering the change, not the whole suite; run
  `go vet ./...` after every change.

### Cleanup (adapted from nvimos-ops)

- A test cleans up after itself: no temp dir, fixture, or artifact left behind.
  All temp state goes through `t.TempDir()`; verify the temp-folder count is
  unchanged before/after a run.
- A killed or crashed run leaves artifacts behind: remove them (temp folders,
  headless processes) and do not leave them for the user.
- Rerun a single package before calling a failure a regression — full-suite
  runs flake under concurrency (concurrency 4 here); a solo pass may be
  environmental.

### Seams and determinism

- Tests that need a real resource (process, make, Task Scheduler) use seams/
  injected probes or mocks, not real I/O in the test body where it can hang.
- Mock out the Task Scheduler service (and process spawning) where it saves;
  keep real tests where behaviour depends on the real thing.
- Real-process/e2e tests that touch the network or the real Task Scheduler
  belong behind `slow` or a one-off check, not the default suite.

### Test authoring (adapted from gitcrawl, nvimos-ops)

- Two suites: default `go test` is fast (normal cases, high-impact regressions);
  slow/edge cases go behind the `slow` build tag. Keep `go test ./...` under
  ~15 s; if new tests push it over, make the slowest faster first.
- Be pragmatic: few and fast, but shown to catch mistakes. Plant bugs to prove
  a test catches them; judge by planted bugs caught per second, not case count.
- Test at the lowest level that shows the mistake (function with bytes in the
  test, no git/files/process), then one integration test proving the parts work
  together.
- First check if a new case fits an existing repo/table/helper — nearly free;
  a new repo costs. Look in helpers before writing one.
- Reuse a single repo/table via `t.Run` subtests; make a repo once and copy it.
- `t.Parallel()` unless the test touches shared state (globals, settings,
  limits); then run it alone (`alone(t)` style) or via `TestMain`.
- A test should take <1 s; >5 s means make it faster or ask. Measure
  (wall vs processor time) before optimizing.
- Fixed cases with known good/bad states; save golden/expected answers and the
  tool version that produced them. Use `GITCRAWL_UPDATE`-style env flags to
  regenerate, only when the new answer matches.
- Clarity over brevity: one thing per condition with a message stating what
  should hold; plain Go with full names (compiler-checked), no mini-languages
  in strings; `expect`/helper structs over pointer conditions; never `%+v` a
  struct (use `describe`).
- One file per subject, one test per thing that can go wrong. Move code in one
  commit and change it in another.
- Temp location: `GOTMPDIR` wins over `TMPDIR`; set your own temp dir when
  running `go test` directly and delete it afterwards, including after a kill.
- Interactive runs (Project Director, 2026-12-15): `make research-probe` and
  live checks are run by the Project Director or by an away job, through any
  away-scheduled target (`away-resume`, `cook`, `continue`; the name is
  arbitrary). An away job runs them itself, records results and ticks the box;
  it does not wait for the Project Director. Close the windows it opened. If a
  check needs real hardware input the away job cannot supply (a physical key or
  click), record the partial results and note what was skipped.
- A killed/crashed run leaves artifacts: remove them and don't leave them for
  the user. Verify temp-folder count is unchanged before/after.
- Rerun a single package before calling a failure a regression (concurrency
  flakes at 4 slots).

## State files

| File | Role |
|---|---|
| `progress.md` | decision ledger (§3), streams, delegation log (§4); completed items pruned after ~7–14 days, history lives in `git log` |
| `roster.md` | agent roster in plain bullet lists (dated entries, capability notes per model); source of truth for spawns |
| `agent-swarm.md` | claims / merge order only (PM-owned) |
| `away-spec.md` | the spec; PM amends, changes logged as D-numbered decisions |
| `help-layout.md` | help output layout rules (commands/flags columns, presence tests) |
| `research.gui-subsystem-haiku.md` | research report for GUI-subsystem away.exe console handling |
| `.archive/` | dated snapshots of folded-in feedback files (gitignored) |

## Session learnings (2026-12-14)

- Full `go test ./...` runs flake under contention; rerun a single package
  before calling a failure a regression (Testing discipline).
- Per-package budgets: cli ~11s, runner ~9s, tick ~14s, harness ~12s,
  store ~5s, sched ~11s. Default suite target <15s per package.
- Heavy real-process tests belong behind `//go:build slow`; use `make test-slow`.
- Mock the process runner and Task Scheduler seams; replace sleeps with
  `testing/synctest` where deterministic.
- `fakemake` is cached (<=4 versions, LRU, `make clean` removes); never
  commit a prebuilt.
- `away remove` now supports `--failed` in addition to --rejected/--cancelled.
- Task scheduler (schtasks) is the abstraction target, not Git.
- Provider rule D58: only `opencode-go/*` models; never direct providers or
  free-tier. Strongest available non-expensive for coding: DeepSeek V4.1 Flash
  (SWE-bench 88.7, 25h runway).

## Session learnings (2026-12-15, input-hook probe)

- Input probes never assume a keyboard layout (Dvorak, Colemak, custom):
  measure key codes first by sending the characters into the probe's own
  input box (`tool/probe/inputbox`), then expect those codes.
- AHK in probes: v2 has no `SendRaw` (`Send "{Raw}..."`); `SendText` is
  VK_PACKET 0xe7; `SendPlay` is blocked on Windows. Run each script with
  `/ErrorStdOut` and a hard 15 s timeout, and keep its logs.
- The hook logger appends to its `-out` file: delete it first, one log per check.
- A probe target window must be GUI-subsystem (`-H=windowsgui`) and found
  by window class; a console exe's terminal title can match its window title.

## Session learnings (2026-12-15)

- Parallelizing tests with `t.Parallel()` gives large wins: tick 14s -> 3s,
  harness 12s -> 2.3s, cli ~11s -> 7.7s. Add t.Parallel() to independent
  tests; mark shared-state tests (t.Setenv, os.Chdir) as sequential.
- Agent runs must not be killed mid-task: give them a long timeout (hours)
  or run in a terminal (tmux). Partial edits get reverted.
- `go test ./...` full parallel runs flake under contention; verify per
  package, then a full run. Use `-p 1` to reduce contention when needed.
- `t.Setenv` inside t.Parallel tests deadlocks; keep them sequential.
- Build errors in test files (bad imports) break the whole package; check
  `go vet` before trusting a green test run.
- The away-resume agent works through away-tasks.md: one task, test, commit,
  tick. It may need human decisions written under the task.
- DeepSeek V4.1 Flash (opencode-go) is the current away-resume model.
- `away remove .` removes all jobs tied to the current folder (exact folder,
  no subfolders; not combinable with other selection flags; live-run guard kept).
- Bare `away` batches target checks into one `make -pn <target>...` call and
  splits only on nonzero exit (`makefile.CheckTargetsWithRunner`); 12 targets
  went 11.9s -> ~2s. The remaining cost is make parsing the Makefile itself.
- Never force-kill a process that writes buffered output: its tail is lost
  (`hooks.log` was cut at 16384 bytes). Flush per line, or stop it cleanly
  (`-stop <file>`) and force-kill only as a fallback.
- On "No space left on device", stop and report; check `df -h` before a retry.
  `sed -i` or a git write on a full disk can leave a half-written file.
