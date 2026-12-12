# W0 kill spike (Q1)

**Author:** DeepSeek V4.1 Flash Free (`opencode/deepseek-v4.1-flash-free`)

Throwaway proof for the blocking W0 question: a Windows Job Object with
`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` must reap a detached grandchild, both when
we call `TerminateJobObject` and when the process that owns the job handle dies.

## Shape

- `StartInJob` starts the real `make.exe` **suspended**, assigns it with
  `AssignProcessToJobObject`, then resumes it (`NtResumeProcess`). Assigning a
  suspended process closes the "make spawned a child before assignment" race.
- `spike.mk` runs the spike-built `spawner.exe`, which starts `sleeper.exe` with
  `DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP` and exits. The sleeper has no
  live parent and writes its own PID, so it cannot fake being killed.
- `cmd/supervisor` is the tick-process analogue: create job, run make, wait,
  linger, then exit without `TerminateJobObject` or `Close`.
- `AssignError` + `IsNestedJobError` classify an `AssignProcessToJobObject`
  refusal as a nested-job restriction only when `IsProcessInJob` already says
  the target is a job member; the error names the `taskkill /T /F /PID` fallback.
- `Identity` (PID + FILETIME creation time) gates the fallback. `Verify` checks
  both creation time and liveness, so a recycled or exited PID is refused.
- `KillVerifiedTree` is the logged fallback (`taskkill /T /F` after verification).

## Proof tests

```
go test ./internal/spike/kill -v -count=1
```

| Test | Proves |
|---|---|
| `TestTerminateJobObjectKillsDetachedTree` | make and spawner exit, detached sleeper is alive, `TerminateJobObject` kills it |
| `TestKillOnJobCloseAfterOwnerExit` | owner exits with the handle open; kernel closes it; detached sleeper dies |
| `TestIdentityVerification` | creation-time mismatch and liveness are refused; mismatched kill leaves the process alive |
| `TestTaskkillFallbackKillsDetachedTree` | verified `taskkill /T /F` kills the root and its detached child |
| `TestAssignErrorClassification` | nested-job detection/report text and `errors.Is(ERROR_ACCESS_DENIED)` |
| `TestNestedJobAssignmentReporting` | reports whether this host permits nested assignment |

## Host note

This Windows 11 host has the test process inside a job (terminal/CI style) and
still permits nested assignment, so the real refusal path was not reproducible
here. Detection is exercised with the classification test; the real nested
refusal must be observed on a host/Windows version that refuses it (W2).

## Deliberate non-goals

- No product code; W2 reimplements the proven mechanism.
- `KillVerifiedTree`'s verify and `taskkill` are not atomic. Verify narrows the
  PID-reuse window; the job object remains primary (D4/D22).
- Only stdlib: no `golang.org/x/sys` dependency was added (`go.mod` is PM-owned).
