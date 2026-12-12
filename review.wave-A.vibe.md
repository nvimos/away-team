# Wave A Code Review — fresh-context

Reviewed by: vibe (default model), 2026-12-12

Scope: PR-foundation branch, packages `internal/dur`, `internal/makefile`,
`internal/pathutil`, `internal/store` (with `internal/job` as the frozen
contract). Review only — no code was changed.

**Overall: READY**

---

## 1. Build / vet / test results

- `go vet ./...` — clean, exit 0, no findings.
- `go test ./...` — all packages pass (`dur`, `makefile`, `pathutil`, `store` ok; `job` has no test files).
- `go test -count=1 ./...` (uncached rerun) — all pass.

## 2. Test quality — behavior vs. restatement

No test was rejected as a restatement of the implementation. Every test
asserts observable behavior through real or injected seams, not internals:

| Test (file) | Verdict | Notes |
|---|---|---|
| `TestParseValid` / `TestParseInvalid` (dur/parse_test.go) | pass | Tables cover plain zero, signed zero, overflow (`999…y`, `9223372036854775807y`), `mo` vs `m`, whitespace, uppercase units. Weakness: invalid cases assert only `err != nil`, not error identity. |
| `TestParseMoVsM`, `TestStringAndRoundTrip`, `TestJSONRoundTrip`, `TestValidate` (dur) | pass | Round-trips both directions; JSON legacy forms (`{"Seconds":42}`, bare number, `null`) pinned. |
| `TestParseDump` (makefile_test.go) | pass | Origin classification incl. override source extraction; matchable-filter matrix (dot-names, internal, automatic, default excluded). |
| `TestDiscoverArgsAndExitCodes` (makefile) | pass | Asserts make args are exactly `["-pq"]` (never bare `-p`) on every case; exit 0/1 accepted, ≥2/spawn/garbage fall back; fallback never merged into the make path (`REGEXONLY` sentinel). |
| `TestDiscoverBothFail` (makefile) | pass | Both-paths-fail error path. |
| `TestCheckTargetByExitCodeOnly` (makefile) | pass | Adversarial: exit 0 with "missing" prose must return exists; exit 2 with "up to date" prose must return missing — proves exit-code-only classification. Bad targets (`""`, `-x`, `a b`) rejected. |
| `TestScanFiles` (makefile) | pass | Comment, recipe-line, include-non-follow, define, bare export; negative set included. |
| `TestNormalizeVars` / `TestNormalizeVarsTwins` (makefile) | pass | DRY stripped in all cases (incl. undefined DRY — never an error), unknown rejected with discovered list, twin ambiguity, duplicate spellings. |
| `TestDiscoverRealMakeDoesNotBuild` (makefile) | pass | Real-make integration (skipped if make absent): asserts `built.txt` was NOT created — directly proves the "never bare `-p`" contract at runtime; plus real exit-code target checks. |
| `TestNormalizeValid` / `TestNormalizeInvalid` (pathutil_test.go) | pass | 23 valid forms (MSYS, UNC, `\\?\`, cygdrive, mixed separators, trailing seps) each re-verified idempotent; 22 rejections incl. ADS colon, control chars, dot-server UNC. |
| `TestFoldReportWindows` (pathutil) | pass | Proves stored form keeps casing while Fold/EqualFold fold; Fold is separator-normalizing. |
| `TestSafeRel` (pathutil) | pass | Escape matrix incl. case-variant escapes (`C:\Base` vs `Base2`) and rooted/drive/UNC/colon rel forms. |
| `TestUTF16LenAndLongPathWarning` (pathutil) | pass | 259/260 boundary, astral double-count on both sides of the boundary, and Normalize accepts long paths (warning, never error). |
| `TestSaveLoadRoundTripAndBak` (store_test.go) | pass | schema_version in raw bytes, `max_run` marshals as `"20m"`, .bak equals main, no `.tmp-` leftovers in dir. |
| `TestCorruptQuarantineRestore` (store) | pass | Quarantine + restore + loud logging; second load is clean with no new quarantine (heal verified). |
| `TestCorruptNoBackupErrors` (store) | pass | Bad bytes preserved even when restore impossible. |
| `TestSchemaMismatchRefused` (store) | pass | Version 99 / missing / bare array all refused; file bytes untouched, no `.bad-*` created — proves quarantine is not applied to schema refusals. |
| `TestRenameRetryThenSuccess`, `TestRenameAlwaysFailsKeepsOriginal` (store) | pass | Retry counts, injected sleeps, and durations asserted; original file intact after 6 failed attempts; no temp leftovers. Slightly brittle (attempt count couples retries to the .bak write) but that is the documented behavior. |
| `TestAddIdempotentAndNormalization` (store) | pass | Re-add across dir spellings/cases keeps state, updates UI/MaxRun, DRY never stored. |
| `TestConcurrentAdds` (store) | pass | 16 goroutine Adds, no lost updates, no duplicate ids — real cross-lock contention. |
| `TestUpdateAndTx`, `TestCapRejectedKeepsNewest100`, `TestLegacyDurationFormsLoad`, `TestFindByIDOrPrefix`, `TestApplyState` (store) | pass | fn-error abort leaves store untouched; cap drops 5 oldest; legacy duration encodings load. |
| `TestComputeIDKnownAnswer` (store/id_test.go) | pass | Expected hash computed independently in the test, not copied from impl; spelling/order insensitivity and sensitivity checks. |
| `TestIDCollisionExtendsByTwo`, `TestIDSpaceExhausted`, `TestUniqueIDPure` (id_test) | pass | Fake hash forces collision: 6 → 8 chars; re-add of the extended identity returns the extended id; exhausted space errors. |
| `TestLockExclusionAndRelease`, `TestLockTimeoutBusy`, `TestLockNameValidation`, `TestTouchHeartbeat` (lock_test.go) | pass | Same-process second handle refused; double release no-op; ErrLockBusy; Touch persisted bytes asserted after release (Windows LockFileEx range constraint documented in-test). |
| `TestStaleReasonTable` (lock_test) | pass | Full stale-rule table incl. pid-reuse (creation mismatch) and pid-check-wins-over-heartbeat. |
| `TestReapStaleDeadPID`, `TestReapStaleNeverBreaksHeldLock`, `TestReapStaleLiveButFreeIsLockFree`, `TestReapStaleMissingAndHeartbeat` (lock_test) | pass | Held lock survives an injected "pid is dead"; free lock with live pid reaps as lock-free; metadata cleared; missing lock no-op. |

## 3. Contract-point verification

### dur.Parse — pass
- Plain integers: digits-only fast path rejects any nonzero value
  (`internal/dur/parse.go`, `isAllDigits` branch); only `0`/`00` parse to the
  zero Duration (unset). Confirmed by table tests (`"120"`, `"1"` invalid;
  `"0"`, `"00"`, `"0s"`, `"0m0s"` → 0).
- Negatives/any leading sign rejected (`-0` included); `+` also rejected.
- Overflow checked (multiply and accumulate) beyond int64 seconds.

### makefile discovery — pass
- Discovery invokes exactly `make -pq` (`r.Run(ctx, dir, makeExe, "-pq")`);
  the test asserts the argument vector equals `["-pq"]` on every case, and
  the real-make test proves nothing gets built. No bare `-p` anywhere.
- Missing-rule classification in `CheckTargetWithRunner` switches only on
  the exit code (0 → exists, 2 → missing, other → error). Stderr is quoted
  in errors only, never inspected for the decision; the test feeds
  contradicting stderr text to prove it.
- DRY stripped case-insensitively: `IsDryName` uses `strings.EqualFold`;
  `NormalizeVars` skips DRY in any case before matching, tested with
  `DRY`/`dry`/`Dry` and DRY-only input (empty, no error).
- Exit 0/1 accepted for `-pq` with a parseable dump; ≥2, spawn failure, or
  unparseable dump fall back to the regex scan, and the fallback result is
  never merged with the make result.

### store — pass
- Temp+rename with retry: `writeAtomic` writes a same-dir `.tmp-<pid>-<rand>`
  file with fsync, then `renameWithRetry` (5 retries, RetryDelay apart, via
  `MoveFileExW` with REPLACE_EXISTING|WRITE_THROUGH on Windows). Tests count
  attempts/sleeps and assert no `.tmp-` leftovers on success and failure.
- `schema_version` wrapper written on every save; wrong/missing version and
  bare arrays refused, never guessed, never quarantined.
- `jobs.json.bak` refreshed after every successful save (best effort,
  failure logged not fatal).
- Quarantine-and-restore: corrupt file → `jobs.json.bad-<ts>` (unique),
  restore from parsed `.bak` atomically, loud `store_quarantined` /
  `store_restored` events; no-backup path errors and preserves bad bytes.
- `jobs.lock` via LockFileEx (exclusive, fail-immediately) held only around
  load→mutate→save (`Save`, `WithLock`/`Update`/`Add`) and, exceptionally,
  around the quarantine in the lock-free `Load` path. Plain `Load` is
  lock-free as documented.
- Per-job locks (`job-<id>`, hex-validated) with the stale-PID rule:
  `StaleReason` (no-owner / pid-dead incl. creation-time mismatch /
  heartbeat-stale / no-heartbeat) and `ReapStale` which only ever clears a
  lock the OS proves free — a held lock is never reaped even when the
  injected liveness check claims the pid is dead.
- Ids: 6 hex chars of SHA-256 over folded dir + target + sorted vars,
  extended by 2 on collision (6 → 8 → 10…), persisted length varies;
  same identity re-add returns the existing id. Tests force both extension
  and exhaustion with an injected hash.

### pathutil — pass
- `Normalize` preserves component casing (only the drive letter is
  upper-cased); `Fold` lowercases and normalizes separators and is used
  only for comparisons and job ids (`foldDir` in `internal/store/id.go`).
  Test asserts stored casing survives (`c:\Foo\BAR` → `C:\Foo\BAR`).
- Long paths: `LongPathWarning` warns above 259 UTF-16 units (≥260),
  never errors; `Normalize` accepts a 260-unit path. Astral characters
  counted as 2 units on both sides of the boundary.

## 4. Temp-dir cleanup — pass

Before the uncached test run, %TEMP% (Git Bash `/tmp`) contained three
pre-existing entries: `nvimos-ops`, `nvimos-ops6f5249dc`,
`nvimos-opsc138e200` (not created by this run; mtimes predate the test run).
After `go test -count=1 ./...`: same three entries, mtimes unchanged, and no
new `nvimos_*` or `away_*` folders or files appeared. All test temp state
goes through `t.TempDir()`, which Go removes automatically. The store tests
additionally assert no `.tmp-` files remain inside their own temp dirs.

## 5. Minor observations (non-blocking)

1. `internal/job` has no tests. It is the frozen contract file, and its
   logic is exercised via the other packages, but `State.Terminal` and the
   state vocabulary are currently untested in isolation. Fine for wave A.
2. `dur` invalid-case tests assert `err != nil` only; a message-substring
   check would catch regressions that turn one rejection into another.
3. `internal/store/lock.go` `Release` carries a vestigial `name` variable
   (`_ = name`) — dead code, no behavior impact.
4. `TestRenameRetryThenSuccess` pins the total attempt count (4) to the
   current main+`.bak` write pattern; a deliberate change to backup policy
   will need this updated. Documented behavior, so acceptable.
5. `TryAcquireJobLock` and `Store.PID` metadata paths are lightly exercised
   (only via `acquireLock`); no dedicated test, but the metadata is
   documented advisory-only.

## Verdict summary

| Area | Verdict |
|---|---|
| Build / vet / tests | pass |
| Test quality (dur) | pass |
| Test quality (makefile) | pass |
| Test quality (pathutil) | pass |
| Test quality (store) | pass |
| Contract: dur.Parse | pass |
| Contract: makefile discovery | pass |
| Contract: store persistence/locking/ids | pass |
| Contract: pathutil folding / long-path warning | pass |
| Temp-dir cleanup | pass |

**Overall: READY**
