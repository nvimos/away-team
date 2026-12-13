# Cross-model review: D44 run command + D45–D51 session commits

Reviewer: Muse Ember 1.1 Free (OpenCode). Scope: `5db6827 d1339e6` (D44) and
`af7f62b 230659a 7703047 137e03a 126f6c5 022d5d3 d3d28de 4628112 c411415 4153b8a`
(D45–D51). Topics: make/gmake literal-prefix stripping, bare listing
implied-dir + per-target vars, per-command `--help`, list colon alignment,
per-project run locks (`internal/runlock`), background-by-default `away run`
with `AWAY_RUN_CHILD` re-exec, pid sidecar lock files.

Method: read the listed diffs in full, then checked each behaviour against the
current tree (HEAD). HEAD contains three later fixes that close defects
introduced inside the scoped range; findings that are already fixed at HEAD
are marked **closed** and do not affect the verdict: `64a876d` (removes the
7703047 bare-listing early return), `249bb90` (detach `DETACHED_PROCESS` →
`CREATE_NO_WINDOW`), `07ca9f6` (spec §3 updated for background run),
`156f1ca` (test pins `AWAY_RUN_CHILD` empty). All other evidence is `file:line`
at HEAD. Verified by execution: `go test ./internal/cli/ ./internal/makefile/
./internal/tick/` passes; bare-listing `vars` behaviour and per-command-help
forms were reproduced with a freshly built binary (`list -vh`, `list -- --help`,
fixtures with included `.mk` targets and `${VAR}` refs).

What is sound (no action): the make/gmake strip sits before routing and only
touches `Args[0]` (`internal/cli/cli.go:118-123`), so `away add make foo`
keeps `make` positional as specified; dropping the implied dir in bare
one-liners now matches `add`, which always uses cwd as the job folder
(`internal/cli/add.go:232-242`); manual run (folder lock only) vs supervisor
(tick lock → folder lock) introduces no lock-order inversion
(`internal/cli/run.go:100-111`, `internal/tick/tick.go:447-455`); busy
refusals liveness-check the sidecar pid instead of trusting a stale file
(`internal/cli/tickall.go:183-190`).

## Findings

### blocker

- **B1 [blocker] Background `away run` reports success for jobs that will
  never start.** The parent loads the job (`internal/cli/run.go:48`) but the
  background branch never checks its state before spawning
  (`internal/cli/run.go:59-95`). The active/blocked gate exists only inside
  the child via `pickable` (`internal/tick/tick.go:699-708`,
  `internal/tick/one.go:25-36`), whose refusal text goes to a discarded
  stderr (the detached child's stdio is unset, `internal/cli/run.go:81-84`).
  So `away run <done-id>` prints `started in background (pid N)` and exits 0
  while nothing runs — the foreground path correctly prints `not started`
  (`internal/cli/run.go:121-123`). Fix: check `j.State` is active/blocked in
  the parent before the probe/spawn (the job is already loaded), and have
  the child log its refusals to `away.log` instead of only to discarded
  stderr. (`away-spec.md:121-122` redefining exit 0 as "child spawned" does
  not cure the false "started" message.)

### should

- **S1 [should] Probe-then-release race silently loses background runs.**
  The parent acquires/releases the folder lock as a probe
  (`internal/cli/run.go:60-71`), then the child re-acquires with a 100 ms
  timeout (`internal/cli/run.go:100-111`). Two concurrent background runs
  can both pass the probe and both print "started"; one child then fails
  invisibly. The spec acknowledges the window (`away-spec.md:119`) but the
  lost run is still silent. Fix options: child retries briefly instead of
  100 ms, or parent creates an atomic single-flight marker the child owns.
- **S2 [should] Supervisor swallows every folder-lock error as "busy".**
  `internal/tick/tick.go:447-453` treats any `AcquireLock` error — I/O
  failure, not just `ErrLockBusy` — as `run_busy` and returns `(false,false,nil)`,
  so a persistent store error loops forever mislabelled "another run in this
  folder is active". Fix: only `ErrLockBusy` skips; other errors return as
  fatal (the caller already handles that, `internal/tick/tick.go:334-338`).
- **S3 [should] Pid sidecar removal races the next holder.** `Release`
  unlocks and closes *before* removing the sidecar
  (`internal/store/lock.go:80-85`), but the next acquirer writes its own
  sidecar as soon as the OS lock frees (`internal/store/lock.go:202-203`) —
  the old holder can then delete the new holder's pid file, and `holderPID`
  reports "unknown". Fix: remove the sidecar *before* `unlockPlat` (safe:
  the next holder cannot write until the lock is released). Related:
  `ReapStale` clears lock metadata but never the `.pid` sidecar
  (`internal/store/lock.go:298-305`).
- **S4 [should] Per-target vars scan misses included files and
  dependencies.** `TargetKnobs` reads only `Makefile`
  (`internal/makefile/makefile.go:764`) while `CompatibleTargets` follows
  `include` directives (`internal/makefile/makefile.go:630-641`), and
  dependencies are explicitly not followed
  (`internal/makefile/makefile.go:761-762`). Reproduced: a target defined
  in `extra.mk` whose recipe uses a `?=` knob, and a target that only
  reaches the knob through a prerequisite, both print `vars: -`. Similarly
  `FileVars` never reads included files (`internal/makefile/makefile.go:726-731`),
  so a `?=` defined in an included `.mk` is invisible even when referenced.
  This contradicts the spec's unqualified "knobs that target actually
  references" (`away-spec.md:125`). Fix: scan the same file set as
  `CompatibleTargets`, or qualify the spec.
- **S5 [should] `TargetKnobs` inserts an empty name for `${VAR}` refs.**
  `internal/makefile/makefile.go:771-779`: for a `${N}` match group 1 is
  `""`, and `seen[m[1]] = seen[m[1]] || … || m[2] != ""` sets `seen[""]=true`,
  so the returned slice contains `""`. The bare listing masks it via the
  knobs-map lookup (`internal/cli/bare.go:63-66`), but the exported API is
  wrong and fragile. The reference regex also rejects hyphenated names
  (`\w+`, `internal/makefile/makefile.go:756`) that `FileVars` accepts
  (`internal/makefile/makefile.go:717`). Fix the `add` closure; add a unit
  test with `${N}`.
- **S6 [should] Per-command `--help` raw scan mishandles `--` and bundles.**
  The scan matches exact `-h`/`--help` tokens anywhere in `rest`
  (`internal/cli/cli.go:162-171`), ignoring the `--` terminator (spec:
  `--` ends option parsing). Reproduced: `away list -- --help` prints
  "no more help" instead of treating `--help` as a positional; `away list -vh`
  prints the *full* main help (via `internal/cli/parse.go:42-44` →
  `internal/cli/list.go:75-77`) while `away list --help` prints "no more
  help"; `away remove -vh` errors on unknown `-v` before help. Fix: handle
  help centrally after real parsing (keyed by command), and remove the
  per-command `printHelp` branches.
- **S7 [should] Help text still does not document `away run --wait` /
  background mode.** `internal/cli/usage.go:40` still says only
  `away run <id>  run a job now (no idle or battery gate)` (at HEAD; `--wait`
  is discoverable only from the usage error at `internal/cli/run.go:35`, and
  `away run --help` answers "no more help"). The spec was likewise stale at
  `4628112`/`4153b8a` and fixed later by `07ca9f6`, against the repo's own
  same-commit rule added in `d1339e6`. Fix the usage line (and consider a
  `commandHelp["run"]` entry).
- **S8 [should] `AWAY_RUN_CHILD` is an ambient env switch that silently
  flips the default.** Any non-empty value (including `0`/`false`) forces
  foreground (`internal/cli/run.go:59`). The spawned child already passes
  `--wait` (`internal/cli/run.go:81`), so the env marker is redundant for
  the re-exec itself; a leaked/exported value, or a recipe running inside a
  background child, silently changes semantics (the test suite already hit
  this leak once, fixed by `156f1ca`; `internal/cli/run_test.go:34,52`).
  Fix: drop the env check and rely on `--wait`, or parse recognised boolean
  values.
- **S9 [should] `HoldsFolderLock` is a trust-me boolean.** `RunOne`
  unconditionally sets it (`internal/tick/one.go:15`), so any future caller
  that forgets to hold the folder lock silently loses same-folder exclusion;
  the doc comment also still says "the caller holds the tick lock"
  (`internal/tick/one.go:11`), stale since `4628112`. Fix: pass the acquired
  lock (or a token) explicitly, and update the comment.
- **S10 [should] No tests for `runlock` or the real re-exec path.**
  `internal/runlock/` has no test file (name derivation is untested,
  including the aliasing in N3), and `TestRunBackgroundsByDefault` stubs
  `BackgroundRun` (`internal/cli/run_test.go:68-71`), so `exec`/`detach`/
  child-lock-acquisition are never exercised end to end; `TestRunByID`
  depends on the env hack instead of `--wait` (`internal/cli/run_test.go:34`).
  Fix: a slow-tag e2e that spawns the real binary and asserts the job ran.

### nice

- **N1 [nice] `FileVars` scan artefacts.** Only the `define` line itself is
  skipped, so assignment-looking body lines inside a `define…endef` block
  become false knobs (`internal/makefile/makefile.go:740-742`); `#` inside a
  value truncates it (`internal/makefile/makefile.go:737-739`); value
  truncation is bytewise (`val[:20]`, `internal/cli/bare.go:68-70`), which
  can split a UTF-8 sequence. Display-only.
- **N2 [nice] `TargetKnobs` re-reads the Makefile per target and hardcodes
  `Makefile`.** The bare loop calls it once per target
  (`internal/cli/bare.go:62`), each call re-reading the whole file
  (`internal/makefile/makefile.go:764`) — quadratic on big Makefiles. The
  hardcoded name (`internal/makefile/makefile.go:764` vs the precedence list
  at `internal/makefile/makefile.go:377`) works on Windows only by
  case-insensitive filesystem accident; on a case-sensitive filesystem a
  lowercase `makefile` project gets `vars: -` for every target.
- **N3 [nice] `runlock.Name` canonicalisation is shallow.**
  `strings.ToLower(filepath.Clean(dir))` (`internal/runlock/runlock.go:18`):
  symlink/8.3/long-path aliases of one folder get different locks (a
  same-folder double-run edge, in the unsafe direction), while case-distinct
  folders on case-sensitive filesystems get merged (safe direction). The
  48-bit hash can only cause false sharing, never a missed exclusion beyond
  the aliasing. Admission already normalises via `pathutil.Normalize`
  (`internal/cli/add.go:239-241`); consider `EvalSymlinks` too.
- **N4 [nice] Sidecar diagnostics limits.** The sidecar stores only the pid
  (`internal/store/lock.go:203`), so `holderPID` liveness-checks with
  `created=0` (`internal/cli/tickall.go:187`) and a reused pid is reported
  alive (the incarnation check at `internal/store/lock_windows.go:126-128`
  never engages); it also builds a bare `store.Store`, bypassing the
  configured `Alive` seam. The sidecar is written for *every* lock,
  including short `jobs` critical sections (`internal/store/lock.go:202-203`),
  and non-atomically, so readers can observe an empty file. Diagnostic-only.
- **N5 [nice] Colon alignment only holds when `maxKey ≤ maxName`.**
  `pad` clamps at 0 (`internal/cli/list.go:219-226`), so a filtered listing
  (e.g. only `done:` with a `reason` key: header colon at 4, key colons at
  6) and verbose listings (long keys) do not align with the widest header
  colon as `away-spec.md:87-88` claims. The default unfiltered case works.
  Either pad headers too or soften the spec; the existing test covers only
  the scheduled+done exact string.
- **N6 [nice] Weak make-prefix scheduling test.** The `away add make`
  assertion observes only the exit code because the folder check rejects
  first (`internal/cli/routing_test.go:154-164`); there is no test that
  `away make <target>` actually schedules in a real Makefile directory.
  (Sacrificing a bare target literally named `make` is documented at
  `away-spec.md:106`; `away make make` still works.)
- **N7 [nice] Closed: detach console flash.** At `4628112` the Windows
  detach used `DETACHED_PROCESS`, which makes Windows open a visible
  console for each console child (make). Fixed at HEAD by `249bb90`
  (`CREATE_NO_WINDOW`, `internal/cli/detach_windows.go:8-22`); just confirm
  shipped `away.exe` is the rebuilt one. Minor related seam note: the
  parent resolves `os.Executable()` before consulting the `BackgroundRun`
  stub (`internal/cli/run.go:72-79`) and the real child does not inherit
  `cfg.StateDir` (`internal/cli/run.go:81`) — fine for the CLI binary,
  surprising for embedders.
- **N8 [nice] Closed: bare listing swallowed targets when a Makefile had
  no variables.** `7703047` returned early after printing the header when
  `FileVars` was empty, printing zero one-liners. Fixed by `64a876d`
  (removed at `internal/cli/bare.go:50-56`). A regression test with a
  variable-free Makefile is still missing (`internal/cli/bare_test.go`
  fixtures always define `n ?=`).
- **N9 [nice] Duplicated `buildFake` helper.** `d1339e6` copies the
  once-per-run fakemake builder into both `internal/cli` and
  `internal/runner` test packages; a shared test helper would avoid drift.
- **N10 [nice] Vanished-job message.** If the job is deleted between
  `findJob` and `RunOne`, the zero `job.Job{}` from
  `internal/tick/one.go:47` renders as `not started, <id> is  (see: away
  resume)` with empty state/reason (`internal/cli/run.go:121-123`).

VERDICT: fix first
