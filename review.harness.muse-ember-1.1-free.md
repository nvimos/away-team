# Review — PR-harness (`tool/harness`), Away Team

**Reviewer:** Muse Ember 1.1 Free (`opencode/muse-ember-1.1-free`), 2026-12-12
**Branch:** `PR-harness` in `../nvimos-away-team-harness`, 3 commits on base `e5b877c`
(stage-1 freeze): `47cfad1` fixtures, `83d0bae` cleanup registry, `9850f6d` e2e runner.
**Checked against:** `progress.md` §3 decision ledger, `away-spec.md` (v2),
`initial-prompt.md` (brief v3, cited as "brief"). Current `main` is `0f318b5`
(PR-foundation merged); this branch predates it, but the paths are disjoint
(`tool/harness/` vs foundation's `internal/*`), so the merge itself should be clean.
**Independently verified by this reviewer:** `go vet ./tool/harness/...` clean;
`go test ./tool/harness/ -count=1` — all 7 top-level tests PASS in 28.1 s on
GNU Make 4.4.1 / go1.23.2 windows/amd64; `go run ./tool/harness` prints SKIP, exit 0.
Existing tests are genuine behaviour tests (real make runs, real leftover
counting), not restatements of the code — that part is good.

**Overall verdict: CHANGES-NEEDED** — the fixture generator and cleanup registry
are sound, but the e2e runner as written writes to the owner's real state
folder, can SKIP-pass silently, and exposes a spec contradiction that the PM
must resolve before the fixture becomes the template W3 copies.

---

## Summary of what the branch does

- `tool/harness/fixture.go` — generates a temp job folder (Makefile + `work/*.todo`
  + `done/`) in five variants: `ok`, `fail`, `nostatus`, `slow`, `detached`.
  DRY=1 runs print only the status line; real `ok` runs do one unit of work and
  then take the post-work count from a fresh sub-make (`@$(MAKE) -s remaining`),
  deviating from the single-invocation canonical pattern for a documented,
  test-pinned reason (H3).
- `tool/harness/cleanup.go` — a `Registry` of temp dirs and PID files; `Clean()`
  tree-kills recorded PIDs (`taskkill /T /F`), waits for death, then removes dirs
  with bounded retry (Windows releases a dead child's cwd asynchronously).
- `tool/harness/fixture_test.go` / `cleanup_test.go` — table-driven variant tests
  against real make, a three-run count-after-work progression test, a slow/must-be-
  cap-killed test, a detached-child test, the stale-count pin, and a
  before/after leftover-temp-folder + process-liveness test.
- `tool/harness/e2e.go` — a `package main` runner driving the built `away.exe`
  (fixture → add → re-add/probe → tick-all with fake idle → status → cancel),
  budgeted at 55 s, SKIP+exit 0 when no binary is found.

## Findings (severity order)

### H1 — BLOCKER: e2e pollutes the owner's real `%LOCALAPPDATA%\away` store
`e2e.go:50-53` registers only the temp job folder; `away()` (`e2e.go:181-184`)
passes `os.Environ()` plus extras, and the tick env (`e2e.go:231`) adds only
`AWAY_FAKE_IDLE=1`. Nowhere is `LOCALAPPDATA` overridden to a temp dir (grep:
no `LOCALAPPDATA` in the package). Brief §8 requires exactly that override in
tests ("No test writes to the user's real state folder"). As written, every
e2e run adds fixture jobs pointing at temp folders the `Registry` then deletes —
dangling `blocked` jobs in the owner's store, and cross-run contamination.
Fix: pass `LOCALAPPDATA=<tmp>/state` on every `away`/tick invocation and assert
the store lands under the temp root before merging.

### H2 — HIGH: SKIP exits 0, including for an explicitly bad `AWAY_EXE`
`e2e.go:42-47` prints SKIP and `os.Exit(0)` when no binary is found, and
`findAway` (`e2e.go:161-166`) returns `""` even when `AWAY_EXE` is set but
invalid — so a typo'd path also SKIPs green (SKIP+exit 0 re-verified by this
reviewer). When "binary not built yet" is expected this is intended, but as a
merge gate it silently passes a suite that never ran the e2e. Fix: an explicit
bad `AWAY_EXE` must be a hard FAIL (exit 1); add a require-binary mode/env for
PM verification at merge.

### H3 — HIGH (spec, not fixture code): the canonical pattern in spec §5.1 is stale on the target make
The fixture's deviation is correct and well pinned: `fixture.go:9-17` and
`TestStaleCountPatternIsStale` (`fixture_test.go:266-292`, re-verified here:
single-invocation pattern reported `count=2` with 1 file left) show GNU Make
4.4.1 caches `$(shell)` per invocation, so the recursive-`=` last-line pattern
in spec §5.1 (`away-spec.md:132-146`) and brief §2.5 reports the pre-work count.
The fixture's sub-make form is the brief's own endorsed alternative
(brief §2.5), so **do not "fix" the fixture back** — instead the PM must amend
spec §5.1/brief §2.5 before W3 or user Makefiles copy the printed pattern;
otherwise stall-guard counts are off by one on the OPEN-1 make. Note the pin
test is intentionally brittle: it fails loudly when a future make fixes the
cache, which its message already explains.

### H4 — MEDIUM: harness make runs inherit make env vars and resolve make by PATH
`runMake` (`fixture_test.go:31-40`) runs bare `exec.Command("make", …)` with
inherited environment, despite its comment claiming "resolved make.exe".
Inherited `MAKEFLAGS`/`MFLAGS`/`MAKELEVEL` (the brief's D5 strip list,
brief:100) would alter runs — a stray `-n` makes "real" runs no-ops — and PATH
resolution is exactly the MSYS-vs-Git ambiguity the detached variant had to
work around for `ping` (`fixture.go:133-136`). Fix: pin the resolved Git-Bash
`make.exe`, strip the D5 variables, set the env explicitly.

### H5 — MEDIUM: fixture variants missing spec §12 item 4 shapes
Spec §12.4 (`away-spec.md:231`) requires: yes, no, count in **both**
`[count=N]` and `, count=N` forms, a missing line, a slow branch, and a
dry-branch file write (tripwire). The variant table (`fixture.go:29-48`,
`fixture_test.go:90-131`) covers bracket-count, missing, slow, fail, detached —
but there is no count-less variant (degraded-guard path, D1), no comma-form
variant, and no DRY-writes-a-file tripwire variant, so W2 cannot test those
paths through this fixture as §12.4 intends. Related: `slow` consumes a todo
*before* sleeping (`fixture.go:75-76,129,153-154`), so a cap-killed run has
already done work while staying stall-neutral and meeting `cap-loop` at 3 —
fine if deliberate (document it), but there is no "hangs before work" variant.
Also untested: the `ok` variant with 0 todos.

### H6 — MEDIUM: slow real-process tests are untagged and always run
The suite spawns real make/powershell/ping and sleeps real seconds (this
reviewer's run: 28.1 s total, `TestCleanup…` alone 11.7 s). Brief §6.1
("Fast by construction", brief:432-435) calls for build tags on slow process
tests and no real waits in the everyday loop. Untagged, a hard-killed suite
also orphans the 300 s `ping` sleepers. Tag them (e.g. `slow`) or document the
PM-accepted exception; the 60 s suite target will not hold as packages grow.

### H7 — MEDIUM: cleanup kills by bare PID, and tests can leak on failure paths
`killTree`/`killPidFile` (`cleanup.go:55-72,109-132`) `taskkill /T /F` a PID
read from a file with no creation-time or image check — the comment at
`cleanup.go:121-124` acknowledges reuse, but D10/D22 discipline (brief:99,105)
exists precisely because PIDs are reused; a stale `child.pid` whose child
already exited naturally could kill an innocent recycled PID. The spike's
`Identity` mechanism (PR-spike) is the pattern to copy. Separately, tests call
`reg.Clean()` manually (`fixture_test.go:244-248`, `cleanup_test.go:91`) instead
of `t.Cleanup`: any `t.Fatalf` before that point leaks temp dirs and a 300 s
sleeper (brief §8: registered cleanup in the same change).

### H8 — MEDIUM: e2e invents unfrozen contracts (notably `AWAY_FAKE_IDLE`)
The header (`e2e.go:10-15`) honestly declares assumptions: id printed by
`add`, `list --json` shape, cancel of a queued job, and `AWAY_FAKE_IDLE=1`.
The JSON `id`/`state` fields do match the frozen `internal/job` tags
(`job.go:40,46`), but `AWAY_FAKE_IDLE` appears nowhere in spec, brief, or the
frozen `IdleSource` interface (`job.go:105-109`), and `add`'s id output format
is unspecified (`lastHex`, `e2e.go:261-267`, takes the last 6+ hex token — could
match a hex-like path fragment). The PM should freeze the fake-idle seam and
the add output shape before W3/W4 build against this runner, or the tick step
will gate-fail/hang in ways the runner cannot distinguish from real failures.

### H9 — LOW–MEDIUM: unknown variant silently becomes `ok`
`makefileBody`'s `default:` (`fixture.go:150-152`) leaves `extra=""`, so
`Generate` with a typo'd `Variant` silently produces an OK fixture. Return an
error for unknown variants.

### H10 — LOW: assorted e2e/hygiene issues
`findAway`'s relative paths (`e2e.go:167-172`) don't resolve the repo-root
binary from the documented launch dir (`go run .` in `tool/harness` needs
`../../bin`, `../../cmd/away`); the `status` step (`e2e.go:118-121`) passes on
any exit-0 output; `defer reg.Clean()` (`e2e.go:53`) discards the cleanup
error; `leftoverTempDirs` (`cleanup_test.go:19-33`) races parallel suite runs
sharing `%TEMP%`; the failure diagnostic at `cleanup_test.go:98-105` tries
`os.Remove` on a non-empty dir and logs a constant ~1 s duration; env
`HARNESS_NO_SLEEPER` (`cleanup_test.go:81`) silently weakens the cleanup proof;
commit trailers read `Co-Authored-By: Mistral Vibe <vibe@mistral.ai>` instead of
brief §8's single mandated `agent <agent@it-agent.no>` trailer — fix at
merge/squash time.

### H11 — LOW: e2e helpers have no unit tests
`lastHex`, `listJSON`'s tolerant parsing, `findAway`, `firstLines` are pure
logic exercised only if a real binary appears; brief §6.1 table-tests pure
logic. Cheap to add, and `listJSON`'s two accepted shapes deserve pins.

## Per-area verdicts

| Area | Verdict | Why |
|---|---|---|
| Correctness | **CHANGES-NEEDED** | Fixture/cleanup logic verified good on this machine, but H1 (real-store writes), H2 (SKIP-pass incl. bad `AWAY_EXE`), H9 (silent OK variant) are correctness defects in the runner. |
| Spec conformance | **CHANGES-NEEDED** | H1 violates brief §8 state override; H5 misses spec §12.4 shapes; H6 misses §6.1 build-tag rule; H3 shows spec §5.1 itself needs a PM amendment (fixture side is brief-conforming). |
| Test coverage | **CHANGES-NEEDED** | Existing tests prove real behaviour (not restatements), but count-less/comma/tripwire/0-todo shapes (H5), e2e helpers (H11), and any live e2e run (impossible until `away.exe` exists; SKIP verified) are uncovered. |
| Windows-specific risks | **CHANGES-NEEDED** | Bare-PID `taskkill` in cleanup and `runMake` timeout (H4/H7) vs D22; tick step kills only the tick process (`e2e.go:240,252`), relying on away's job object — acceptable as the intended integration behaviour, but orphans a make tree if away is wrong; tests run only on Windows (tasklist/powershell/taskkill) with no documented platform assumption, while the product core is OS-agnostic per D30. The absolute-`System32\ping.exe` workaround (`fixture.go:137-141`) is a correctly-handled Windows trap — keep it. |

## Recommended disposition

PM: hold this PR at `tool/harness` until H1 and H2 are fixed (small, local),
amend spec §5.1/brief §2.5 for H3, freeze the fake-idle seam for H8, and add
the missing §12.4 variants (H5) before W2/W3 depend on the fixture. The
fixture + registry commits are otherwise mergeable.
