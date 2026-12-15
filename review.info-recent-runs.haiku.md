# Review: 35cde98 (PR-info-recent-runs) vs main, reviewer haiku

Verdict: FIX-FIRST

## Blockers

1. `internal/cli/info_task.go:29-36` - any schtasks failure that is an
   ExitError (access denied, bad name, other non-zero) is treated as
   "task not registered" and returns `not registered (run: away enable)`
   with ok=true. No fallback to `Scheduler.Status()`. A user with a
   registered task who gets access denied is told to run `away enable`.
   Fix: only exit code 1 with the "cannot find" message means not
   registered; other ExitErrors return ok=false so the caller falls back.

2. `internal/cli/info.go:176-178`, `internal/cli/info_test.go:125-132` -
   the production path (Config.Scheduler nil, so quickTaskState runs) has
   no test. TestInfoRunnerNotRegistered injects stubScheduler, so it never
   reaches quickTaskState. Only parseSchtasksState is unit-tested. The
   fallback order, the name loop (`away-tick-<user>` then `away-tick`) and
   the ok=false paths are untested. Fix: put the schtasks call behind a
   seam (a func var in the cli package) and test found / not found /
   error / unclear-output, with no real schtasks call in the test.

## Non-blockers

3. `internal/cli/info_task.go:24` - the name list checks `away-tick` but
   not the other names sched.go accepts. Confirm with sched.go taskName and
   the legacy-name handling; `Status()` may find a task that schtasks misses.

4. `internal/cli/info_task.go:45` - English-only status words. On a
   non-English Windows the status is localized, so parse returns ok=false
   and the slow PowerShell path runs. Correct, but the "~0.2 s" claim in
   away-spec.md holds only on English systems. Note this in the spec.

5. `internal/cli/info.go:159` - `const valueName = "exit"` leaves the
   value-name parameter gone; the header is always `exit`. Correct for
   this use, but the constant is local and hides the intent. Minor.

6. `away-spec.md` (info section) and `internal/cli/info.go` - bytes sits
   after vars. The spec says so, but CLAUDE.md says info tables use the
   same order as `away logs -l`, where bytes is after age. Decide and
   record it as a D-number, or move bytes.

7. `internal/cli/info_test.go` TestInfoBytes - good boundary cases
   (1024*1024-1, 1024*1024). No issue.

## Checked and OK

- parseSchtasksState: `/FO CSV /NH` output splits on `","`; the last field
  is the status; TrimSpace removes CRLF; the Trim strips the trailing quote.
  Matches the test rows.
- Help and spec consistency: help.go `info` line, usage.go commandHelp and
  away-spec.md all say three sections (runs per job, runner, recent runs).
- infoBytes: threshold is 1024*1024 bytes = 1024 KiB, matches the spec.
- printInfoRows and the header/right-alignment of bytes are covered by
  TestInfoPrintRowsWithLog.
