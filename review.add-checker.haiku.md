# Review: add-checker (TASK-355), branch PR-add-checker @ 267cdea

Reviewer: haiku. Read-only; no code edited.

## Verdict

MERGE

## Blockers

None.

## Non-blockers

- internal/store/store.go:615: a re-add without `--checker` clears the stored
  checker (`cur[i].Checker = j.Checker`). Same rule as UI and MaxRun. Decide
  and state it in away-spec.md §3.
- internal/cli/add.go:378-383: with `--checker X X`, the warning reads
  `"X" nor its checker "X"`. Print a single name when checker == target.
- internal/makefile/makefile.go:514: admission runs `make -n <target>`.
  `+`-prefixed recipe lines still execute under `-n`, so add can run real
  commands. Pre-existing `-n` trade-off; document it.
- internal/tick/checker.go:25-56: no `interrupted` check between the main
  run and the checker run.
- Observed (not checked against main): in one `tick-all`, job c6 (no status
  line) ran twice (away.log 21:19:06.446 and 21:19:07.051). Confirm this is
  the existing unknown-result re-tick and not new behaviour.

## Verify (user-level, temp LOCALAPPDATA, no scheduled task)

- Build `go build ./cmd/away` into temp bin dir: PASS (BUILD_OK).
- `go vet ./...`: PASS (no output).
- `go test` tick, makefile, store: PASS (cached ok).
- `go test ./internal/cli -run 'Checker|StatusLine|AddNo|AddStores|ParseAdd'`:
  PASS (4 cli tests, 0.74s).
- `away add --checker chk work`: PASS, no warning, `accepted ... (work)`.
- `away add --checker chk2 work2`: PASS, warning printed to stderr:
  `warning: no status line found: neither "work2" nor its checker "chk2"
  shows "remaining work = yes|no"; the job will stay scheduled without one`
- `away tick-all` with AWAY_FAKE_IDLE=1: PASS.
  - job 1e: state done, `remaining: 0`, run log has `--- checker ---` then
    `remaining work = no [count=0]`.
  - job c6: state active (scheduled), `no-status-line id=c6
    targets=work2,chk2` in away.log, run log has `--- checker ---`
    then `nothing here`.
- `away list -v`: PASS. `checker: chk` (1e) and `checker: chk2` (c6) shown.
- `away list --json`: PASS. `"checker": "chk"` and `"checker": "chk2"`.
- Cleanup: temp dir /tmp/tmp.XPm6dPsEx5 (proj, bin, LOCALAPPDATA) removed.
  No scheduled task created.
