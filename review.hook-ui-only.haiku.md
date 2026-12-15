# Review: PR-hook-ui-only (commit fc84623, TASK-353)

Reviewer: haiku (read-only). Diff: `git diff main...PR-hook-ui-only`.

## Verdict

FIX-FIRST

## Blockers

1. Unbounded wait on an unchecked post (hang risk).
   - `internal/idle/hook_windows.go:107-110`: the stop func calls
     `PostThreadMessageW(tid, WM_QUIT)` and ignores its return value, then
     blocks on `<-s.exited`.
   - `PostThreadMessageW` fails when the target thread has no message queue.
     The tid is sent at `hook_windows.go:163`, right after
     `SetWindowsHookExW`, before the thread's first `GetMessageW`
     (`hook_windows.go:183`). Nothing guarantees the queue exists yet.
   - If the post fails, the hook thread never exits, and `tick.go:664` hangs
     the whole tick-all run.
   - Fix: check the return value. On failure, retry or force the queue first
     (one `PeekMessageW` before sending the tid). Do not wait without a bound.

## Non-blockers

2. Test gaps (`internal/tick/hook_lifetime_test.go`).
   - No test proves that `AWAY_FAKE_IDLE=1` never installs a hook. That rule
     lives only in `internal/cli/tickall.go:133-136`.
   - No test covers the install-failure path (tid 0, `hook_windows.go:148-152`).
   - No test covers the second-session branch (`hook_windows.go:94-96`).
   - No test covers the timeout path. It is structurally safe: `tick.go:664`
     runs unconditionally after `run`.
3. Activity tracker reset for UI runs.
   - `tick.go:655`: `tracker = idle.NewTracker(hookSrc)` drops the loop
     tracker's activity-run grace state for that run. Confirm this is intended.
4. Dead state.
   - `hookThreadStarted` (`hook_windows.go:83`, `:145`) is written and never
     read. Remove it.
5. Spec wording.
   - `away-spec.md` §7.3 "v1.1 (implemented)" still starts with "The hook idle
     source (for `--ui` runs only, see above)". It reads correctly now, but the
     "v1 vs v1.1" heading now means "v1.1 = UI-run hooks". Consider a one-line
     rename.
6. Help width.
   - `internal/cli/help.go` lines 105, 135, 139, 140, 282 exceed 88 columns.
     Check whether any of them is a line changed by this commit. The changed
     `--ui` lines (help.go:69, :81-82) are under 88.
7. Stale doc in `away-tasks.md:385` still reads `SourceMode=hook_input`. The
   value is now `last_input_info`. Historical note, so low priority.

## Checked, no issue found

- Hook thread owns install and unhook: `runHookThread` installs at
  `hook_windows.go:138-139` and unhooks after the loop at `:199-209`.
- Stop is idempotent via `sync.Once`. It waits on `exited`. Install failure
  closes `exited` and sends tid 0 (defer order is correct).
- `runOne` stops the hook on every path: explicit `tick.go:664` plus the
  deferred `stopHook` (`tick.go:648`).
- Non-UI runs never call `StartHook` (`tick.go:649` gates on `j.UI`). Test
  `TestHookNotStartedForNonUIRun` covers this.
- Non-Windows stub returns a no-op stop (`idle_stub.go:14-15`).
- `GOOS=windows go vet ./internal/idle/ ./internal/tick/ ./internal/cli/`
  printed no output (no errors).
