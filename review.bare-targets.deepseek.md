# Review: bare `away` target listing vs contract (reviewer 2)

Reviewer: opencode-go/deepseek-v4.1-flash (fresh context), 2026-12-14
Scope: bare `away` listing vs `away-spec.md:152`, `away-bare-invocation`
proposal, `internal/makefile/makefile.go`, `internal/cli/bare.go`, CLI help,
tests. No code/ledger edits, no `go test`/`go vet`, no push.

**VERDICT: FAIL — blocker.** The four junk names (`agent`, `has`, `no`,
`rule`) are not make targets at all; they are parser artefacts extracted from
one `$(error ...)` line. Bare `away` prints commands that admission rejects,
contradicting "targets ... away can run" and the contract's "same shape
admission accepts". The remaining listed targets are genuine literal rule
targets under the current contract; whether helpers (`away-remaining`,
`remaining`) should be hidden is a contract question, not a parser bug.

## Evidence

Verified with real make (read-only probe):

- `make -C . -pn agent` -> exit 2 (no rule). Same for `has`, `no`, `rule`.
- `make -C . -pn build` -> exit 0; `make -C . -pn away-remaining` -> exit 0.
- A temp Makefile containing `FOO = a:b` and `target: VAR=1` (no rule for
  `target`): `make -pn target` -> exit 2, while the text scanner would list
  `FOO`, `=`, `a`, and `target` as targets.

## Blockers

### B1. `ruleTargets` turns non-rule make syntax into fake targets

Root cause: `internal/makefile/makefile.go:675-716` (`ruleTargets`) treats any
non-tab, comment-stripped line containing `:` as a rule line, then keeps every
whitespace field on the left of the first `:` except tokens containing `$`,
`%`, `/` or starting with `.`. It does not recognise make directives,
conditional/function-call lines, ordinary assignments with a colon in the
value, or target-specific variable assignments.

In this repo's `Makefile:92-93`:

```make
ifeq ($(strip $(cmd_$(agent))),)
$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=opencode)
```

The first colon on line 93 is the colon after `rule`. Left-hand fields:
`$(error` (dropped: `$`), `agent` (kept), `'$(agent)'` (dropped: `$`), `has`
(kept), `no` (kept), `cmd_$(agent)` (dropped: `$`), `rule` (kept). Exactly
the four junk targets appear. They have no make rules; `away add agent` etc.
would fail admission at `CheckTarget` (`add.go:279-285`, `make -pn` exit 2).

Other false-positive paths in the same function:

- Plain assignment with a colon in the value, e.g. `FOO = a:b` or
  `FOO ?= a:b`: the `assignColon` check only catches `:=`/`::=`
  (`makefile.go:686-693`), so `FOO`, `=`, `a` (or `FOO`, `?=`, `a`) become
  targets. `?=`/`=` tokens are not filtered by the loop at
  `makefile.go:704-714`.
- Target-specific assignment `foo: VAR=1` (`makefile.go:699-702`): the check
  is `strings.HasPrefix(strings.TrimSpace(rhs), "=")`, but `rhs` is
  `" VAR=1"` -> trimmed `"VAR=1"`, so it is treated as a rule even though
  make has no rule for `foo` (verified exit 2).
- Other directives/function lines with a colon (`ifeq (a:b,c:d)`,
  `$(info x:y)`, `$(eval ...)`, `define`, `vpath`, etc.) leak fields the
  same way.
- Also, targets defined only in an inactive `ifeq` branch are listed because
  the scan never evaluates conditionals (see M2).

The existing tests miss all of this: `makefile_test.go:383-425` fixtures use
`VAR := a:b`, pattern/suffix/dot targets, but no `$(error)`/directive,
plain-assignment colon, or target-specific-only line. `bare_test.go:134-173`
(`TestBareSharesAdmissionTargetCheck`) uses a tiny synthetic Makefile with no
such syntax, so it never sees the repo's own failure. Its claim "every target
the bare invocation prints passes admission's target check" is false for
`makefile.go`'s actual output on this repo.

## Majors / contract issues

### M1. "Too generous" policy: phony/helper/internal targets

Current repo output after removing the four parser artefacts would be:
`build`, `install`, `test`, `vet`, `clean`, `test-interactive`, `agents-up`,
`away-resume`, `away-remaining`, `remaining`.

- All ten are real literal rules accepted by `make -pn` and by `away add`.
  Most are `.PHONY` (`Makefile:14,60,66,96,117`). Phony is **not** a valid
  exclusion criterion: excluding `.PHONY` would hide nearly every useful
  target (`build`, `test`, `vet`, `clean`, `away-resume`, ...) and contradicts
  the proposal's "literal rule targets, the same shape admission accepts".
- `away-remaining` and `remaining` are genuine helper/internal targets: the
  first is required by the resume contract and invoked by `away-resume` via
  `$(MAKE) -s away-remaining` (`Makefile:107,109-113`); the second is an alias
  so D37 count seeding finds a literal `remaining:` rule (`Makefile:115-118`).
  They are not parser junk. Under the current contract they are schedulable
  and must be listed; `away add away-remaining` and `away add remaining` are
  valid. If the Project Director wants helper/internal targets hidden, the
  contract needs an explicit exclusion rule or convention (for example an
  ignore convention in the Makefile); do not hardcode repo-specific names or
  guess from `.PHONY`.
- `agent`, `has`, `no`, `rule` are different: not targets in make at all.
  Fixing B1 removes them; no contract relaxation should bless them.

### M2. Contract is ambiguous / under-specified for listing and vars

`away-spec.md:152` says "schedulable make targets" and "Without compatible
targets" but never defines *compatible* there; the definition lives only in
the openspec proposal (`away-bare-invocation/proposal.md:24-27`), which says:

> Compatible = literal rule targets, the same shape admission accepts:
> pattern rules (`%`), suffix rules (`.c.o`), GNU special targets (`.PHONY`
> et al.), dot targets, and names containing unexpanded variables are
> excluded.

Ambiguities/contradictions to resolve:

1. "literal rule targets" vs "the same shape admission accepts": a naive
   colon/token text scan is not the same as targets make resolves/admission
   accepts (B1; conditionals). Either mandate admission parity (filter through
   make's target database/`CheckTarget`) or explicitly define a text-only
   syntactic scan and its limits (conditionals not evaluated, includes
   followed for detection, etc.).
2. Phony/helper targets: nothing says to exclude them; state explicitly that
   `.PHONY` targets are listed (they are schedulable) and whether helper
   targets are listed or excluded by an explicit convention.
3. Path-like targets: `ruleTargets` silently drops names containing `/`
   (`makefile.go:706`) even though those are literal, schedulable targets
   not named in the contract's exclusion list. Either list them or add the
   exclusion to the contract.
4. Vars column contradiction: spec says "only the `?=` knobs that target
   actually references (text-only scan of the target's own rule lines/recipe
   ...)" but `bare.go:78-133` special-cases `away-resume` to show `model`,
   `effort`, `max-runtime` (reached via `$(prompt)`, not direct refs) and
   appends `--timeout <max-runtime>`. Tests pin this special case
   (`bare_test.go:175-272`). The spec must document this exception and the
   `--timeout` flag, or the special case must go.
5. Includes vs vars: `CompatibleTargets` follows includes, but `FileVars`
   and `TargetKnobs` read only root `Makefile` (`makefile.go:735-765,775-839`),
   so included targets get `vars: -` and included `?=` knobs are invisible.
   Spec/proposal do not state this limitation. (Also `TargetKnobs` hardcodes
   `Makefile`, ignoring `GNUmakefile`/`makefile` precedence.)
6. CLI help text (`internal/cli/help.go`, `usage.go`) never mentions the bare
   invocation at all: `helpIntro` only shows `away <target> ...` and
   `away <subcommand>`. Add at least a one-line note if bare behavior is to
   be discoverable from help (contract says full help stays at `-h`).

## Minors

- `ruleTargets` recompiles `regexp.MustCompile("::?=")` per call
  (`makefile.go:686`), and `specialTargets` (`makefile.go:708-711`) is dead:
  the preceding `strings.HasPrefix(t, ".")` already excludes every dot target.
- `TargetKnobs` has known defects: `${N}` inserts an empty name into `seen`
  (`makefile.go:784-789`), and `\w+` cannot see hyphenated knobs such as
  `max-runtime`; prior review S4/S5 still apply.
- `bare.go` truncates values at 20 bytes (`bare.go:70-72,103-105`), which is
  display-only but can split UTF-8 and is not in the spec; `build` shows a
  truncated nested expression `v1.0.0-dev$(if $(HAS...` (raw value, arguably
  noisy but contract says show `?=` knob value).
- The header says "make targets in this folder that away can run:"; with
  B1 fixed this is accurate for normal Makefiles, but for conditional targets
  under a text-only scan it can still overpromise unless M2.1 chooses
  admission parity.

## Proposed contract wording

Replace `away-spec.md:152` bare-invocation paragraph with (choose **A** for
the minimal text-only fix, or **B** if the Director wants exact admission
parity):

> Bare invocation (owner, 2026-12-13; openspec away-bare-invocation): bare
> `away` lists the make targets of the current directory that away can
> schedule as one-liner `away add <target>` commands — the folder is implied,
> never printed (D46). A target is listed only when it is a literal rule
> target: a target name defined by a make rule line in the folder's Makefile
> set (`GNUmakefile`, `makefile`, `Makefile`) or in an included makefile
> reachable via `include` / `-include` / `sinclude` (relative to the project
> dir or absolute; depth-limited to 8 and cycle-safe; missing/unreadable
> includes skipped; glob includes out of scope). Recipe lines, variable
> assignments, target-specific variable lines, make directives/conditionals
> and make function-call lines are not rule lines. Excluded target names:
> pattern rules (`%`), suffix rules, dot/special targets, names containing
> unexpanded variables or path separators, and duplicates. (**A**) The listing
> is a text-only scan: conditional branches are not evaluated, so a target
> defined only in an inactive branch may be listed and is then rejected by
> admission. (**B**) The listing is filtered against make's own target
> database so only targets admission accepts are printed. `.PHONY` targets
> are schedulable and listed; helper targets are listed unless excluded by
> [explicit convention, if adopted].
>
> Each one-liner carries an aligned vars column naming only the `?=` knobs
> that target references (text-only scan of the target's own rule lines and
> recipe in the Makefile-set file holding the rule: `$(N)`/`${N}` references
> plus target-specific assignments; `-` when none). Exception: for
> `away-resume`, any `?=` knobs `model`, `effort`, `max-runtime` are also
> shown, and `--timeout <max-runtime>` is appended when the value parses as a
> duration. Values are truncated for display at 20 bytes with `...`. When the
> store already holds active jobs in this directory, a trailing section lists
> each with its manual-trigger command (`away run <id>    # <target> <vars>`)
> — strictly read-only: the store is opened only when jobs.json already
> exists, so bare `away` never creates state. Without compatible targets it
> prints the brief help instead.

(If A is chosen, keep the vars scan's current root-Makefile limitation either
by implementing includes in `FileVars`/`TargetKnobs` or by wording "the
folder's root Makefile set"; do not claim includes for vars until implemented.)

Also amend the proposal's Compatible bullet to match the chosen A/B wording
and add a line in `help.go` bare-bones/notes: `away` alone lists schedulable
targets in the current folder or prints brief help.

## Recommended fix plan

1. **Fix `ruleTargets` classification (blocker, minimal, keeps bare text-only
   and make-free):**
   - Trim line and reject make directives / function-call lines before
     colon splitting: line starting with `$` (`$(error`, `$(info`, `$(eval`,
     ...) or first word in `ifeq`, `ifneq`, `ifdef`, `ifndef`, `else`,
     `endif`, `define`, `endef`, `include`, `-include`, `sinclude`, `export`,
     `unexport`, `override`, `undefine`, `vpath`, `private`.
   - Reject a candidate rule line if the lhs (before the rule colon) contains
     `=` (covers `FOO = a:b`, `FOO ?= a:b`, `+=`, `!=`, `:=`, `::=`); keep
     the existing `:=` guard or replace with this.
   - Reject target-specific assignment lines: if trimmed rhs matches
     `^(?:export\s+|override\s+|private\s+)*[A-Za-z_][A-Za-z0-9_.-]*\s*(?::=|\+=|\?=|!=|=)`
     return nil (handles `foo: VAR=1`; line `Makefile:73` is skipped as a
     rule line, while lines 100/109 still define both targets).
   - Validate each lhs token as a plausible target name: reject ones
     containing `=`, `:`, `#`, or starting with `-`/`@`/`+`; keep `%`/`$`
     exclusions; decide and document `/` (recommend allowing literal
     path targets or adding `/` to contract exclusions).
   - Clean up: package-level regexes, remove unreachable `specialTargets`
     branch if all dot targets stay excluded.
2. **Optionally (if Director chooses parity B):** validate candidates
   against make's own rule database (single `make -pq` target parse, or
   existing `CheckTarget` with an injected runner seam) so inactive
   conditional targets are not listed. Note trade-off: invokes make at parse
   time (evaluates `$(shell ...)`, documented package caveat) and costs one
   make run; current bare listing is deliberately text-only.
3. **Contract/help update** per proposed wording above (spec line 152,
   proposal Compatible bullet, one-line help mention). If helper hiding is
   wanted, add an explicit convention to the contract and implement it;
   otherwise document that helper targets are listed.
4. **Minimal tests:**
   - `internal/makefile/makefile_test.go`: table-driven
     `TestCompatibleTargetsIgnoresNonRuleSyntax` with a fixture containing
     `FOO = a:b`, `BAR ?= c:d`, `ifeq ...` / `$(error agent '$(agent)' has
     no cmd_$(agent) rule: ...)` / `endif`, `tvar: X=1`, `$(info a:b)`,
     and real targets `real:`, `away-resume`, `away-remaining`; assert exact
     result `["away-remaining","away-resume","real"]` and no `agent`, `has`,
     `no`, `rule`, `FOO`, `tvar`, `=`.
   - `internal/cli/bare_test.go`: extend/add a fixture reproducing the repo's
     `ifeq` + `$(error ...)` lines (with `agent ?= opencode`, `cmd_opencode`,
     and targets `build`, `away-resume`, `away-remaining`, `remaining`);
     assert no junk names appear and that **every** target printed is accepted
     by `makefile.CheckTarget` (real make or existing test make seam) — this
     closes the gap in `TestBareSharesAdmissionTargetCheck`. Add a test for a
     target-specific-only line not being listed.
   - If the contract clarification for `away-resume` vars is adopted, keep
     existing `bare_test.go:175-272` and add assertion that `-`-only vars
     behavior for other targets still matches spec.
   - No test writes `%LOCALAPPDATA%\away`; reuse existing temp/chdir helpers.
