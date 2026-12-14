# Review - PR-resume-params (resumable-agent parameters + `away add` flags) - subq-savant

Reviewer: subq-savant (`opencode-go/subq-savant-1.4-free`), fresh context.
Worktree: `C:\Users\jazzo\ws\nvimos-away-team-resume-params`, branch `PR-resume-params` at `5082db2`.
Range: `4974ac9..5082db2` - `b2ae89c` (model/effort/max-runtime in the template), `feb1420` (bare one-liner timeout before the target), `5082db2` (`away add` options anywhere + trailing one-liner).
Read: the full diff, every touched file, `away-tasks.md` "Resumable-agent parameters", the proposal's "Next task" + review reconciliation, the Project Director rulings, `away-spec.md` sections 3 and 12.

Verification: per the Project Director's instruction received during this review, `go vet` and `go test` were skipped and are not counted as evidence here (an earlier green run in the same session predates that instruction). The findings rest on the diff, code reading, the spec/proposal comparison, and binary probes made before the instruction: the bare listing in the worktree, the `away contract` template through real `make -n` (defaults, `model=`/`effort=`/`max-runtime=` overrides, `agent=typo` guard), and `away add` with flags after the target against a throwaway `LOCALAPPDATA`.

## Deviations from the task

None in behaviour. The bare-listing vars-column extras (`max-runtime=45m`) are beyond the task's Done-when but serve the ruling that the knob is visible and carried as `--timeout`.

## Findings

MINOR `internal/cli/help.go:75` - the level-3 add help still says "flags go before the target", which `5082db2` made false. It is the one user-facing usage text the branch missed (`add.go`'s usage line and `away-spec.md:353` were updated). The old placement still works, so no command breaks; change it to "flags may go before or after the target".

MINOR `internal/cli/add.go:64-67` and `:78-80` - stale doc comments: `addSpec` still explains `StopAtFirstArg` as preserving flags-before-target, and `parseAddArgs` says a flag after the target is an error. Both describe the pre-`5082db2` behaviour.

MINOR `internal/cli/bare_test.go` - `TestBareAwayResumeCarriesTimeoutFlagBeforeTarget` asserts the trailing form; the "BeforeTarget" name is left over from `feb1420` and was superseded by `5082db2`. Rename it.

MINOR `internal/cli/bare.go:114-133` - dead fallback: `knobs` already holds every `?=` `FileVar`, so the `else` loop over `FileVars` can never find anything the map missed; and the non-away-resume `TargetKnobs` probe can never match `max-runtime` because `varRefRe` only accepts `\w+` (no hyphen). Either simplify to the away-resume special case or widen the regex if other targets should carry it.

MINOR `internal/cli/bare.go:80-103` - the vars column surfaces `max-runtime` for away-resume but not `model`/`effort`, although all three are the contract's knobs (`TargetKnobs` cannot see them: hyphen names, and `prompt` is not a rule line). Consider listing the three together.

MINOR `internal/cli/bare.go:122-133` - only `max-runtime ?= ...` is honoured; `max-runtime = 45m` or `:=` silently produces no `--timeout` on the one-liner (the job then takes away's 45m default). Fine if `?=` is the contract spelling, but the limitation is undocumented.

MINOR `internal/cli/bare.go:134-136` - the raw `max-runtime` value is interpolated unquoted into the one-liner; a value with a space (`max-runtime ?= 45 m`) yields an unrunnable suggestion. `away add` would then reject it loudly (exit 2), so it fails safe, but a duration check before printing would be nicer.

MINOR `away-tasks.md:125` / proposal `:108-109` - the pass-through is written as `away add away-resume timeout=45m`, but `timeout=` is not an add flag: it is stored as a make variable and does NOT set the job timeout (`parseAddArgs` maps only `--timeout` to `maxRun`). The branch's template and one-liner correctly use `--timeout` (matching the Director's instruction); reconcile the owner-visible task text, or have `add` warn when a `timeout=` var is passed.

MINOR test gap - no test pins the vars-column `max-runtime=45m` addition, the no-`max-runtime` case (one-liner without `--timeout`), or a `max-runtime` value other than the default. `TestBareAwayResumeCarriesTimeoutFlagBeforeTarget` covers only the happy path.

## Checked against the review prompt

1. Template variables with defaults - `internal/cli/contract.go:30-40` defines `model ?= default`, `effort ?= default`, `max-runtime ?= 45m` and embeds all three in `prompt` (plus `$$(cat away-prompt.md)`); the repo `Makefile:73-80` mirrors it with real values. `contract_test.go` pins the variables and their references.
2. Variables reach recipe and prompt - the recipe expands `$(cmd_$(agent))` -> `$(prompt)`, so all three reach the agent command; `make -n` on the emitted template expands `You are default. Budget at most 45m; effort default. ...` and `model=gpt effort=high max-runtime=90m` override through; `agent=typo` still errors loudly. The template's `cmd_*` lines do not demonstrate mapping `model`/`effort` onto agent flags (the proposal's "so cmd_* can map" is a purpose, not a requirement); the repo Makefile maps `model` for opencode.
3. max-runtime as away `--timeout` at add time - the bare one-liner appends `--timeout <max-runtime>` for `away-resume` (`bare.go:105-136`); `away add` stores it as the job's `max_run` (`add.go:214-226`), the stored value is used on every start, and the D57 45m default applies only when unset. One source of truth: the job record.
4. Bare one-liner carries the per-task timeout - probed in the worktree: `away add away-resume --timeout 45m    vars: agent=opencode max-runtime=45m`; `bare_test.go` pins the trailing form and the absence of the stale before-target form.
5. `away add` recognises its own flags anywhere - `addSpec` dropped `StopAtFirstArg` (only add used it; other commands keep the default permute parser). `TestAddOptionsAnywhere` pins `--timeout`/`--ui` after the target, mixed order, the `=` form, and that `timeout` is not stored as a make var; `TestAddUnknownFlagAfterTargetIsUsage` pins unknown flags; `routing_test.go` flipped the old "flag after target is a var error" case. Binary probe: `away add away-resume --timeout 45m`, `away add all --ui`, `away add all wet=1 --timeout 30m` all accepted, `max_run` 45m/30m, vars without `timeout`. `VAR=value` positionals stay verbatim, and `--` is now a working terminator instead of an invalid var.
6. away stays agent-agnostic - nothing in `away` parses model/effort; only the Makefile and prompt use them.
7. Spec / usage consistency - `away-spec.md:353` now says flags may appear anywhere; the `add.go` usage line dropped "(flags before the target)"; section 3's GNU semantics already allowed it. Only `help.go:75` is stale (finding above).
8. Scope and commits - three commits with `Built by: beam-contributor` + `Co-Authored-By` trailers, worktree clean, nothing pushed. `main` moved on to `a7ed755` (docs plus a gofmt commit in `internal/config`/`internal/sched`), no file overlap with this branch, so a `--no-ff` merge should be clean.

VERDICT: merge
