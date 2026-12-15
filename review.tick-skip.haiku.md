# Review: PR-tick-skip (haiku)

Diff: `PR-merge-3...PR-tick-skip` (commits 9ebfc17 tick, 1c7745d makefile).
Reviewer: haiku. Read-only.

## Verdict

MERGE. No blockers. Two non-blockers, one of them a behaviour regression
to fix in a follow-up.

## Blockers

None.

## Non-blockers

1. Status-line check misses a phrase held in a Makefile variable.
   - `internal/makefile/makefile.go:594`: `ShowsStatusLine` searches the
     raw recipe text of the `make -p` database.
   - Verified: `make -pqRr` prints `@echo $(MSG)` unexpanded, while the old
     `make -n` expanded it.
   - Effect: add prints `no status line found` for a recipe such as
     `@echo $(MSG)` where `MSG := remaining work = no`. The job is still
     added (warning only, `internal/cli/add.go:390`), but the warning is
     false.
   - Fix: expand variables, or document the limit and add a test.
2. Comment does not match the code for the UI-lock order.
   - `internal/tick/tick.go:446-448` says the served kind "starts with the
     lowest id".
   - Code at `tick.go:449-451`: the served kind is `pick[0].UI` unless it
     equals `lastUI`. `lastUI` starts `false` (`tick.go:387`), so a
     non-UI lowest id makes UI run first.
   - Observed: cycle 1 ran `66` (UI) while `1h` (lowest, non-UI) was
     skipped. Fairness still holds; the comment is wrong.
3. Gate-stop with progress keeps the Run going one more cycle.
   - `tick.go:485`: `stopped && !cycleProgress` returns; `stopped` with
     progress loops again. The next cycle re-hits the closed gate and exits.
   - Not a loop: the gate-stopped job is marked `tried` (`tick.go:478`).
   - Note only.

## Checks

### A. Review

- tick, no starvation across Runs: PASS. `tried` and `lastUI` are per Run
  (`tick.go:386-387`). Each Run serves both kinds in turn, verified in
  Verify B.
- tick, no infinite loop: PASS. Each no-progress cycle adds the jobs it ran
  to `tried` (`tick.go:478`). The loop exits when `without(pickable(...),
  tried)` is empty (`tick.go:496`).
- tick, gate stops end the Run: PASS with note 3.
- tick, crash markers intact: PASS. No change to the lock or marker code in
  the diff.
- tick, UI lock never empties `pick`: PASS. `len(uiOnly) < len(pick)` guards
  the filter, so the kept kind is always non-empty.
- makefile, add-time and bare-`away` paths: PASS. `git grep` finds no
  `-pn`, `-n` or `CheckTargetsWithRunner` left in non-test Go code. Only
  comments mention them (`add.go:2`, `add.go:280`). `CheckTarget` and
  `ShowsStatusLine` both go through `readRules` (`makefile.go:479`).
- makefile, parse robustness:
  - `# Not a target:` prerequisite-only names are excluded. Verified:
    `dep:` after the marker is not a rule.
  - Double-colon `name::` parses as `name`. Pattern rules are in the
    Implicit Rules section, not `# Files`, so they are not matched.
  - Included makefiles: rules from them appear in `# Files`; not tested.
  - Target names with `=` or spaces are dropped (`makefile.go:530`).
- makefile, `make -pqRr <probe>` runs no recipe: PASS. Verified with a
  Makefile whose recipe is `+echo x > marker`: no marker after `add`.

### B. Verify as a user

Build: `go build -o <scratch>/bin/away.exe ./cmd/away` in
`C:/Users/jazzo/ws/nvimos-away-team.ws/tick-skip`: exit 0.
Env: `LOCALAPPDATA=<scratch>/lad`, `AWAY_FAKE_IDLE=1`. No task scheduled.

- `away add quick`: PASS. `accepted ... (quick)`, exit 0. Status line found.
- `away add --ui uiquick`: PASS. Exit 0. Warning `no status line found`
  (expected: the recipe prints nothing).
- `away add danger`: PASS. Exit 0. No `marker` file after add.
- `away tick-all`: PASS. `tick complete`, exit 0.
  - Log: `job_skipped id=1h reason=ui-lock: other kind runs this cycle` and
    `job_skipped id=67 reason=ui-lock: other kind runs this cycle`.
  - `uiquick` (id 66): one `run_start`, one `run_end exit=0
    remaining=unknown`. It ran once.
  - `quick` (id 67): `run_end exit=0 remaining=no`, then
    `state_changed ... to=done`.
  - Both gate sets fired: `gate_idle` and `gate_power` for 66, 1h and 67.
  - `marker` exists after tick-all. This is a real run of `danger` in
    tick-all (`run_start id=1h target=danger`), not add-time. Expected.
- Temp dirs: `<scratch>/vt` removed after the run (verified absent).

## Files

- Review: `C:/Users/jazzo/ws/nvimos-away-team/review.tick-skip.haiku.md`
- Worktree (not edited): `C:/Users/jazzo/ws/nvimos-away-team.ws/tick-skip`
- Test scratch: `C:/Users/jazzo/AppData/Local/Temp/claude/s/657319473157/scratchpad/vt`
