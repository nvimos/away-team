# Away Team - Agent Roster

Living record of which agents exist, which are in use, and how they perform.
The PM updates it as we go; every spawn in `progress.md`'s delegation log refers to an entry here.

Format (owner, 2026-12-14): plain bullet lists, one dated entry per fact. The previous
table form was dropped; the list form keeps the same information with dates inline and
per-model capability notes in the section for that model.

Rules (owner, 2026-12-12):

- **Retry rule:** free-token allowances are usually per day. When a task failed on
  quota, record the failure date here; the same model may be retried for the same
  task once more than 24 hours have passed.
- **Timeout rule:** every spawned CLI agent runs as a background process with a
  bounded wait; a process that shows no file output and no progress for ~10 minutes
  is stopped and swapped per the board's fallback chain. `ask-gemini` /
  `ask-claude` shims (in `~/.bash_profile.d/ask-ai.fn`) wrap their backends in
  `timeout --foreground` (default 300 s, `$ASK_TIMEOUT` overrides). Vibe headless
  runs get an explicit interrupt-seconds flag so they cannot outlive their slot.
- **Concurrency rule (owner, updated 2026-12-12): 4 slots at a time** (was 3).
  Slots are role-agnostic - any mix of builders, reviewers, and spike agents; the
  PM does not occupy a slot (coordination is not delegated). Vibe instances fill a
  slot like any other agent.

## Agents

### Active now

- 2026-12-12 — PM / integrator (this Vibe session, Mistral): coordination, ledger,
  merges.
- 2026-12-12 ~16:45 — wave-E builder (power/idle/gates) via `vibe -p` (Mistral,
  headless; `VIBE_CWD`, there is NO `--cwd` flag): internal/power + internal/idle
  on PR-io; process e5079e4d32ae-5888155a8507549d59f5755a.
- All other slots idle. Planning-era agents (brief editor, spec repair, planning
  writer) finished 2026-12-12 and are recorded in `progress.md` §4.

### Available (tested, ready to spawn)

- `opencode/muse-ember-1.1-free` (opencode; since 2026-12-12) — strengths:
  strong on operational risk, recovery, testability; produced the crash-recovery
  findings. Watch out: proposes scope cuts (defer UI) that need PM judgment.
  Status (2026-12-14): answered the hello test (ok).
- `opencode/iceman-free` (opencode; since 2026-12-13) — strengths: verifier
  (proven: TASK-329 away.log offset PASS 4/4, TASK-330 logs list PASS 6/6, TASK-331
  header provenance PASS 4/4). Watch out: untested at builder/reviewer tasks.
  Status (2026-12-14): answered the hello test (ok).
- `opencode/flint-v1.1-free` (opencode; since 2026-12-13) — strengths:
  reserved verifier (proven TASK-328; verified prieagen.profile.D PR-tests PASS
  6/6, 2026-12-14). Status (2026-12-14): usable now (owner: flint is the one
  that can be used now); answered the hello test (ok).
- `google/gemini-3.5-flash-lite` (opencode; since 2026-12-12) — strengths:
  completed a spec fold unattended. Watch out: hit a per-minute token quota
  (250k input tokens); weak section retention - dropped sections 12-14.
  Status (2026-12-14): answered the hello test (ok).
- `opencode/mimo-v2.6-flash-free` (opencode; since 2026-12-13) — strengths:
  used as verifier. Watch out: free limit reached 2026-12-13, answered again the
  same evening.
  Status (2026-12-14): answered the hello test (ok).
- `google/gemini-3-flash-preview` (opencode; since 2026-12-13 20:32) — strengths:
  Google Gemini 3 Flash family. Status (2026-12-14): resumed, answered the hello
  test (resume ok).
- `opencode/nemotron-3.5-lightning-free` (opencode; since 2026-12-13 20:35) —
  strengths: enterprise-grade speed for high-volume classification, sentiment
  analysis, and data tagging.
  Status (2026-12-14): resumed, answered the hello test (resume ok).
- `opencode/deepseek-v4.1-flash-free` (opencode; since 2026-12-12) — strengths:
  excels at fast code generation, refactoring, and technical Q&A with low
  latency.
  Status (2026-12-14): resumed, answered the hello test (resume ok).
- `opencode/hy4-flash-free` (opencode; since 2026-12-13) — strengths: balanced
  general-purpose model suited for quick summarization and casual conversational
  queries.
  Status (2026-12-14): answered the hello test (ok).
- `opencode/nemotron-3.5-super-vl-free` (opencode; since 2026-12-13) — strengths:
  multimodal powerhouse capable of dense document parsing, chart interpretation,
  and visual QA.
  Status (2026-12-14): answered the hello test (ok).
- `opencode/subq-savant-1.4-free` (opencode; since 2026-12-13) — strengths:
  specialized in mathematical problem solving, formal logic, and academic-level
  text synthesis.
  Status (2026-12-14): answered the hello test (ok).
- `ask-gemini` shim (aichat; `%APPDATA%/aichat/config.yaml`) — strengths: one-shot
  Q&A / diff review from Git Bash (`ask-gemini "prompt"`, stdin supported).
  Watch out: resolves via `pwsh -command woot`; single-turn, no file tools.
  Status (2026-12-14): answered the hello test (ok) per `roster-events.tsv`.

## Claude subagents (owner, 2026-12-13)

Allowed. Prefer Haiku: the Claude Code PM starts them with its Agent tool,
`model: haiku`, so no separate Claude process is needed. They use the owner's
Claude usage. Same family as a Claude PM, so reviews of the PM's own code still
want a non-Claude model. Status: answered the hello test (ok).

### Suspended (out of credits or quota: do not spawn)

Move an agent here as soon as a spawn fails on credits or quota, and back once a
small test call succeeds. `make agents-up` makes that test call to every agent in
this file and records it in `roster-events.tsv`; a hello shows that the agent
answers, not how much quota it has left.

- 2026-12-13 — `vibe -p` (Vibe CLI headless; `VIBE_CWD`, there is NO `--cwd`
  flag) — HTTP 402 Vibe budget exhausted. Back when the budget resets (date
  unknown).
- 2026-12-13 20:33 — `google/gemini-flash-latest` — daily quota 20/day
  exceeded as fallback stacked-help reviewer (0 output; underlying model
  gemini-3.8-flash); retry in ~12.5h.
  Status (2026-12-14): no answer on the hello test (90 s timeout, no record).

### On call (untested here, from the opencode model list)

- `opencode/seaglass-alpha-free` — model unavailable (hello test failed: model unavailable).
- `opencode/tidepool-alpha-free` — model unavailable (hello test failed: upstream request failed).

### Poor work / do not use

- `google/gemini-flash-latest` (as builder) — Rate-limit stall + wrong working
  directory during the spec-v2 fold; no output after 15 min. Verdict: reviews yes,
  unattended edits no.
- `google/gemini-3.5-flash-lite` (as builder) — Wrote "short-lived tick-all"
  against an explicit long-lived instruction; silently dropped three spec
  sections; LaTeX markup in markdown. Verdict: only with a checklist-style
  verification pass afterwards.

## Free-tier quota incidents

- 2026-12-12 — `google/gemini-flash-latest` — "high demand" retries, task killed.
  Retry allowed: any time (rate limit, not quota).
- 2026-12-12 — `google/gemini-3.5-flash-lite` — input token-per-minute quota
  (250k). Retry allowed: ~1 min, or next day for volume.
- 2026-12-12 — `google/gemini-3-flash-preview` — **daily** request quota
  (20/day) as wave-A reviewer, retry in ~19 h. Retry allowed: 2026-12-13;
  wave-A review swapped to a vibe instance.
- 2026-12-12 — `opencode/deepseek-v4.1-flash-free` — **daily** free limit
  reached at wave-B build start (0 output). Retry allowed: 2026-12-13; wave-B
  re-assigned to a vibe instance.
- 2026-12-13 — `opencode/deepseek-v4.1-flash-free` — free limit reached;
  list-dot and run-logs code reviews got 0 output. Retry allowed: 2026-12-14;
  both moved to muse-ember.
- 2026-12-13 — `opencode/mimo-v2.6-flash-free` — free limit reached, verifier
  got 0 output. Retry allowed: 2026-12-14.
- 2026-12-13 — `vibe -p` — HTTP 402 Vibe budget exhausted. Retry allowed: when
  the budget resets.
- 2026-12-13 — `google/gemini-3-flash-preview` — daily 20/day quota as
  stacked-help reviewer (PID 14508, 0 output; Google retry in ~12.5h). Retry
  allowed: ~2026-12-14 09:00.
- 2026-12-13 — `google/gemini-flash-latest` — daily 20/day quota as fallback
  stacked-help reviewer (PID 17920, 0 output; Google retry in ~12.5h). Retry
  allowed: ~2026-12-14 09:00.
- 2026-12-13 — `opencode/nemotron-3.5-lightning-free` — free usage limit as
  stacked-help verifier (PID 21312, 0 output). Retry allowed: test call before
  reuse.
- 2026-12-13 — `opencode/flint-v1.1-free` — free usage limit mid-verification
  of sched-logs (PID 24308, no verdict; transcript evidence partial). Retry
  allowed: test call before reuse.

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
  and deepseek answered the hello (flint confirmed usable now; the previously
  suspended quota models resumed); seaglass-alpha-free and tidepool-alpha-free
  are still unavailable.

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
- 2026-12-13 20:32 - google/gemini-3-flash-preview - suspend - Daily 20/day quota exceeded as stacked-help reviewer (PID 14508, exit 1, 0 output); Google says retry in ~12.5h.
- 2026-12-13 20:33 - google/gemini-flash-latest - suspend - Daily 20/day quota exceeded as fallback stacked-help reviewer (PID 17920, exit 1, 0 output); Google says retry in ~12.5h.
- 2026-12-13 20:35 - opencode/nemotron-3.5-lightning-free - suspend - Free usage limit reached as stacked-help verifier (PID 21312, exit 1, 0 output).
- 2026-12-13 21:22 - opencode/flint-v1.1-free - suspend - Free usage limit reached mid-verification of sched-logs (PID 24308, exit 1); evidence gathered, no verdict issued.
- 2026-12-13 23:49 - opencode/deepseek-v4.1-flash-free - suspend - free limit reached as prieagen.profile.D PR-tests reviewer (0 output)
- 2026-12-14 00:04 - opencode/flint-v1.1-free - resume - verify spawn PASS (prieagen.profile.D PR-tests, 6/6).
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
