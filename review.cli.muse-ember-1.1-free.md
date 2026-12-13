# Review: PR-cli (cmd/away + internal/cli vertical slice)

Reviewer: opencode/muse-ember-1.1-free, 2026-12-12. Reviewed fresh, read-only
except this file.

- Branch/worktree: `PR-cli` in `C:/Users/jazzo/ws/nvimos-away-team-cli`
- Commits: `af47949` (routing, add admission, list/status, cancel/resume/
  prune/logs, selection parser), `b8ca73e` (cancel flow tests)
- Diff reviewed: `git diff 81f285c...PR-cli` (11 files, +1898; base is the
  exec merge, since `main` has since moved)
- Checked against: `away-spec.md` sections 3, 3.1, 3.2, 4 (incl. 4.3
  admission order/reasons), 5.1, 6; `progress.md` section 3 decisions
  D1 (status line/killed-run neutrality), D2 (task name — not in this
  slice), D3 (snapshot is a tripwire), D31 (sub-make canonical pattern),
  D32 (`AWAY_FAKE_IDLE` seam; bare id last), D33 (`runner.Run` with the
  wide section 4.4 regex for the probe, not the lossy adapter)
- Verification run by this reviewer in the cli worktree:
  `go vet ./internal/cli/... ./cmd/...` clean;
  `go test ./internal/cli/ -count=1` PASS (45.7s here; builder/PM reported
  26 tests/27s — the suite rebuilds the fakemake binary per add-fixture);
  targeted verbose run confirms `TestAddLongPathWarnsButAccepts` SKIPs on
  this host (see F12). Working tree left clean.

## Summary

Overall: **CHANGES-NEEDED — do not merge as-is.** The slice is well
organised and several load-bearing choices are right (below), but five
defects are merge-blocking: interactive cancel cannot work in the built
binary at all (F1) and partially cancels on an out-of-range selection (F2);
the `--max-run` default silently becomes "no cap" (F3); persisted
rejections do not transition an existing record (F4); and Ctrl-C never
produces exit 130 and is misreported as a probe timeout, including a
fabricated timeout for unconfirmed kills (F5). Admission also diverges
from spec 4.3 order and omits the probe tripwire/progress markers (F6, F7
— disclosed as TODOs by the builder, still spec gaps). Deferred seams are
honest, not fake (F10).

What is correct and should be kept:

- Routing matches spec section 3 exactly: the 11-name subcommand set
  (`internal/cli/cli.go:41-45`), bare-target-as-add (`cli.go:80-83`),
  flags-before-target parsing, exit-code constants 0/1/2/3/130
  (`cli.go:32-38`).
- Probe goes through `runner.Run` directly, not the `job.Runner`
  adapter, per D33 (`internal/cli/add.go:210-216`): `Probe: true`
  appends `DRY=1` after the sorted normalized vars
  (`internal/runner/runner.go:134-138`, `internal/cli/add.go:213`) and
  the 5-minute `probeCap` is passed as `Cap` (`add.go:26-27,215`).
  Status parsing therefore uses the wide section 4.4 regex accepting
  `[count=N]`, `, count=N`, and bare count
  (`internal/runner/runner.go:93`), with count optional per D1/D33 —
  `Remaining == "unknown"` and `"no"` reject, `"yes"` (with or without
  count) accepts (`add.go:228-232`). Killed is checked before exit code
  (`add.go:224-227`), correct for Windows taskkill exit 1.
- `DRY` is never stored (normalization strips any case,
  `internal/makefile/makefile.go:550-552`; store also drops it) and the
  bare job id is the last stdout line on accept (`add.go:133-135`), per
  D32/the harness contract; "accepted …" line precedes it.
- Long paths warn, never reject (`add.go:171-173` +
  `internal/pathutil/pathutil.go:253-261`, UTF-16 units >= 260).
- Selection parser units are right: reversed ranges normalized
  (`internal/cli/select.go:30-32`), duplicates collapsed, output sorted,
  zero/garbage/trailing-dash rejected (`select.go:20-52`), with a table
  test (`internal/cli/select_test.go:8-48`) covering the spec section 12
  item 11 examples.
- Interactive list content matches section 3.2 verbatim
  (`active`, `stalled`, `failed`: `internal/cli/cancel.go:25-28`), and
  direct cancel re-checks state inside the locked update
  (`cancel.go:83-88`).

## Findings (severity order)

### F1 (BLOCKER) Interactive cancel is unreachable in the built binary, and its line parser rejects real Enter-terminated input

Two independent breaks, both hidden by tests exercising seams instead of
the production path:

1. `cmd/away/main.go:25` builds `Config{Args, Context}` with no `Stdin`,
   and `Main` defaults only Stdout/Stderr, never Stdin
   (`internal/cli/cli.go:65-73`) — despite the `Config` doc promising
   "Stdin, Stdout, Stderr default to the os equivalents" (`cli.go:53-54`).
   So `cfg.Stdin` is nil, `isTTY(nil)` is false
   (`internal/cli/cancel.go:238-248`), and `away cancel -i` in a real
   terminal always exits 3 with "stdin is not a terminal".
2. Even with stdin wired: `readLineWithTimeout` returns the line
   including `\n` (`cancel.go:259`), but `ParseSelection` splits only on
   comma/space/tab (`internal/cli/select.go:20`), so the final token
   (`"4\n"`, or `"4\r\n"` from a Windows console) fails `strconv.Atoi`.
   Enter alone can never yield a successful selection.

Tests bypass both: they call `applyParsedSelection` with newline-free
strings (`internal/cli/cancel_test.go:136-150`) or feed a non-TTY
`strings.Reader` (`cancel_test.go:123,218`). Fix at the `Main` default
(and/or `cmd/away`), strip `\r\n` in the reader or parser, and add one
end-to-end test through `Main` with a real `*os.File` TTY-shaped reader
plus a newline-terminated selection line.

### F2 (BLOCKER) Out-of-range selection partially cancels — must cancel NOTHING

`applyParsedSelection` validates each number only as it reaches it and
commits earlier cancels first (`internal/cli/cancel.go:215-229`): input
`1 99` cancels job 1, then reports "no such line 99" and exit 1. An
invalid/out-of-range selection must cancel nothing. Pre-validate the
whole parsed set (all `1 <= n <= len(list)`) before the first
`cancelJob`. The existing test checks lone `99` only
(`cancel_test.go:180-188`), which cannot catch this; add the mixed
valid+invalid case and assert the valid job is untouched. (Parse errors
already cancel nothing, since parsing precedes the loop —
`cancel.go:210-214`.)

### F3 (BLOCKER) `--max-run` unset is stored as 0 = "no cap"; spec default is 20m

`admit` leaves `maxRun` at the zero `dur.Duration` when the flag is
absent and stores it (`internal/cli/add.go:147-155`). Per spec sections
5 and 13 (Q2/Q6) and D21, unset must mean the 20-minute default and only
an explicit `0` means no cap — the CLI conflates the two sentinels. Once
tick-all lands, every job added without `--max-run` runs uncapped. Test
coverage pins only the explicit form (`add_test.go:153,184-186`); the
brief's own W3 done-criteria name a `--max-run 0` parser test, which is
also missing at the stored-value level. Same root cause: `--max-run=`
(empty) silently becomes unset/no-cap (`add.go:56-57` skips the
`a.maxRun != ""` parse at `add.go:148`) instead of a usage error. Carry
an explicit "was set" bit: unset → 20m, `0`/`0s` → no cap, empty → usage.

### F4 (BLOCKER) Persisted rejections do not transition an existing record; early rejections use unnormalized identity

`rejectReason` persists via `store.Add` (`internal/cli/add.go:241-252`),
but the frozen store contract is that `Add` on an existing identity
updates only `UI`/`MaxRun` and keeps state/history — transitions are the
caller's `Update` (`internal/store/store.go:512-518,550-558`). Consequences:

- Re-adding an existing `active` (or `done`/`stalled`/…) job whose probe
  now fails: the user sees `rejected: …` exit 1, but the stored record
  stays `active` with its old reason — a job that just failed admission
  remains tickable. The accept path handles the mirror case with a
  second `Update` revival (`add.go:114-132`); the reject path has no
  equivalent. Repeat rejections of an already-rejected job likewise keep
  the first reason.
- Fresh rejected records get no `Finished` (`Add` never calls
  `ApplyState`, `store.go:565-567`), against spec section 10 ("set when
  the job enters any terminal state"). Prune's `Created` fallback
  (`internal/cli/cancel.go:363-366`) masks this for pruning, but the
  stored record is still non-conformant.
- Identity instability: rejections before variable normalization
  (folder/Makefile/target steps, `add.go:178-200`) pass raw user vars to
  `Add`, so the job id is computed over unnormalized spelling (store
  only strips `DRY`), while probe-phase rejections and accepts use
  Makefile spelling (`add.go:202`). Per section 4.1/4.2 the id is over
  normalized stored vars; as built, fixing a Makefile target and
  re-adding `jobs=4` after an early rejection forks a new id and orphans
  the rejected record.

Fix: perform the reject transition (state/reason/`Finished` via
`ApplyState`) in one locked `Update` when the identity exists, and
decide with PM how to persist pre-normalization rejections without
forking identity (e.g. don't persist an identity-bearing record before
normalization is possible, or persist under a clearly provisional key).
Add tests: reject-after-accept stays/becomes rejected with the new
reason; rejected→re-add-success revival (the `add.go:114-132` path is
also currently untested).

### F5 (HIGH) Ctrl-C never yields 130; probe timeout classification fabricates reasons

`ExitSignal = 130` is defined (`internal/cli/cli.go:37`) but never
returned anywhere in the package. The binary wires SIGINT into the
context (`cmd/away/main.go:13-24`), yet every ctx-error path is
remapped:

- Probe killed because the *user* cancelled: `KilledBy` is `"cancel"`,
  but `add.go:224-225` ignores it, prints "probe timed out after 5m0s",
  exits 3, and persists a rejected record for an interrupted probe.
- Unconfirmed kill (`ErrKillFailed`, `Killed=false` by design —
  "never fabricate a killed_by", `internal/runner/runner.go:299-303`):
  `add.go:218` matches the substring `"kill"` in the error text and
  reports a probe timeout exit 3. That is exactly the inference the
  runner contract forbids.
- Ctx-cancel during target check/discovery → rejection exit 1 plus a
  persisted rejected record (`add.go:184-187,194-197`); during
  `cancel -i` read → exit 3 (`cancel.go:272-273` mapped at
  `cancel.go:201-202`).

Spec section 3 reserves 130 for Ctrl-C. Fix at the boundary: check
`ctx.Err()` first (→ 130, no rejected persistence), discriminate
`KilledByCap` vs `KilledByCancel`, and treat `ErrKillFailed` as its own
infra rejection (exit 1, honest reason), never "timed out".

### F6 (HIGH) Probe tripwire and progress markers missing; discovery runs untripped and unbounded

Disclosed in-code (`add.go:204-209`) and in `progress.md`, but still
spec-incomplete:

- Snapshot tripwire (section 4.4, D3, section 12 item 4): a `DRY=1`
  probe that writes files is silently accepted. Worse, `make -pn`
  (target check) and `make -pq` (discovery) run *before* the probe and
  also execute Makefile parse-time `$(shell …)` with no snapshot at all
  — the makefile package explicitly requires callers to run discovery
  "inside the probe tripwire" (`internal/makefile/makefile.go:26-28`).
- Progress markers at 20s/60s (section 4.4): absent; the user stares at
  silence for up to 5 minutes.
- The discovery/target-check make invocations have no deadline (plain
  invocation ctx, `internal/makefile/makefile.go:175-176`): a Makefile
  whose parse sleeps hangs `away add` indefinitely — the 5m cap covers
  only the probe run itself.

These may remain PM-scheduled deferrals, but the probe cannot be called
spec-conformant while they are missing; record them as accepted
deviations with owners, not just TODO comments.

### F7 (MEDIUM) Admission order diverges from spec 4.3, and target-before-discovery mislabels parse errors

Spec 4.3 order: folder+Makefile → variables → long-path warn →
power/sleep warn → probe → accept. Built order
(`internal/cli/add.go:142-236`): `--max-run` parse → long-path warning
*before* the folder/Makefile check (`add.go:169-180`) → target existence
→ variable normalization → probe. Divergences:

- Power/sleep warnings (step 4) absent entirely; environment capture
  (`EnvRef`, D7/section 5) never populated.
- Target check before discovery contradicts the makefile contract:
  "run discovery first, which succeeds only on a parseable Makefile,
  before classifying a target" (`makefile.go:21-24`), because other
  make errors also exit 2. A syntactically broken Makefile is therefore
  reported as `target "all" has no rule in the Makefile`
  (`add.go:188-189`). When both target and variable are wrong, the
  target reason wins where spec order would report the variable.
- The long-path warning fires even for jobs rejected at step 1.

The `--max-run`-first usage classification is defensible (usage error,
not a job property). The rest needs a PM decision recorded against
4.3 — the current "owner-mandated order" comment (`add.go:1-3`) is not
backed by any decision row I could find in `progress.md` section 3.

### F8 (MEDIUM) `prune` can lose concurrent updates (Load-then-Save bypasses the locked transaction)

`runPrune` snapshots with lock-free `Load`, filters, then `Save(keep)`
(`internal/cli/cancel.go:350,384`). `Save` takes the lock but writes the
caller's stale slice without reloading (`internal/store/store.go:302-312`),
so any add/cancel landing between the two calls is silently overwritten.
Use `store.Update` (locked load→mutate→save, `store.go:497-510`) and
compute the cutoff/filter inside it. Minor companion: prune lines print
before the save succeeds (`cancel.go:377-387`).

### F9 (MEDIUM) State-machine edges beyond deviation 5

- **Deviation 5 assessed — largely defensible.** `cancel -i` listing
  `failed`/`stalled` is verbatim spec 3.2 (`cancel.go:25-28`), so that
  half is conformant, not a deviation. Direct `cancel <id>` also
  allowing them (`cancel.go:83-88`) is a sensible extension since
  section 3 does not restrict direct-cancel states.
- But `cancelJob` sets `KilledBy = "cancel"` even for jobs that are not
  running (`cancel.go:89-90`), recording a kill that never happened
  (section 9: `killed_by` is tracked, never inferred — the CLI analogue
  of F5). `failed` is also a terminal state
  (`internal/job/job.go:28-34`), so failed→cancelled is
  terminal→terminal; `ApplyState` keeps the original `Finished`
  (`store.go:584-593`), which is harmless for prune but the precedence
  should be explicit. Direct cancel also accepts `blocked`, which the
  interactive list excludes — asymmetric but arguably correct; document
  it rather than leaving it incidental.
- `resume` returns *any* non-active job to `active`
  (`cancel.go:292-309`), including `rejected` (bypassing admission and
  probe entirely — a job that failed admission becomes tickable) and
  `done` (no remaining-work recheck). Spec section 3/6.1 does not
  enumerate resume eligibility; PM must decide and pin it
  (failed/stalled/blocked/cancelled are the defensible set). Tests cover
  only failed→active and active→active (`cancel_test.go:237-256`).
- Re-add revival (`add.go:114-132`) resurrects any state to `active`
  (spec-sanctioned for `rejected`, section 10) but clears only
  State/Reason/Finished, leaving `KilledBy`, `StallTicks`,
  `ConsecutiveTimeouts`, `LastError`, `LastCount`, `RunPID` from the
  previous life — a revived `stalled` job keeps its stall counters,
  distorting the section 6.1 guard once tick-all exists. Contrast
  `runResume`, which clears the run fields (`cancel.go:296-304`). The
  two-step Add+Update is also non-atomic: a concurrent cancel between
  them is resurrected by the revival.

### F10 (LOW–MEDIUM) Deferred seams are honest — with classification nits

Credit where due: `enable`/`disable`/`stop`/`tick-all` print "not
implemented yet" to stderr, write nothing to stdout, change no state,
and exit non-zero (`internal/cli/cli.go:103-107`), pinned by
`TestRoutingDeferredMessage`. `status` prints real store counts plus
explicit TODO lines for task/battery/sleep instead of invented values
(`internal/cli/list.go:137-142`), and a test asserts no fabricated
battery percentage (`cancel_test.go:344-347`). This is the right shape.

Nits: exit 2 (usage) for "not implemented" stretches the section 3
code table (no spec code fits; 2 is at least loudly non-zero); arguments
to deferred commands are ignored (`away tick-all anything` behaves
identically); there is no `--help` at all (`away --help` falls into add
and dies as a flag usage error, though section 7.3 expects the RDP
caveat documented in `--help`); `--ui` is accepted and stored with no
spike-gate warning (section 3 syntax includes it, section 7.3 gates the
feature to v1.1). Also note the brief W3 slice criterion
`add → tick-all → list` end-to-end remains unproven by design here
(`progress.md` records "tick fails by design").

### F11 (LOW) Smaller fidelity/store issues

- `list --json` ignores the state filter and skips validation:
  `list failed --json` returns all jobs, `list bogus --json` exits 0
  with all jobs (`internal/cli/list.go:48-60` — JSON branch precedes
  filter check at `:57-60`).
- `cancel <dir> <target>` silently picks the first match in stored
  (ID-sorted) order (`cancel.go:137-140`). Identity includes vars
  (section 4.1), so several records can share dir+target; the pick is
  arbitrary and may hit a terminal record while an active match exists.
  Refuse ambiguous matches listing candidate ids (store already has
  that idiom for id prefixes, `store.go:617-622`).
- Probe "no remaining work" reason prints `(count=0)` even when the
  line carried no count (`add.go:231`, `derefOrZero`), conflating
  "absent" with 0 against D33's unknown-count semantics. Say "count
  unknown" when `Count == nil`.
- Probe-exit reason embeds up to 10 raw tail lines joined with `"; "`
  into the persisted `Reason` (`add.go:227`) — unbounded jobs.json
  bloat from a chatty Makefile; truncate.
- Bad `--max-run` detail is discarded: `admit` returns bare `ExitUsage`
  (`add.go:151`) and the caller prints only the generic usage line
  (`add.go:95-97`). The user never learns *why* `5x` failed.
- `cancel -t <d>` without `-i` is silently ignored (`cancel.go:38-49`
  parses it, `:64-72` never uses it).
- Non-TTY cancel exits 3 (`cancel.go:193-197`) after printing the list
  and prompt, although section 3.2 says "exits immediately" and section
  3 reserves 3 for timeouts; functionally safe (cancels nothing), but
  the code classification needs a PM ruling. Empty selection line
  likewise exits 0 as a no-op (`select.go:20-54` + `cancel.go:230-234`;
  pinned at `select_test.go:29`).
- Huge ranges expand eagerly before any bounds check (`select.go:33-38`):
  `1-100000000` allocates a 10^8-entry slice at the prompt. Bound the
  expansion against the list length (also guards F2's fix).
- `readLineWithTimeout` leaks its reader goroutine on timeout
  (`cancel.go:258-261`); harmless for a one-shot CLI, wrong for any
  future long-lived caller.
- Flag-shaped target/var classification: `-foo` as target reaches
  `CheckTarget` and exits 1 as a rejection instead of usage 2
  (`add.go:58-61` only treats `--` as a flag); `FOO=bar` as target is
  reported as a missing rule. Brief W3.1 wants flag-like target/var as
  usage errors.
- Generator debris: placeholder comments `add.go:29,80`; unused `cfg`
  parameter in `admit` (`add.go:142`); `nowUTC` seam comment claims
  tests override it, none do (`internal/cli/clock.go`).
- `fileLogger` (documented wave-D seam, `cli.go:146-167`) opens
  `away.log` per event with no sharing handling — concurrent processes
  on Windows can silently drop lines (best-effort by design; acceptable
  for this slice, rotation/locking still owed).

### F12 (test-coverage evidence) Green suite, seam-shaped holes

29 test functions pass, but the holes map exactly onto F1–F5, F9:

- No default/explicit-0 `--max-run` stored-value test; no `--max-run=`.
- No cli-level probe-branch tests: nonzero exit, missing status line,
  `remaining=no`, no-count `yes`, `, count=N` form, or an assertion that
  `DRY=1`/normalized vars reach the argv (fakemake's `FAKE_SHOWARGS`
  exists). Probe timeout untestable as written — `probeCap` is a const
  (`add.go:27`), so no test can afford the 5-minute wait; make it a
  var/seam.
- No mixed valid+out-of-range selection (F2); no newline-terminated or
  production-stdin interactive test (F1); timeout covered only at the
  `readLineWithTimeout` unit level.
- No re-add-after-rejected revival, no reject-after-accept, no
  early-rejection identity test (F4); no ctx-cancel/130 test (F5).
- `TestAddLongPathWarnsButAccepts` **SKIPs on this host** (observed:
  "make cannot run from the long cwd", exit 1 at `make -pn` spawn) —
  the warning assertion runs, the acceptance assertion never does
  (`add_test.go:237-243`). Rename or split so the skip is visible as a
  coverage limitation, per the project's hard-fail test hygiene.
- No happy-path `logs` test (`LastRunLog` unset in all seeds); no
  `list`-filter no-match or `--json`+filter test; resume matrix covers
  2 of 7 states.

## Per-area verdicts

- **Correctness: CHANGES-NEEDED.** F1–F5 are reproduced-by-reading
  defects in the shipped paths (interactive cancel dead, partial
  cancel, uncapped default, non-transitioning rejections, fabricated
  timeout/130 loss). The unit-tested cores (selection parser, routing,
  admission happy path, prune aging) are sound.
- **Spec conformance: CHANGES-NEEDED.** Conforming: section 3 routing
  and exit-code table (modulo F5/F10/F11 classifications), section 3.1
  durations via the frozen `dur` package, section 4.2 variable
  normalization/DRY stripping, section 4.4 probe command/cap/wide-regex
  via `runner.Run` (D33), D1 count-optional handling, D32 bare-id-last,
  section 5.1 status-line contract (D31 is a Makefile-authoring
  pattern; the CLI correctly relies on the runner's parse), section 6.1
  state vocabulary and section 3.2 cancellable list. Non-conforming:
  F1 (3.2), F3 (3.1/5), F4 (4.1/4.3/6.1/10), F5 (3/9), F6 (4.4/D3),
  F7 (4.3 order, power/env steps).
- **Test coverage: CHANGES-NEEDED.** Suite is green and vet is clean,
  and the parser/routing/admission tables are genuinely good; but the
  tests systematically exercise seams around the broken production
  paths (F1, F2, F4, F5) and the long-path acceptance test skips on a
  stock Windows host (F12). Passing here does not prove the slice.
- **Windows risks: CHANGES-NEEDED.** The two F1 breaks are
  Windows-console paths (nil stdin in the real binary; CRLF line
  endings), and the long-path behaviour — a first-class Windows risk —
  is asserted only up to a skip on this machine. Positives:
  `LOCALAPPDATA` state dir (`cli.go:128-130`), UTF-16-unit warning
  threshold, `.exe` fakemake handling in tests, char-device TTY check
  (correct once stdin is actually wired), store rename/lock handling
  inherited from the reviewed foundation lane. `fileLogger` append
  sharing drops are silent but best-effort by design (F11).
