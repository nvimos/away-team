# Review: bare `away` target listing vs its contract

- Reviewer: `opencode-go/subq-savant-1.4-free` (fresh context), 2026-12-14.
- Repo: `C:\Users\jazzo\ws\nvimos-away-team`, HEAD `644ba5e`; the working tree has
  other lanes' test changes only, none in `internal/makefile` or `internal/cli`.
- Contract read: `away-spec.md:152`, `../nvimos-meta/openspec/changes/`
  `away-bare-invocation/proposal.md` (only file in the change), CLI help.
- Code read: `internal/makefile/makefile.go` (`CompatibleTargets`, `ruleTargets`,
  `FileVars`, `TargetKnobs`), `internal/cli/bare.go`, `bare_test.go`,
  `makefile_test.go`, `add.go` admission, `Makefile`.

## Verdict

**FAIL - does not hit the contract.** The listing prints four names that are not
make targets (`agent`, `has`, `no`, `rule`), so it suggests commands admission
rejects. Every other listed name is a real target and is contract-compliant.
The contract itself is also ambiguous about "schedulable" and stale for the
`away-resume` extras.

## Evidence (read-only probes, no code edits)

- Bare `away.exe` in the repo root prints the 14 lines quoted in the spawn prompt.
  The checked-in binary is older than HEAD (its `away-resume` line lacks
  `--timeout` and `model`/`effort`/`max-runtime`), but the target parser is
  unchanged, so the junk targets reproduce.
- `make -pn <t>` exit codes in this repo: `agent`, `has`, `no`, `rule` -> 2
  (no rule); `away-remaining`, `remaining`, `agents-up`, `build` -> 0.
- Admission uses exactly that check (`internal/cli/add.go:279`,
  `makefile.CheckTarget`), so `away add agent` is rejected with
  `target "agent" has no rule in the Makefile`.

## Blocker

### B1 - Phantom targets from a make function line

`ruleTargets` (`internal/makefile/makefile.go:675`) treats every non-recipe line
containing a colon as a rule. `Makefile:93` is:

```
$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)
```

- It splits at the `rule:` colon into lhs
  `$(error agent '$(agent)' has no cmd_$(agent) rule`.
- Tokens without `$` survive the filter (`:704-714`) as targets: `agent`, `has`,
  `no`, `rule`.
- `TargetKnobs` then finds `$(agent)` in the same line, hence
  `vars: agent=opencode` on all four.
- Contract ref: `proposal.md:24-27` - "Compatible = literal rule targets, the
  same shape admission accepts".
- Test gap: `bare_test.go:134` proves agreement only for a synthetic Makefile
  with no function lines, so it cannot catch this.
- Same parser gap, not yet visible here: `define` bodies (a `fake:` line inside
  `define` is listed), `$(info ...)`, `$(warning ...)`, `$(foreach ...)`, and
  conditional lines containing colons.

## Major

### M1 - The agreed "one target-check code path" is not implemented

- `proposal.md:52-54` (review reconciliation P2/P4) agreed that the bare listing
  and admission share the target check so "compatible" cannot drift.
- In production, bare never calls `CheckTarget`: `bare.go:39` uses the text scan
  only. `CheckTarget` is called from `add.go:279` and from tests only.

### M2 - Contract is stale for the `away-resume` extras

- `bare.go:78-111` adds `model`, `effort` and `max-runtime` although the recipe
  reaches them only through `$(prompt)`; `bare.go:119-129` appends `--timeout`.
- `away-spec.md:152` still says the one-liner is `away add <target>` and the vars
  column scans the target's own text. Document the extras or drop them.

## Minor

- M3: `TargetKnobs` reads only `Makefile` (`makefile.go:776`), while
  `CompatibleTargets` follows includes and all three Makefile names. `FileVars`
  (`:735`) reads the set but no includes. Targets from included files always
  show `vars: -`.
- M4: `TargetKnobs` can return an empty knob name: `makefile.go:784` sets
  `seen[""]` for a `${N}` reference. `bare.go` drops it only because no `?=`
  knob is named "". The function contract is dirty.
- M5: Values are truncated to 20 chars plus `...` (`bare.go:70-72`, `:102-105`),
  undocumented. `VERSION=v1.0.0-dev$(if $(HAS...` is not a usable value.
- M6: `ruleTargets` is stricter than the contract: double-colon rules (`tgt::`)
  and names containing `/` are dropped (`:700-707`) although `make -pn` accepts
  them. False negatives only, but the contract names the allowed exclusions.
- M7: No unit tests for `TargetKnobs` or `FileVars`; coverage is indirect via
  bare tests.

## Not findings

- `away-remaining`, `remaining`, `agents-up` and `test-interactive` are real
  targets (`make -pn` exit 0). Listing them is within the contract as written.
  `away-remaining` is an internal helper of `away-resume`, but it is also a
  schedulable job target. Hiding helper/phony targets is a contract decision,
  not a parser bug.

## Proposed contract wording

Replace the first sentence of `away-spec.md:152` and pin the same definition in
`proposal.md` "Behaviour":

> Schedulable = a literal target that admission accepts: `make -pn <target>`
> exits 0 (the same target check `away add` uses). Pattern rules (`%`), suffix
> rules (`.c.o`), GNU special targets (`.PHONY` et al.), dot targets and names
> containing unexpanded variables are excluded, and the listing never prints a
> name admission would reject. Phony, recipe-less and helper targets that pass
> the check are listed unless a separate exclusion rule says otherwise.

Then keep the rest of line 152 and add:

> Each one-liner carries an aligned vars column naming only the `?=` knobs that
> target actually references (text-only scan of the target's own rule
> lines/recipe: `$(N)`/`${N}` references plus target-specific assignments;
> values over 20 characters are truncated with `...`; `-` when none). For
> `away-resume` only, the column also shows `model`, `effort` and `max-runtime`
> when defined with `?=` (they reach the recipe through `$(prompt)`), and the
> one-liner ends with `--timeout <max-runtime>` when that knob is a `?=` with a
> valid duration.

If the Project Director wants fewer entries, add one explicit rule instead of
an implicit filter, e.g. "targets that are prerequisites of another listed
target are hidden" (would hide `vet`, `build`, `away-remaining`). That is a
decision, not a bug fix.

## Fix plan

1. Parser (must): in the `CompatibleTargets` walk, track `define`/`endef` and
   skip the body; skip lines whose first non-space token starts with `$(` or
   `${`, and conditional directives.
2. Shared predicate (must, per P2/P4), two options:
   - A (minimal): in `runBare`, filter `CompatibleTargets` output through
     `makefile.CheckTarget` with the resolved make; cost is one make parse per
     candidate.
   - B (durable, recommended): discover targets from one `make -pq` dump
     (`# Files` section), text scan as fallback - same shape as `Discover`; one
     make invocation, exact agreement with make, no N-times cost.
   The store stays untouched either way.
3. `away-resume` extras: update `away-spec.md:152` (preferred; the feature
   shipped) or remove the special cases from `bare.go`.
4. `TargetKnobs`: scan the same file set/walk as `CompatibleTargets`; never add
   an empty name.
5. Minimal tests:
   - `makefile`: `TestCompatibleTargetsSkipsMakeFunctionsAndDefine` using the
     `$(info ... rule: ...)` shape, a `define` body, and a real rule after them.
   - `cli`: extend `TestBareSharesAdmissionTargetCheck` with that Makefile and
     assert every printed name passes `CheckTarget`.
   - `makefile`: `TestTargetKnobsBracedRefHasNoEmptyName`, and one
     `GNUmakefile`/include case.

No `go test` or `go vet` was run (per the review prompt).
