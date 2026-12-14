# Away Team - Agent Roster

Living record of which agents exist, which are in use, and how they perform.
The PM updates it as we go; every spawn in `progress.md`'s delegation log refers to an entry here.

Format (OP, 2026-12-14): plain bullet lists, one dated entry per fact. The previous
table form was dropped; the list form keeps the same information with dates inline and
per-model capability notes in the section for that model.

Rules:

- **Provider rule (OP, 2026-12-14, D58):** spawns use only `opencode-go/*` models
  (paid OpenCode Go subscription). No direct other providers (`deepseek/*`,
  `google/*`, `xai/*`, `github-copilot/*`) and no free-tier `opencode/*` models.
  The `-free` suffixes in model names are tier labels, not capability judgments.
- **Role rule (OP, 2026-12-14, D58):** the strengths list guides role choice —
  only strong builders build; review, second-opinion and reflection work rotates
  among capable models, never one model or one family. Some randomness is wanted
  until the rotation is refined later.
- **Retry rule (owner, 2026-12-12; historical):** free-token allowances were
  per-day; a quota failure was recorded with its date and retriable after 24 h.
  Kept in the transcript as history; no longer gates spawns under D58.
- **Timeout rule:** every spawned CLI agent runs as a background process with a
  bounded wait; a process that shows no file output and no progress for ~10 minutes
  is stopped and swapped per the board's fallback chain. `ask-gemini` /
  `ask-claude` shims (in `~/.bash_profile.d/ask-ai.fn`) wrap their backends in
  `timeout --foreground` (default 300 s, `$ASK_TIMEOUT` overrides).
- **Concurrency rule (owner, updated 2026-12-12): 4 slots at a time** (was 3).
  Slots are role-agnostic - any mix of builders, reviewers, and spike agents; the
  PM does not occupy a slot. Vibe headless runs are retired (Vibe budget exhausted).

## Agents

### Active now

- 2026-12-12 — PM / integrator (this Vibe session, Mistral): coordination, ledger,
  merges.
- 2026-12-12 ~16:45 — wave-E builder (power/idle/gates) via `vibe -p` (Mistral,
  headless): internal/power + internal/idle on PR-io; process
  e5079e4d32ae-5888155a8507549d59f5755a. Historical lane, now complete.
- All other slots idle. Planning-era agents (brief editor, spec repair, planning
  writer) finished 2026-12-12 and are recorded in `progress.md` §4.

### Available — OpenCode Go models (paid; D58)

Capability notes come from `~/Notez26/roster-free.strengths.txt` where a model is
described there; the rest are rotation candidates whose strengths are not yet recorded.

- `opencode-go/muse-ember-1.1-free` — builder/fixer first: operational risk,
  recovery, testability (proven across the build waves); strengths file: narrative,
  brainstorming, tone matching. Watch out: proposes scope cuts that need PM judgment.
- `opencode-go/subq-savant-1.4-free` — reviewer: mathematical problem solving,
  formal logic, academic-level synthesis (strengths file); proven reviewer on
  TASK-329/330/331.
- `opencode-go/iceman-contributor-free` — verifier: robust instruction-following
  and edge-case handling in constrained environments (strengths file); proven
  verifier on TASK-329/330/331.
- `opencode-go/deepseek-v4.1-flash` — fast code generation, refactoring, technical
  Q&A with low latency (strengths file). Use via OpenCode Go only; never the
  direct `deepseek/*` provider (D58).
- `opencode-go/deepseek-v4-pro` — DeepSeek Pro via OpenCode Go; strengths not yet
  recorded; rotation candidate for second opinions.
- `opencode-go/mimo-v2.6-flash` — high-throughput multilingual translation and
  rapid text transformation (strengths file).
- `opencode-go/mimo-v2.6-pro` — Mimo Pro via OpenCode Go; strengths not yet
  recorded; rotation candidate.
- `opencode-go/hy4-flash` — balanced general-purpose: quick summarization and
  casual conversation (strengths file).
- `opencode-go/hy4` — Hy4 via OpenCode Go; strengths not yet recorded; rotation
  candidate.
- `opencode-go/glm-5.4` — rotation candidate; strengths not yet recorded.
- `opencode-go/glm-5.3-flash` — rotation candidate; strengths not yet recorded.
- `opencode-go/qwen4-max` — rotation candidate; strengths not yet recorded.
- `opencode-go/qwen3.8-flash` — rotation candidate; strengths not yet recorded.
- `opencode-go/qwen3.7-plus` — rotation candidate; strengths not yet recorded.
- `opencode-go/kimi-k3.1-pro` — rotation candidate; strengths not yet recorded.
- `opencode-go/kimi-k3` — rotation candidate; strengths not yet recorded.
- `opencode-go/minimax-m4` — rotation candidate; strengths not yet recorded.
- `opencode-go/minimax-m3.1-flash` — rotation candidate; strengths not yet recorded.
- `opencode-go/step-5` — rotation candidate; strengths not yet recorded.
- `opencode-go/beam-contributor` — rotation candidate; strengths not yet recorded.
- `opencode-go/longcat-2.5` — rotation candidate; strengths not yet recorded.
- `opencode-go/gemini-4-argon` — rotation candidate; strengths not yet recorded.
- `opencode-go/grok-4.7` — rotation candidate; strengths not yet recorded.
- `opencode-go/gpt-6-luna` — rotation candidate; strengths not yet recorded.
- `opencode-go/muse-spark-1.3-contributor` — rotation candidate; strengths not
  yet recorded.
- `opencode-go/claude-haiku-5-5` — ranked down: one-shot helper; same family as
  the Claude PM, so its reviews share the PM's blind spots.

## Claude subagents (owner, 2026-12-13; ranked down 2026-12-14)

Allowed but ranked down (OP, 2026-12-14): prefer a full CLI agent for build, review
and verification. Claude subagents use the PC's Claude usage and are the same family
as a Claude PM, so reviews of the PM's own code need a non-Claude model. One-shot
helper only, not a lane owner.

### Ranked down — one-shot helpers (OP, 2026-12-14)

- `ask-gemini` shim (aichat; `%APPDATA%/aichat/config.yaml`) — one-shot Q&A / diff
  review from Git Bash; single-turn, no file tools, flaky (aichat not found from
  pwsh). Ranked down: not for build/review lanes.
- `ask-claude` shim (claude print mode) — one-shot Q&A from Git Bash; same
  single-turn limits. Ranked down.

### Suspended (historical — no longer gates spawns under D58)

Quota failures stayed here as a record; with the paid subscription they are not a
do-not-spawn ruling.

- 2026-12-13 — `vibe -p` — HTTP 402 Vibe budget exhausted; Vibe route retired.
- 2026-12-13 20:32 — `google/gemini-3-flash-preview` — daily quota 20/day as
  stacked-help reviewer; direct google provider no longer used (D58).
- 2026-12-13 20:33 — `google/gemini-flash-latest` — daily quota 20/day; also in
  Poor work below.
- 2026-12-13 20:35 — `opencode/nemotron-3.5-lightning-free` — free usage limit as
  stacked-help verifier.
- 2026-12-13 23:49 — `opencode/deepseek-v4.1-flash-free` — free limit as
  prieagen.profile.D PR-tests reviewer.

### On call (historical free-tier; not spawned under D58)

- `opencode/seaglass-alpha-free` — model unavailable.
- `opencode/tidepool-alpha-free` — model unavailable.

### Poor work / do not use

- `google/gemini-flash-latest` (as builder) — Rate-limit stall + wrong working
  directory during the spec-v2 fold; no output after 15 min. Verdict: reviews yes,
  unattended edits no.
- `google/gemini-3.5-flash-lite` (as builder) — Wrote "short-lived tick-all"
  against an explicit long-lived instruction; silently dropped three spec
  sections; LaTeX markup in markdown. Verdict: only with a checklist-style
  verification pass afterwards.

## Strengths source

- `~/Notez26/roster-free.strengths.txt` — per-model sections for the strength
  descriptions (deepseek, flint, hy4, iceman, mimo, muse, nemotron-lightning,
  nemotron-super, subq, tidepool). The list influences role choice but does not
  pin a model to one role forever; rotation is wanted (D58).

## Free-tier quota incidents (history)

- 2026-12-12 — `google/gemini-flash-latest` — "high demand" retries, task killed.
- 2026-12-12 — `google/gemini-3.5-flash-lite` — input token-per-minute quota (250k).
- 2026-12-12 — `google/gemini-3-flash-preview` — daily request quota (20/day) as wave-A reviewer.
- 2026-12-12 — `opencode/deepseek-v4.1-flash-free` — daily free limit at wave-B build start.
- 2026-12-13 — `opencode/deepseek-v4.1-flash-free` — free limit; list-dot and run-logs reviews got 0 output.
- 2026-12-13 — `opencode/mimo-v2.6-flash-free` — free limit; verifier got 0 output.
- 2026-12-13 — `vibe -p` — HTTP 402 Vibe budget exhausted.
- 2026-12-13 — `google/gemini-3-flash-preview` — daily 20/day quota as stacked-help reviewer (PID 14508).
- 2026-12-13 — `google/gemini-flash-latest` — daily 20/day quota as fallback stacked-help reviewer (PID 17920).
- 2026-12-13 — `opencode/nemotron-3.5-lightning-free` — free usage limit as stacked-help verifier (PID 21312).
- 2026-12-13 — `opencode/flint-v1.1-free` — free usage limit mid-verification of sched-logs (PID 24308).
- 2026-12-14 — `opencode/flint-v1.1-free` — free usage limit again, PR-cap-45m builder spawn (PID 20556); superseded by D58, that lane respawns on `opencode-go`.

## Evaluation notes (append as we go)

- 2026-12-12 - build waves A-D: vibe (Mistral headless) builders are fast and
  spec-faithful but shipped real defects each wave (kill-watcher leak, unwired
  stdin, partial cancel) that muse-ember reviews caught - cross-model review is
  load-bearing, keep the pairing every wave.
- 2026-12-12 - muse-ember-1.1-free as fixer: excellent (exec F1-F8, cli
  F1-F5 all fixed with tests); but the vibe wave-D builder slipped twice on
  the no-perl/no-heredoc rule despite the instruction - watch this on all vibe
  spawns, restate the rule at the end of prompts too.
- 2026-12-12 - spec-review round: DeepSeek > Mistral > Gemini 3 Flash on
  Windows-API depth; the two blockers that mattered (count source, task XML)
  came from DeepSeek.
- 2026-12-12 - brief-review round: Muse Ember found the failure-recovery class
  (crash markers, stale locks, corrupt store); Gemini Flash Latest found the
  process/structure class (freeze interfaces, lock scope); Sonnet 5.5 (one-off,
  not on opencode) found the only real spec bugs. Cross-model review is worth
  more than a second pass by one model.
- 2026-12-13 - owner directive: prioritize muse-ember for building and
  everything else; flint-v1.1-free (proven verifier on TASK-328) is reserved
  for verifying.
- 2026-12-14 - hello test round: flint, muse-ember, iceman, mimo, gemini-3.5,
  hy4, nemotron-3.5-super, subq, gemini-3-flash-preview, nemotron-3.5-lightning
  and deepseek answered the hello; seaglass-alpha-free and tidepool-alpha-free
  are still unavailable.
- 2026-12-14 - OP ruling (D58): paid OpenCode Go subscription removes the
  free-tier constraint — only `opencode-go/*` models, no direct other providers;
  strengths list guides roles (strong builders build), review/reflection rotates
  among models, and Claude/ask-gemini are ranked down as one-shot helpers.

## Transcript (dated log)

- 2026-12-12 - google/gemini-flash-latest - suspend - "high demand" rate limit, task killed
- 2026-12-12 - google/gemini-3.5-flash-lite - suspend - 250k input tokens per minute
- 2026-12-12 - google/gemini-3-flash-preview - suspend - daily request quota (20/day), retry in ~19 h
- 2026-12-12 - opencode/deepseek-v4.1-flash-free - suspend - daily free limit
- 2026-12-13 ~13:50 - opencode/deepseek-v4.1-flash-free - suspend - free limit reached
- 2026-12-13 ~14:00 - opencode/mimo-v2.6-flash-free - suspend - free limit reached
- 2026-12-13 14:17 - vibe - suspend - HTTP 402 Vibe budget exhausted
- 2026-12-13 ~14:30 - google/gemini-3-flash-preview - suspend - 5 requests per minute
- 2026-12-13 ~14:31 - opencode/muse-ember-1.1-free - ok - test call
- 2026-12-13 ~14:31 - google/gemini-3.5-flash-lite - ok - test call
- 2026-12-13 ~14:31 - google/gemini-flash-latest - ok - test call
- 2026-12-13 ~14:31 - opencode/nemotron-3.5-lightning-free - ok - test call
- 2026-12-13 ~14:31 - opencode/hy4-flash-free - suspend - free limit reached on test call
- 2026-12-13 ~14:45 - google/gemini-flash-latest - suspend - 20 requests per day (model gemini-3.8-flash), retry in 18h19m
- 2026-12-13 20:08 - opencode/muse-ember-1.1-free - ok - test call
- 2026-12-13 20:08 - google/gemini-3-flash-preview - ok - test call
- 2026-12-13 20:09 - opencode/gemini-3.5-flash-lite - ok - test call
- 2026-12-13 20:09 - claude/haiku - ok - test call
- 2026-12-13 20:09 - opencode/deepseek-v4.1-flash-free - resume - test call
- 2026-12-13 20:09 - opencode/mimo-v2.6-flash-free - resume - test call
- 2026-12-13 20:09 - vibe - suspend - Vibe budget exhausted.
- 2026-12-13 20:09 - opencode/hy4-flash-free - resume - test call
- 2026-12-13 20:09 - opencode/nemotron-3.5-lightning-free - ok - test call
- 2026-12-13 20:09 - opencode/flint-v1.1-free - ok - test call
- 2026-12-13 20:09 - opencode/nemotron-3.5-super-vl-free - ok - test call
- 2026-12-13 20:09 - opencode/subq-savant-1.4-free - ok - test call
- 2026-12-13 20:09 - opencode/iceman-free - ok - test call
- 2026-12-13 20:10 - google/gemini-flash-latest - ok - test call
- 2026-12-13 20:10 - google/gemini-3.5-flash-lite - ok - test call
- 2026-12-13 20:10 - google/gemini-3-flash-preview - ok - test call
- 2026-12-13 20:11 - google/gemini-flash-latest - ok - test call
- 2026-12-13 20:11 - opencode/muse-ember-1.1-free - ok - test call
- 2026-12-13 20:32 - google/gemini-3-flash-preview - suspend - Daily 20/day quota exceeded as stacked-help reviewer (PID 14508)
- 2026-12-13 20:33 - google/gemini-flash-latest - suspend - Daily 20/day quota exceeded as fallback stacked-help reviewer (PID 17920)
- 2026-12-13 20:35 - opencode/nemotron-3.5-lightning-free - suspend - Free usage limit as stacked-help verifier (PID 21312)
- 2026-12-13 21:22 - opencode/flint-v1.1-free - suspend - Free usage limit mid-verification of sched-logs (PID 24308)
- 2026-12-13 23:49 - opencode/deepseek-v4.1-flash-free - suspend - free limit as prieagen.profile.D PR-tests reviewer
- 2026-12-14 00:04 - opencode/flint-v1.1-free - resume - verify spawn PASS (prieagen.profile.D PR-tests, 6/6)
- 2026-12-14 09:37 - ask-gemini - ok - test call
- 2026-12-14 09:37 - opencode/muse-ember-1.1-free - ok - test call
- 2026-12-14 09:37 - opencode/flint-v1.1-free - ok - test call
- 2026-12-14 09:37 - opencode/iceman-free - ok - test call
- 2026-12-14 09:37 - opencode/mimo-v2.6-flash-free - ok - test call
- 2026-12-14 09:37 - google/gemini-3.5-flash-lite - ok - test call
- 2026-12-14 09:37 - google/gemini-3-flash-preview - resume - test call
- 2026-12-14 09:37 - claude/haiku - ok - test call
- 2026-12-14 09:37 - opencode/nemotron-3.5-lightning-free - resume - test call
- 2026-12-14 09:37 - opencode/deepseek-v4.1-flash-free - resume - test call
- 2026-12-14 09:37 - vibe - suspend - Vibe budget exhausted.
- 2026-12-14 09:37 - opencode/hy4-flash-free - ok - test call
- 2026-12-14 09:37 - opencode/nemotron-3.5-super-vl-free - ok - test call
- 2026-12-14 09:38 - opencode/subq-savant-1.4-free - ok - test call
- 2026-12-14 09:40 - opencode/muse-ember-1.1-free - ok - test call
- 2026-12-14 09:40 - opencode/iceman-free - ok - test call
- 2026-12-14 09:40 - opencode/flint-v1.1-free - ok - test call
- 2026-12-14 09:40 - google/gemini-3.5-flash-lite - ok - test call
- 2026-12-14 09:40 - google/gemini-3-flash-preview - ok - test call
- 2026-12-14 09:40 - opencode/mimo-v2.6-flash-free - ok - test call
- 2026-12-14 09:40 - opencode/nemotron-3.5-lightning-free - ok - test call
- 2026-12-14 09:40 - claude/haiku - ok - test call
- 2026-12-14 09:40 - opencode/deepseek-v4.1-flash-free - ok - test call
- 2026-12-14 09:40 - opencode/hy4-flash-free - ok - test call
- 2026-12-14 09:40 - vibe - suspend - Vibe budget exhausted.
- 2026-12-14 09:40 - opencode/nemotron-3.5-super-vl-free - ok - test call
- 2026-12-14 09:40 - opencode/subq-savant-1.4-free - ok - test call
- 2026-12-14 ~11:46 - opencode/flint-v1.1-free - fail - free usage limit on PR-cap-45m builder spawn (PID 20556); worktree clean
- 2026-12-14 - OP - rule - paid OpenCode Go subscription: only `opencode-go/*` models, no direct other providers, no free tier (D58)
- 2026-12-14 - OP - rule - strengths list guides roles; strong builders build; review/reflection rotates among capable models; Claude/ask-gemini ranked down (D58)
