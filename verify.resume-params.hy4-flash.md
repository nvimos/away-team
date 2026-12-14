# Verify — PR-resume-params (resumable-agent parameters + `away add` flags)

Verifier: `opencode-go/hy4-flash` (fresh context).
Worktree: `C:\Users\jazzo\ws\nvimos-away-team-resume-params`, branch `PR-resume-params` at `5082db2` (base `main` `4974ac9`).
Report written into main checkout `C:\Users\jazzo\ws\nvimos-away-team` (not the worktree).

Method: behaviour probed as a user with a binary built in the worktree
(`go build -o away-verify.exe ./cmd/away`) and a throwaway `LOCALAPPDATA`
(`C:\Users\jazzo\AppData\Local\Temp\away-verify-hy4\localappdataN`) — the real state dir was never touched.
`go test` / `go vet` were **not** run (Project Director paused them). `go build` and real `make -n` were used.
No code or shared ledger files were edited; the built binary was removed afterwards and the worktree is clean.
Exit codes were captured from `$LASTEXITCODE`.

## Check 1 — contract template variables/defaults/overrides/unknown agent — PASS

`away contract` prints the three labelled parts; the Makefile part carries:

```
model ?= default
effort ?= default
max-runtime ?= 45m
prompt = You are $(model). Budget at most $(max-runtime); effort $(effort). Wrap up before the limit. $$(cat away-prompt.md)
cmd_claude = claude -p "$(prompt)" --permission-mode acceptEdits
```

The Makefile part was extracted verbatim into a probe folder (plus `away-prompt.md`, `away-tasks.md`) and `make -n away-resume` was run with real GNU Make 4.4.1:

- Defaults: `make -n away-resume` → exit 0, output
  `(claude -p "You are default. Budget at most 45m; effort default. Wrap up before the limit. $(cat away-prompt.md)" --permission-mode acceptEdits || true)`
  — all three variables reach the recipe and the prompt.
- Overrides: `make -n away-resume model=gpt effort=high max-runtime=90m` → exit 0, output
  `(claude -p "You are gpt. Budget at most 90m; effort high. Wrap up before the limit. $(cat away-prompt.md)" ...)` — all three override through.
- Unknown agent guard: `make -n away-resume agent=typo` → exit 2, error
  `Makefile:28: *** agent 'typo' has no cmd_typo rule: define cmd_typo or use agent=claude|vibe|grok.  Stop.`

## Check 2 — bare one-liner + vars column — PASS

Bare `away` run inside the folder holding the emitted template Makefile:

```
make targets in this folder that away can run:
  away add agent                        vars: agent=claude
  away add away-remaining               vars: -
  away add away-resume --timeout 45m    vars: agent=claude max-runtime=45m
  away add has                          vars: agent=claude
  away add no                           vars: agent=claude
  away add rule                         vars: agent=claude
```

- `away-resume` is listed with the trailing one-liner `away add away-resume --timeout 45m` — PASS.
- Its vars column includes `max-runtime=45m` — PASS.
- `away-remaining` (no `max-runtime`) is listed as `away add away-remaining` with `vars: -`, i.e. no `--timeout` — PASS.
- Exact printed one-liner run end-to-end (`away add away-resume --timeout 45m`, fresh throwaway `LOCALAPPDATA`) → `accepted ... (away-resume)`, exit 0, job `max_run` `45m` — PASS.
- Per-task value honoured: with `max-runtime ?= 90m` the bare listing prints `away add away-resume --timeout 90m   vars: max-runtime=90m`; adding it stores `max_run` `1h30m` — PASS.

Observation (not a FAIL, pre-existing and unrelated to this branch): the template's
`$(error agent '...' has no cmd_$(agent) rule: ...)` line is text-parsed as a rule because of its
`rule:` colon, so `agent`, `has`, `no`, `rule` appear as extra bare-listed targets. The `away-resume`
one-liner/vars assertions are unaffected.

## Check 3 — `away add` flags anywhere — PASS

Controlled probe folder with literal `all`, `away-resume`, `away-remaining` rules; throwaway `LOCALAPPDATA`.
All commands run from that folder; jobs.json read afterwards.

| Command | Exit | Observed |
|---|---|---|
| `away add away-resume --timeout 45m wet=1` (flags after target) | 0 | `accepted ... (away-resume)`; job `max_run` `45m`, `vars: {"wet":"1"}` |
| `away add all --ui` | 0 | job `ui: true` |
| `away add all wet=1 --timeout 30m` (mixed order) | 0 | job `max_run` `30m`, `vars: {"wet":"1"}` |
| `away add all wet=1 --wat` (unknown flag after target) | 2 | `away add: --wat: unknown option` + usage line; no job created |

- Flags after the target and mixed order are accepted — PASS.
- `--timeout` maps to job `max_run` (45m/30m) and is **not** stored as a make var — PASS.
- `wet=1` is stored verbatim as a make var — PASS.
- Unknown flag after the target exits 2 — PASS.

Relevant jobs.json records (trimmed):

```json
{ "target": "away-resume", "vars": { "wet": "1" }, "ui": false, "max_run": "45m", "state": "active", "last_count": 1 }
{ "target": "all", "vars": {}, "ui": true, "max_run": "45m", "state": "active" }
{ "target": "all", "vars": { "wet": "1" }, "ui": false, "max_run": "30m", "state": "active" }
```

## Check 4 — away stays agent-agnostic — PASS

- `away add all model=opencode-go/muse-ember-1.1-free effort=high` → exit 0; job stores
  `vars: {"effort":"high","model":"opencode-go/muse-ember-1.1-free"}` verbatim. away neither validates nor interprets their values.
- Source search over all `.go` files: `model` / `effort` appear only as literal text inside the
  `away contract` template (Makefile comment + `prompt` line) and in tests. No Go code parses or branches on
  `model` or `effort`; they are generic `VAR=value` pairs passed through to make.
- (`max-runtime` is the one knob away does treat specially, solely to surface `--timeout` on the
  `away-resume` one-liner and to set `max_run`; that is the intended per-task timeout, not model/effort interpretation.)

## Summary

| Check | Result |
|---|---|
| 1. contract variables/defaults/overrides/unknown agent | PASS |
| 2. bare one-liner + vars column (default and non-default `max-runtime`) | PASS |
| 3. `away add` flags anywhere, `max_run`, no `timeout` var, unknown flag exit 2 | PASS |
| 4. agent-agnostic (model/effort untouched) | PASS |

No FAIL. Deviations: none affecting the checks. The stale user-facing/doc-comment text and bare-list
quirks noted in the review are MINOR and do not break behaviour; the `$(error ... rule:)` extra-target
observation above is informational and pre-existing.
