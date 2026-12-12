# Away Team — Agent Swarm Board

Claims, lanes and handoffs only. Decisions live in `progress.md` (the ledger), agent
availability and track record in `roster.md`, the binding brief in `initial-prompt.md`,
the binding spec in `away-spec.md`. Where this board disagrees with any of those, they win.

**Status:** planning frozen — spec v2 synced, brief v3, all owner decisions recorded.
Waiting on the owner's final go for W0 + wave A.

**Source-of-truth order:** `away-spec.md` → `initial-prompt.md` → `progress.md` (ledger) →
`roster.md` → this board → review files (advice).

---

## 1. Claims

One lane per stream, one worktree per lane (`../nvimos-away-team-<stream>`), branch
`PR-<stream>` from local `main`. No two lanes claim the same path. Builders edit only their
paths; tests for another lane's package go in the builder's own `_test.go` or via the PM.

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
- 2026-12-12 PM — the owner's standing rule: every task is delegated (opencode when local
  spawning is unavailable), max 4 concurrent, every spawn logged with date and PID, files
  carry their author. See `roster.md` for the track record and the 24 h free-quota retry rule.

## 4. Delegation log

Moved to `progress.md` §4 (single ledger). This section intentionally left empty.
