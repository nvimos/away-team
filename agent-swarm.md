# Away Team — Agent Swarm Board

Claims, lanes and handoffs only. Decisions live in `progress.md` (the ledger), agent
availability and track record in `roster.md`, the binding brief in `initial-prompt.md`,
the binding spec in `away-spec.md`. Where this board disagrees with any of those, they win.

**Status (2026-12-14):** active lanes are listed in §5 below. A lane merges only when its
owned paths are free of uncommitted work in `main` — see the handoff protocol in §3.

**Source-of-truth order:** `away-spec.md` → `initial-prompt.md` → `progress.md` (ledger) →
`roster.md` → this board → review files (advice).

---

## 1. Claims

One lane per stream, one worktree per lane. Since 2026-12-14 worktrees live under
`../nvimos-away-team.ws/<stream>` (sibling folder with `.ws` suffix); older worktrees
stay in place. Branch `PR-<stream>` from local `main`. No two lanes claim the same path.
Builders edit only their paths; tests for another lane's package go in the builder's own
`_test.go` or via the PM.

| Lane | Branch | Owned paths | State |
|---|---|---|---|
| W0 spike | `PR-spike` | `internal/spike/` (throwaway) | waiting on go |
| A foundation | `PR-foundation` | `internal/pathutil`, `internal/makefile`, `internal/store`, `internal/dur` | waiting on go |
| B execution | `PR-exec` | `internal/proc`, `internal/probe`, `internal/runner` | waiting on go |
| C cli | `PR-cli` | `cmd/away`, `internal/cli`, `README.md` (Makefile-author contract) | waiting on go |
| D sched | `PR-sched` | `internal/sched`, `internal/tick`, `internal/log` | waiting on go |
| E io | `PR-io` | `internal/power`, `internal/input`, `internal/scheduler` (platform adapters) | waiting on go, gated on W0 |
| shared | — | `internal/job` (frozen interfaces), `go.mod`, `progress.md`, `roster.md`, this board | PM only |

Stage 1: the PM freezes `internal/job` plus the cross-stream interfaces (`Store`, `Runner`,
`PowerChecker`, `Scheduler`, `InputWatcher`, `Logger`) before any lane spawns. `internal/log`
and `internal/dur` are frozen with it (D17) because every lane needs them.

## 2. Merge order

`PR-foundation` → `PR-exec` → `PR-cli` → `PR-sched` → `PR-io`, one at a time into `main`,
PM only. Tag `pre-join-<lane>` before any rebase. A merged tip must build and pass
`go vet ./... && go test ./...`.

## 3. Handoff notes

- 2026-12-12 PM — spec v2 synced to brief v3 (cap-loop limit, crash recovery, corrupt-store
  recovery, `Finished` timestamp, HIBERNATEIDLE/255 battery, RDP caveat, hook watchdog,
  portability D30, D29 PowerShell scheduling). Owner decisions D1, D2, D8, D11, D29, D30
  recorded in the ledger.
- 2026-12-12 PM - the owner's standing rule: every task is delegated (opencode when local
  spawning is unavailable), max 4 concurrent, every spawn logged with date and PID, files
  carry their author. See `roster.md` for the track record and the 24 h free-quota retry rule.

### Working rules (2026-12-14, after the shared-tree incident)

- Edits go in a lane worktree under `../nvimos-away-team.ws/<lane>`, not the
  `main` checkout. If a lane must touch `main`, it writes its §5 row first
  (lane, branch, owned paths) and updates it when the paths are released.
- `git stash` is shared, dangerous state: never stash or pop another session's
  WIP; verify on a clean worktree instead. A stash is only created with the
  session and date in its message and a `progress.md` §4 row in the same turn.
- Stage explicit paths only (`git add <file>...`); never `git add -A` in a
  shared tree, so ledger/roster edits are not swept into another lane's commit.
- One writer per shared doc at a time (`progress.md`, `roster.md`,
  `agent-swarm.md`, `away-spec.md`, `away-tasks.md`); the PM is the default
  writer, other sessions queue their edit in a §3 handoff line.
- Before dropping a stash, confirm every file in it is already in `HEAD` or
  the working tree (`git diff stash@{i} HEAD -- <paths>`) or is useless; then
  record the drop in `progress.md` §4.
- `make install` only from a clean tree after `go vet ./...` + `go test ./...`
  green (a dirty tree makes the `-g<hash>` version a lie).
- Broken/split in-flight state is written to `doc-wip/fix-seshion.<agent>-<ymd>-<hhmm>.md`
  (template `doc-wip/fix-seshion.template.md`) before any destructive git action.

### Merge handoff protocol (PM, 2026-12-14)

- One file per coordination event: a lane writes its state here when it becomes
  merge-ready or when it releases a path; the PM reads this file, not a person,
  before merging. Lanes are computed from owned paths; overlapping claims are
  refused, never resolved by overwriting working-tree files.
- A merge-ready lane records: branch + HEAD, review verdict, verifier verdict,
  and the exact owned paths that must be clean in `main`.
- The owner of uncommitted work in an overlapping path writes one dated line
  here when it is committed or released: `<date> <lane> — WIP in <paths>
  committed as <hash> / released; <lane> may merge`. The PM re-checks this file
  and merges only then. No question to the OP is needed for this handoff.

## 4. Delegation log

Moved to `progress.md` §4 (single ledger). This section intentionally left empty.

## 5. Active lanes (2026-12-14)

| Lane | Branch / HEAD | State | Owned paths that must be clean in main |
|---|---|---|---|
| TASK-317 terminate | merged as `af910f2` (from `10f278f`) | **merged** by another session; review deepseek-v4-pro VERDICT merge, verifier glm-5.4 PASS 5/5, both minors fixed; `go vet ./...` + `go test ./...` green on main. Install + ledger + task ticks are PM follow-ups. | `internal/cli/*`, `internal/tick/tick.go`, `internal/runlogs/*`, `internal/runner/*`, `internal/terminate/*`, `Makefile` |
| config-toml (main WIP) | `d0295ae` | **committed** 2026-12-14 by the owner-config session: TOML config + idle_only/hang_around/task.restart_every_minutes. `go vet ./...` + `go test ./...` green on main. Paths released. | `go.mod`, `go.sum`, `away-spec.md`, `internal/config/*`, `internal/cli/{config,config_test,help,sched,tickall,usage}.go`, `internal/sched/*`, `internal/tick/{tick,hang_test}.go` (all clean in main) |
| resumable-agent parameters | merged into main (was `PR-resume-params` at `5082db2`) | **merged** — review `subq-savant-1.4-free` VERDICT merge (9 minors deferred); verifier `hy4-flash` PASS 4/4 (muse-ember failed upstream). Tests/vet paused by Project Director; `make install` held | paths clean in main; worktree/branch removed |
| PR-resume-minors (9 review minors) | merged into main as `754880f` (was `6fb746a`) | **merged** — all 9 minors fixed; go build ok, gofmt clean, no tests/vet per Director pause; worktree/branch removed | paths clean in main |
| PR-config-help (TASK-336) | merged into main as `c2fdc9a` (was `034fc6f`) | **merged** — `away config --list/-l`, config help + main `-hhh` layout per `help-layout.md`; presence tests; build ok, no tests/vet per pause; worktree/branch removed | paths clean in main |
| PR-probe-runner (TASK-337) | merged into main as `a53a50a` (was `29e7a10`) | **merged** — `make test-interactive` + `tool/probe/interactive/run.ps1`; CHECKLISTS updated; build ok, no tests/vet per pause; live run done 2026-12-15 (`make research-probe real=1`, Q3-Q5 pass; layout calibration, input box, 15 s AHK timeout added on main); worktree/branch removed | paths clean in main |
| PR-hook-tracking (TASK-338) | merged into main as `6d8c3de` (was `695c841`) | **merged** — v1.1 hook input source, injected filter, 300 ms watchdog, fallback, tickall logger, spec; build ok, no tests/vet per pause; live checks pending Project Director; worktree/branch removed | paths clean in main |
| PR-hidden-tick (TASK-339) | merged into main as `6b832dc` (was `1b79e02`) | **merged** — hidden wscript/VBS wrapper, Shell.Run SW_HIDE, status unwrap, spec §8, tests added; build + test compile ok, tests/vet not run per pause; PD must re-register via `away enable`; worktree/branch removed | paths clean in main |
| PR-hidden-tick-go (TASK-341) | merged into main as `04c0fc8` (was `234a898`) | **merged** — GUI Go launcher, CreateProcess CREATE_NO_WINDOW/SW_HIDE, no VBS; enable verifies launcher; spec §8, Makefile, tests; build/gofmt/gopls ok, tests/vet paused; PD runs install+enable; worktree/branch removed | paths clean in main |
| PR-one-gui-bin-tick (TASK-342) | merged into main as `94d6035` (was `c6151ae`) | **merged** — one GUI-subsystem away.exe, console attach/std handling, runner hides child windows, scheduled action direct away.exe, launcher removed, legacy status, spec §3/§8, extensive tests/probes; merge conflicts .gitignore + sched_test resolved, slow parse test updated; worktree/branch removed; PD runs install+enable | paths clean in main |
| PR-bare-targets-fix (TASK-340) | merged into main as `97874b8` (was `63c7884`) | **merged** — harden ruleTargets, includes walker, TargetKnobs fixes, bare listing uses CheckTarget, spec §152, tests; build ok, no tests/vet per pause; worktree/branch removed | paths clean in main |
| PR-logs-list-ids (TASK-345) | merged into main as `a25f619` (was `3c1a240`) | **merged** — log lines with id/timestamp/bytes/dir-basename/target, matching colours, logs root on stderr; `-v` all logs oldest->newest, `-r` reverse; spec/help/completion/tests; installed `v1.0.0-dev-ga25f619`; worktree/branch removed | paths clean in main |
| PR-runs, PR-list-table, PR-info, PR-cmd-help, PR-run-dot, PR-run-meta, PR-runs-align, PR-runs-layout (2026-12-15) | merged `d4c55ac` .. `e601ce5` | **merged** — away runs/info, list -t, `.` selectors, run tables; build only, no tests/vet/review per PD; installed `v1.0.0-dev-ge601ce5`; branches removed (runs-layout folder still busy) | paths clean in main |
| PR-ps (TASK-395), PR-resolved-folders (TASK-380), PR-run-usage (TASK-386) (2026-12-22) | joined in `PR-release26-away` | **merged** — `away ps [-k]`, one identity per real folder, agent token use per run and job; reviewed through OpenCode, `go vet` and `go test ./...` green on the joined branch; not installed | paths clean in main |

`PR-blow-review` (worktree `../nvimos-away-team.ws/blow-review`) is in progress in
another session (Project Director, 2026-12-15); that session owns its rebase and merge.
As of main `383bf00` it is 7 commits behind main, and a trial merge is clean.

Worktrees `PR-help-minors`, `PR-resume-331`, `PR-toolpaths` are retained; their states are
not claimed here — see `progress.md` §4 before touching them.

- 2026-12-14 PM — earlier note "PR-terminate blocked by WIP" is **superseded**: the lane
  was merged as `af910f2` (second parent `10f278f`) by another session; main re-verified
  green. The uncommitted WIP above still exists but is no longer in a merge conflict.
  Install is deliberately deferred until that WIP is committed — installing a binary
  built from uncommitted work is not allowed. PM follow-ups: ledger row, task box,
  then `make install` once main's tree is clean.
- 2026-12-14 config-toml — WIP in `go.mod`, `go.sum`, `away-spec.md`,
  `internal/config/*`, `internal/cli/{config,config_test,help,sched,tickall,usage}.go`,
  `internal/sched/*`, `internal/tick/{tick,hang_test}.go` committed as `d0295ae` /
  released; `go vet ./...` + `go test ./...` green. `roster.md` still carries another
  session's uncommitted diff (Expensive models list + Beam Contributor cross-ref row) —
  not mine, left untouched. PM may install once those files are clean; config-toml
  lane is done.
