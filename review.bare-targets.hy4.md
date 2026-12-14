# Review — bare `away` target listing vs contract

Reviewer: `opencode-go/hy4-flash` (fresh context), 2026-12-14.
Scope: read-only. No code/ledger edits, no `go test`/`go vet`, no push.

## Verdict

**FAIL — the listing does not meet its contract.**

The Project Director is right in substance: 4 of the 14 lines are not
targets at all. They are tokens of a GNU make `$(error ...)` line that
`ruleTargets` misreads as a rule. The other 10 lines are real literal
rules; the contract sets no count cap, so those are not "too generous".

`away-remaining` is a real phony rule and part of the away contract
(`Makefile:71`, `:96`, `:109`). Keep it unless the contract is changed.

## Blocker

### B1 — `agent`, `has`, `no`, `rule` are invented targets

Root cause: `internal/makefile/makefile.go:675-716` (`ruleTargets`).

- `:686` rejects only `:=` / `::=` assignments; it does not know about
  `?=`, `+=`, `!=`, conditionals or make function calls.
- `:694-698` splits on the first colon in the line. `Makefile:93`:
  `$(error agent '$(agent)' has no cmd_$(agent) rule: define ... =opencode)`
  has a colon in the prose "rule: define", so it is split there.
- `:704-714` emits every LHS field without `$%/` and without a leading
  dot: `agent`, `has`, `no`, `rule`. None is a make rule. `make -pn`
  rejects all four (exit 2), so bare and admission now disagree.
- The same line is re-read by `TargetKnobs` (`:775-839`): the head
  contains those names, and `add()` collects `$(agent)`, so all four
  print `vars: agent=opencode` — exactly the observed output.

This breaks the approved rule "Compatible = literal rule targets, the
same shape admission accepts" (`proposal.md:24`) and the invariant test
`internal/cli/bare_test.go:130-173`, which passes only because its fixture
is a toy Makefile with no `$(error)`/conditional lines.

## Major

### M1 — the sharing test cannot catch B1

`TestBareSharesAdmissionTargetCheck` uses
`mk := "build:\n\t@:\n%.gen:\n\t@:\n"` (`bare_test.go:136`). It never
feeds a non-rule line with a colon to `CompatibleTargets`, so the
"cannot drift" claim (`proposal.md:52-54`) is unproven for real Makefiles.

### M2 — undocumented `away-resume` exception contradicts D46

`internal/cli/bare.go:78-111` forces `model`, `effort`, `max-runtime`
into the vars column, and `:114-129` appends `--timeout <max-runtime>`.
The target's own text references only `$(prompt)`/`$(cmd_$(agent))`;
those three knobs are reached indirectly through `$(prompt)`.
Spec `:152` and D46 (`progress.md:157`) say "only the `?=` knobs that
target actually references" with "no dep following". This special case
is approved behaviour (`progress.md:215-216`) but the bare-invocation
contract was never amended — it is the longest, most generous line in
the output. Document the exception or remove it.

## Minor

- **m1** — `makefile.go:598-605` `specialTargets` is dead: `:708`
  already excludes every dot target, so the `:710` branch can never run.
- **m2** — `ruleTargets` only excludes `:=`/`::=`. A line like
  `X ?= a:b` splits at the colon in the value and emits `X`, `?=`, `a`.
- **m3** — `TargetKnobs` reads only the fixed `Makefile` (`:776`);
  `FileVars` (`:735-765`) scans only the Makefile set, not includes.
  `CompatibleTargets` follows includes. Targets defined in
  `makefile`/`GNUmakefile`/an included `.mk` can be listed with `vars: -`
  even when they reference `?=` knobs. Contract does not say which files
  feed the vars column.
- **m4** — `bare.go:70-72` truncates values to 20 bytes, producing
  `VERSION=v1.0.0-dev$(if $(HAS...`. The contract does not require values
  at all; clarify or avoid cutting mid-token.
- **m5** — bare invocation has no entry in `internal/cli/help.go`
  (only `bareBrief` in `bare.go:23-29`). CLAUDE.md asks for spec + help
  in the same commit when a command changes.

## Proposed contract wording

Replace `away-spec.md:152` first two sentences with:

> Bare invocation (owner, 2026-12-13; openspec away-bare-invocation):
> bare `away` lists the literal, directly schedulable make rules of the
> current directory as one-liner `away add <target>` commands — the
> folder is implied, never printed (D46). A name is listed only when it
> appears as a column-0 rule (`t1 t2: ...`) in the Makefile set or an
> included makefile and `make -pn <name>` accepts it. Assignments
> (`=`, `:=`, `?=`, `+=`, `!=`), conditionals (`ifeq`/`ifneq`/`ifdef`/
> `ifndef`/`else`/`endif`), make function calls (`$(error ...)`,
> `$(warning ...)`, `$(info ...)`), pattern/suffix/special/dot rules,
> and names containing `$`, `%` or `/` are not rules and are never
> listed. Each one-liner carries an aligned vars column naming only
> the `?=` knobs that target actually references (text-only scan of
> the target's own rule lines/recipe: `$(N)`/`${N}` references plus
> target-specific assignments; `-` when none). Documented exception:
> `away-resume` also shows `model`, `effort`, `max-runtime` and appends
> `--timeout <max-runtime>` when those knobs are defined with `?=`.

Rewrite `proposal.md:24` to:

> Compatible = a name with a literal column-0 rule in the Makefile set
> or an included makefile that admission's `make -pn <name>` accepts;
> pattern rules (`%`), suffix rules (`.c.o`), GNU special targets
> (`.PHONY` et al.), dot targets, names containing unexpanded variables,
> assignment lines, conditionals and make function calls are excluded.

Count is deliberately not capped. If the Project Director wants only
user-work targets, that is a new decision, not a bug fix: filtering by
`##` doc comments would leave only `agents-up`, `away-resume` and
`away-remaining` in this repo, which is too restrictive.

## Fix plan

1. Harden `ruleTargets` (`makefile.go:675-716`): reject lines whose
   first token is a directive/function (`ifeq`, `ifdef`, `else`,
   `endif`, `$(error`, `$(warning`, `$(info`, `define`, `endef`);
   reject any assignment operator in the LHS (`?=`, `+=`, `!=`, `=` as
   well as `:=`/`::=`); require each emitted token to match a strict
   rule-name allowlist (letters, digits, `_`, `.`, `-`, `+`, `@`).
   Keep the existing `$%/`/dot exclusions. Do not call `make -pn` per
   candidate — discovery evaluates `$(shell ...)` and the proposal
   chose a text-only scan.
2. Remove the unreachable `specialTargets` branch (`:710`) and map
   (`:598-605`), or restructure so the map is the dot-target check.
3. Minimal tests (no new harness):
   - `makefile_test.go`: `TestRuleTargetsIgnoresNonRuleLines` using the
     real guard line plus `X ?= a:b`; expect no targets.
   - `makefile_test.go`: add the guard line to the fixture in
     `TestCompatibleTargetsFollowsIncludes`; expected list unchanged.
   - `bare_test.go`: add the guard line and `X ?= a:b` to
     `TestBareSharesAdmissionTargetCheck`; assert no `away add agent`,
     `has`, `no`, `rule`, `?=` in output. This test fails on current
     code and passes after step 1.
4. Apply the wording above to spec `:152` and `proposal.md:24`;
   add a bare-invocation line to `help.go` if in-product docs are wanted.
5. Smoke-check bare `away` in the repo root after the fix: expect 10
   real targets, no `agent`/`has`/`no`/`rule`, `away-remaining` kept.
