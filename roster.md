# Away Team — Agent Roster

Living record of which agents exist, which are in use, and how they perform.
The PM updates it as we go; every spawn in `progress.md`'s delegation log refers to a row here.

**Retry rule (owner, 2026-12-12):** free-token allowances are usually per day. When a task failed
on quota, record the failure date here; the same model may be retried for the same task once more
than 24 hours have passed.

**Timeout rule:** every spawned CLI agent runs as a background process with a bounded wait; a
process that shows no file output and no progress for ~10 minutes is stopped and swapped per the
board's fallback chain. `ask-gemini` / `ask-claude` shims (in `~/.bash_profile.d/ask-ai.fn`) wrap
their backends in `timeout --foreground` (default 300 s, `$ASK_TIMEOUT` overrides). Vibe headless
runs get an explicit interrupt-seconds flag so they cannot outlive their slot.

**Concurrency rule (owner, updated 2026-12-12): 4 slots at a time** (was 3). Slots are
role-agnostic — any mix of builders, reviewers, and spike agents; the PM does not occupy a slot
(coordination is not delegated). Vibe instances fill a slot like any other agent.

---

## Active now

| Agent | Backend | Since | On |
|---|---|---|---|
| PM / integrator | this Vibe session (Mistral) | 2026-12-12 | coordination, ledger, merges |
| wave-E builder (power/idle/gates) | `vibe -p` (Mistral, headless) | 2026-12-12 ~16:45 | internal/power + internal/idle on PR-io, process-e5079e4d32ae-5888155a8507549d59f5755f |

All other slots idle. Planning-era agents (brief editor, spec repair, planning writer)
finished 2026-12-12 and are recorded in `progress.md` §4.

## Available (tested, ready to spawn)

| Agent | Backend | Strengths | Watch out |
|---|---|---|---|
| `opencode/muse-ember-1.1-free` | opencode | strong on operational risk, recovery, testability; produced the crash-recovery findings | proposes scope cuts (defer UI) that need PM judgment |
| `opencode/iceman-free` | opencode | verifier (proven: TASK-329 away.log offset PASS 4/4, 2026-12-13) | untested at builder/reviewer tasks; flint remains reserved verifier when alive |
| `google/gemini-3.5-flash-lite` | opencode | completed a spec fold unattended | hit a per-minute token quota (250k input tokens); weak section retention — dropped sections 12–14 |
| `opencode/deepseek-v4.1-flash-free` | opencode | best Windows/Go reviews so far | free limit reached 2026-12-13, answered again the same evening |
| `opencode/mimo-v2.6-flash-free` | opencode | used as verifier | free limit reached 2026-12-13, answered again the same evening |
| `ask-gemini` shim | aichat (gemini, `%APPDATA%/aichat/config.yaml`) | one-shot Q&A / diff review from Git Bash (`ask-gemini "prompt"`, stdin supported) | DOWN 2026-12-13: `aichat` not found from pwsh either; the aichat binary is not on the Git Bash PATH — resolves via `pwsh -command woot`; single-turn, no file tools |
| `ask-claude` shim | claude print mode | one-shot Q&A from Git Bash | same single-turn limits |

## Claude subagents (owner, 2026-12-13)

Allowed. Prefer Haiku: the Claude Code PM starts them with its Agent tool,
`model: haiku`, so no separate Claude process is needed. They use the owner's
Claude usage. Same family as a Claude PM, so reviews of the PM's own code still
want a non-Claude model.

## Suspended (out of credits or quota: do not spawn)

Move an agent here as soon as a spawn fails on credits or quota, and back once a
small test call succeeds after the retry date. `make agents-up` makes that test
call to every agent in this file and records it in `roster-events.tsv`; a hello
shows that the agent answers, not how much quota it has left.

| Agent | Backend | Since | Why | Back when |
|---|---|---|---|---|
| `vibe -p` (another Vibe instance, default model; working directory via `VIBE_CWD`, there is NO `--cwd` flag) | Vibe CLI headless | 2026-12-13 | HTTP 402 Vibe budget exhausted | the budget resets (date unknown) |
| `google/gemini-3-flash-preview` | opencode | 2026-12-13 20:32 | daily quota 20/day exceeded as stacked-help reviewer (0 output); retry in ~12.5h per Google message | ~2026-12-14 09:00 |
| `google/gemini-flash-latest` | opencode | 2026-12-13 20:33 | daily quota 20/day exceeded as fallback stacked-help reviewer (0 output; underlying model gemini-3.8-flash); retry in ~12.5h per Google message | ~2026-12-14 09:00 |
| `opencode/nemotron-3.5-lightning-free` | opencode | 2026-12-13 20:35 | free usage limit reached as stacked-help verifier (0 output; hello-test ok at 20:09 did not predict task quota) | unknown — test call before reuse |
| `opencode/flint-v1.1-free` | opencode | 2026-12-13 21:22 | free usage limit reached mid-verification of sched-logs (evidence gathered, no verdict issued); was the reserved verifier per owner directive (proven TASK-328 PASS 7/7 earlier same day) | unknown — test call before reuse |

## On call (untested here, from the opencode model list)

`opencode/hy4-flash-free`,
`opencode/nemotron-3.5-super-vl-free`,
`opencode/seaglass-alpha-free`, `opencode/subq-savant-1.4-free`, `opencode/tidepool-alpha-free`. Assign as fallback-3 in the board's chains; move up after a first good run.
All answered a hello on 2026-12-13 except `seaglass-alpha-free` and `tidepool-alpha-free`
(model unavailable).

## Poor work / do not use

| Agent | What went wrong | Verdict |
|---|---|---|
| `google/gemini-flash-latest` (as builder) | Rate-limit stall + wrong working directory during the spec-v2 fold; no output after 15 min | Reviews yes, unattended edits no |
| `google/gemini-3.5-flash-lite` (as builder) | Wrote "short-lived tick-all" against an explicit long-lived instruction; silently dropped three spec sections; LaTeX markup in markdown | Only with a checklist-style verification pass afterwards |

## Free-tier quota incidents

| Date | Agent | Error | Retry allowed |
|---|---|---|---|
| 2026-12-12 | `google/gemini-flash-latest` | "high demand" retries, task killed | any time (rate limit, not quota) |
| 2026-12-12 | `google/gemini-3.5-flash-lite` | input token-per-minute quota (250k) | ~1 min, or next day for volume |
| 2026-12-12 | `google/gemini-3-flash-preview` | **daily** request quota (20/day) as wave-A reviewer, retry in ~19 h | 2026-12-13; wave-A review swapped to a vibe instance |
| 2026-12-12 | `opencode/deepseek-v4.1-flash-free` | **daily** free limit reached at wave-B build start (0 output) | 2026-12-13; wave-B re-assigned to a vibe instance |
| 2026-12-13 | `opencode/deepseek-v4.1-flash-free` | free limit reached; list-dot and run-logs code reviews got 0 output | 2026-12-14; both moved to muse-ember |
| 2026-12-13 | `opencode/mimo-v2.6-flash-free` | free limit reached, verifier got 0 output | 2026-12-14 |
| 2026-12-13 | `vibe -p` | HTTP 402 Vibe budget exhausted | when the budget resets |
| 2026-12-13 | `google/gemini-3-flash-preview` | daily 20/day quota as stacked-help reviewer (PID 14508, 0 output; Google retry in ~12.5h) | ~2026-12-14 09:00 |
| 2026-12-13 | `google/gemini-flash-latest` | daily 20/day quota as fallback stacked-help reviewer (PID 17920, 0 output; Google retry in ~12.5h) | ~2026-12-14 09:00 |
| 2026-12-13 | `opencode/nemotron-3.5-lightning-free` | free usage limit as stacked-help verifier (PID 21312, 0 output) | test call before reuse |
| 2026-12-13 | `opencode/flint-v1.1-free` | free usage limit mid-verification of sched-logs (PID 24308, no verdict; transcript evidence partial) | test call before reuse |

## Evaluation notes (append as we go)

- 2026-12-12 — build waves A–D: vibe (Mistral headless) builders are fast and spec-faithful but
  shipped real defects each wave (kill-watcher leak, unwired stdin, partial cancel) that muse-ember
  reviews caught — cross-model review is load-bearing, keep the pairing every wave.
- 2026-12-12 — muse-ember-1.1-free as fixer: excellent (exec F1–F8, cli F1–F5 all fixed with tests);
  but the vibe wave-D builder slipped twice on the no-perl/no-heredoc rule despite the instruction —
  watch this on all vibe spawns, restate the rule at the end of prompts too.

- 2026-12-12 — spec-review round: DeepSeek > Mistral > Gemini 3 Flash on Windows-API depth; the
  two blockers that mattered (count source, task XML) came from DeepSeek.
- 2026-12-12 — brief-review round: Muse Ember found the failure-recovery class (crash markers,
  stale locks, corrupt store); Gemini Flash Latest found the process/structure class (freeze
  interfaces, lock scope); Sonnet 5.5 (one-off, not on opencode) found the only real spec bugs.
  Cross-model review is worth more than a second pass by one model.
- 2026-12-13 — owner directive: prioritize muse-ember for building and everything else;
  flint-v1.1-free (proven verifier on TASK-328, free per the nvimos-meta availability check)
  is reserved for verifying.
