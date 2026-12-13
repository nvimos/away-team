# Lane R2 review — resume-contract admission (commit cccf8a7)

Reviewer: Vibe (fresh-context code review)
Scope: `git diff main...PR-r2` — `internal/cli/add.go`, `internal/cli/add_test.go`, `internal/cli/listv.go`.
Requirement: approved proposal `nvimos-meta/openspec/changes/away-agent-tasks/proposal.md`, lane R2.

## Verdict

**Approve with comments.** All four requirement points are implemented correctly and in the required order: the away-resume duplicate guard runs before the seeding run (a refused add never pays the 60 s cap), the missing-literal rejection names `away-remaining`, seeding goes through `away-remaining` under the D37 cap with failure/timeout staying count-less, other targets keep today's `remaining` seeding, and `away-resume` still passes the pre-existing `make -pn` target-existence admission before the contract checks. `go test ./internal/cli/`, `go vet`, and `gofmt` are clean. Two should-fix items below (case-folded dir comparison; silent store-load-error fallback), the rest are nits.

## Findings

### SHOULD-FIX

1. **Duplicate guard compares dirs with `==`, not case-folded (add.go:328).**
   `activeResume` matches with `cur.Dir == folder`, but the repo convention (pathutil package doc; `internal/cli/cancel.go:139`) is that dir *comparisons* fold case via `pathutil.Fold`/`EqualFold` while storage preserves case. On Windows, an existing away-resume recorded as `C:\Repo\foo` and a fresh add from a differently-cased cwd (subst, mapped drive, user-typed shell path) evades the guard. It then gets worse: job IDs fold dir case, so `store.Add` on the same identity *updates in place* (keeps state, per the comment at add.go:404-411) rather than creating a second record — the user sees "accepted" with the old record silently touched instead of a duplicate refusal. Use `pathutil.EqualFold(cur.Dir, folder)` (add a test with a case-differing stored `Dir`).

2. **`activeResume` swallows store load errors and treats them as "no conflict" (add.go:318-321).**
   `st.Load()` failing returns `(job.Job{}, false)`, so a corrupt/unreadable jobs.json silently disables the one-per-folder guarantee for this add. Every other consumer of load errors in this package surfaces or fails loudly; here the failure is invisible. At minimum the refusal-side invariant argues for rejecting (or at least a warning on stderr) on load error; if deliberately count-less/best-effort, say so in the doc comment — right now the comment implies the guard is reliable. (Recorded as adjacent to the OPEN-DISAGREEMENT on count-less failures, but this is a guard, not a count.)

### NIT

3. **Variable shadowing in `remainingTargetIsLiteral` (add.go:352-354).**
   The loop `for _, name := range makefile.MakefileNames` shadows the `name` parameter. The regex is compiled from the parameter before the loop so behaviour is correct, but it reads as a bug and defeats the compiler's shadowing lint. Rename the loop variable (`mf`).

4. **List note is `remaining`-specific for all jobs (listv.go:73, 127).**
   For an away-resume job seeded from `away-remaining`, the verbose `(variable-free \`remaining:\` polling rule present)` note checks (and names) the wrong rule. Harmless (away-resume folders need not have a `remaining:` rule, so the note usually just doesn't appear), but a one-line fix — key the note off the seed target — would keep the display truthful.

5. **Guard-ordering test is implicit.**
   `TestAddResumeDuplicateActiveRefused` stubs the seeding run with a `t.Errorf` body, so it does prove the guard fires before the 60 s run — good — but nothing asserts the missing-literal rejection *also* precedes seeding (a folder with no `away-remaining:` and an active duplicate could reject for the wrong reason and still pass). A cheap assertion: in the duplicate test use a Makefile without `away-remaining:` and assert the message is the duplicate refusal, not the literal-rule rejection.

## Checked and found correct

- **Guard ordering**: target existence (`make -pn`, so `away-resume` must still be a real target) → duplicate guard → literal-rule rejection → seeding. Matches the proposal and avoids paying the cap on any rejection.
- **Dir normalization**: admit normalizes cwd via `pathutil.Normalize` before `j.Dir` is set, so the guard compares against the stored normalized form; only the case-folding gap (finding 1) remains.
- **Literal-rule regex**: `^` + `regexp.QuoteMeta(name)` + `\s*:` correctly accepts `away-remaining:` and `away-remaining::` (double-colon), rejects `my-away-remaining:` and indented/commented lines; the double-colon case is a literal rule and is rightly admitted.
- **Refactor signatures**: `remainingTargetIsLiteral(folder, name)` and `remainingCount(ctx, folder, seed)` — all call sites updated (`add.go` ×2, `listv.go` ×2); the old package-level `remainingRuleRe` is fully removed.
- **Count-less semantics preserved**: cap kill / nonzero exit / missing status line all leave `last_count` nil, never a rejection — table-tested.
- **Terminal set**: `job.State.Terminal()` covers done/failed/cancelled/rejected; non-terminal set (active/stalled/blocked) matches the proposal wording; both directions are table-tested.
- **Tests**: staged pre-existing jobs via `pathutil.Normalize(os.Getwd())` mirror admit's normalization; seeding stub asserts `opts.Target == "away-remaining"`; the other-targets test proves an `away-remaining:` rule alone neither seeds nor triggers a run.
- Format/style consistent with existing review files and repo comment conventions.
