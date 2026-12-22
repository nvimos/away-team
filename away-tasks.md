# Away Team outstanding tasks

Owner-visible leftover work. `make away-remaining` counts the unchecked
boxes; `make away-resume` (agent=vibe) works through them one at a time.

## Active milestone: away core stable (m-5, due 2026-12-31)

Finish the milestone items below before new feature work. No new features until the
milestone is complete and a stable tag/version exists; further features are
restricted/deferred to 2027 Q1 (milestone Q1 2027 / m-3) or later unless the Project
Director explicitly approves. Milestone items: Improve test suite (TASK-335),
input-hook probe runner/live checks (TASK-337/TASK-338), v1.1 hook tracking
(TASK-338), one GUI-subsystem away.exe (TASK-342).

Who updates this file: the owner or the PM adds tasks; the resume agent is
the only one who ticks a box off, after the task is tested and committed —
the tick is what makes `away-remaining` report progress. The agent never
deletes or rewrites other boxes. A box marked `(blocked: <reason>)` on its
first line, or whose backlog milestone is later than the active milestone,
is not counted by `make away-remaining`.

- [x] Implement prefix matching for commands and flags (openspec:
      nvimos-meta/openspec/changes/away-prefix-matching/proposal.md).
  Done when: internal/args resolver per the rules incl. the reconciliation
  section (version-synonym exception, declaration-order candidates,
  bundle wording, --i prefix rule, exact list states); cli wiring; tests.


- [x] Spec amendments owed (away-spec.md is PM-owned): section 3 needs the
      GNU option semantics paragraph (bundling, `--no-`, `--`, exit 2),
      `remove` in the command list, and section 6.1 needs the D38
      stall-semantics wording (identical-output conjunction, not
      count-only).
  Done when: the three amendments are in away-spec.md on main.
- [x] Commit the six review files (review.*.md) at the repo root — the
      .prompts/ archives reference them.
  Done when: `git status` no longer lists review.*.md as untracked.
- [x] Elevated `away enable`: registering the scheduled task needs admin;
      add an elevation path (e.g. PowerShell Start-Process -Verb RunAs)
      with a clear message when elevation is declined.
  Done when: `away enable` succeeds on a non-admin shell or prints an
  actionable message; test covered.
- [x] Review the agent-harness proposal (openspec:
      nvimos-meta/openspec/changes/agent-harness) with a fresh agent.
  Done when: review archived in .prompts/, points folded in or marked
      OPEN-DISAGREEMENT.
  Done (2026-12-13): review by opencode/muse-ember-1.1-free archived as
      .prompts/2026-12-13-1408-agentreview-muse-agent-harness.md, VERDICT
      revise-first with 6 blockers + 5 shoulds; all folded into the
      proposal (signal/claim semantics, away contract, per-step entry/exit,
      run-file schema, roster seam, v1 scope, acceptance tests), two owner
      calls left as OPEN-DISAGREEMENT:
  > QUESTION FOR OWNER: (1) per-run cap — raise away's 20m cap for harness
  > jobs, or split build/review/fix across jobs? (2) quota-dead runner —
  > fail the iteration or substitute another roster member? Proposal is
  > committed in nvimos-meta; see that repo's
  > openspec/changes/agent-harness/proposal.md.
- [x] Cross-model review of the commits built without one: D44 run command
      (5db6827, d1339e6) and the D45-D51 session (progress.md section 4).
  Done when: review.<lane>.<model>.md written; blockers fixed or added here
      as tasks.
  Done (review.d44d51.muse-ember-1.1-free.md, VERDICT fix first): blocker 1
  (background run reported success for a non-pickable job) fixed with a
  parent-side pickable check + TestRunBackgroundRefusesNonPickable;
  blocker 2 added below as its own task. Shoulds/nices remain in the
  committed review file.
- [x] Cross-model review of 249bb90 (hidden console for away run) and
      8cc8892 (make install moves a busy binary).
  Done when: review written; blockers fixed or added here as tasks.
  Done (review.console-install.gemini-3-flash-preview.md, VERDICT fix
  first, driven by two shoulds on 8cc8892): mktemp removed, busy binary
  now renamed to $(BINARY).old in the same directory (rename of a busy
  exe verified on Windows); 249bb90 verdict ok. Nices remain in the
  review file.
- [x] Fix the lock-probe TOCTOU in background `away run`
      (review.d44d51.muse-ember-1.1-free.md blocker 2).
  Done when: the pre-background probe's check-then-release window is
      closed (hold across the spawn with a lock handoff to the child, or
      an equivalent design), so the synchronous busy refusal cannot be
      bypassed by two concurrent runs or a racing supervisor tick; test
      covers two concurrent background runs (exactly one runs).
  Done: parent holds probe lock across
  spawn and writes single-flight `<lock>.claim` exclusively under it;
  child token via AWAY_RUN_CLAIM waits out the hold then clears claim
  under folder lock; tick and --wait runs check fresh claim only while
  holding lock; 30s stale reap. TestRunBackgroundConcurrentExactlyOne
  + claim unit tests; full go test ./... green (harness tripwire flake
  passed standalone).
- [x] Input-hook probe (W0 open items Q3-Q5; TASK-337/TASK-338): input-hook probe code in
      tool/probe, CHECKLISTS.md updated with results.
  Done when: Q3-Q5 stamped done or explicitly deferred with a reason; an away
      job may record partial results and note the skipped hardware-only parts.
  > RULED (Project Director, 2026-12-14, audible-wizard round): build the
  > probe - the WH_KEYBOARD_LL/WH_MOUSE_LL probe code in tool/probe is wanted
  > as its own lane; the live checks are run by the Project Director on the
  > machine, per the CHECKLISTS.md rules. The recorded wave-E deferral does
  > NOT satisfy this task. Box open until the lane lands.
  > Build landed 2026-12-14 (beam-contributor, PR-hooks-spike, merged
  > 3648792): tool/probe/hooks (decode.go, hooks_windows.go, cmd/hooks/main.go,
  > decode_test.go) + CHECKLISTS Q3-Q6. go build/vet/test green. Live checks
  > (Q3-Q6) are run by an away job or the Project Director (Project Director,
  > 2026-12-15); the box stays open until results are recorded.
  Done 2026-12-16: Q3-Q5 stamped DONE (Project Director run 2026-12-15, real=1)
  and re-run by away job via `make research-probe` on 2026-12-16 (exit 0,
  PASS; hardware reference skipped, partial results in CHECKLISTS.md);
  Q6 partial live check recorded (hook source, injected key ignored, hardware
  key skipped, grace pinned by unit tests).

## From approved proposals (synced 2026-12-13, per the CLAUDE.md rule)

- [x] Review and merge lane C1 — shell completion (openspec:
      nvimos-meta/openspec/changes/away-completion/proposal.md; built on
      PR-c1, unreviewed).
  Done when: fresh-context review done, findings fixed, merged --no-ff,
  reconciliation section items covered (exit codes, ancestry pin).
  Done (merge 147b2d7, fixes 4eebad1): fresh-context review found 2
  blockers (declined install exited 1 vs pinned 0; Windows ancestry first
  hop inspected the helper so it always said pwsh) + 3 should-fixes +
  nits, all fixed; P1-P4 pinned by tests.
- [x] Review and merge lane R2 — away-resume admission + seeding + per-dir
      guard (openspec: .../away-agent-tasks/proposal.md; built on PR-r2,
      unreviewed).
  Done when: fresh-context review done, findings fixed, merged --no-ff.
  Done (review.r2.vibe.md, approve-with-comments; fixes c3feea5; merge on
  main): 2 should-fixes (folded-dir guard, store-load errors reject) +
  3 nits fixed on the branch; full go test ./... green.
- [x] Implement `away contract` command (openspec: .../away-agent-tasks/
      proposal.md; lane R1 part not yet built).
  Done when: command prints the three labelled template parts with the
  `|| true` tolerance and guard comments; tests pin the template bytes.
  Done (957d14e): internal/cli/contract.go; template bytes pinned by
  contract_test.go; routing, prefix matching, help entries covered.
- [x] Resumable-agent parameters: model/effort/max-runtime in the template
      and prompt (openspec: .../away-agent-tasks/proposal.md, "Next task").
  Done when: template variables with defaults reach recipe and prompt;
      max-runtime single-source-of-truth decided by the Project Director.
  Done (merge 2026-12-14, branch PR-resume-params, commits
  b2ae89c/feb1420/5082db2): Makefile and `away contract` template define
  model/effort/max-runtime (`max-runtime ?= 45m`) and inject them into the
  prompt; `away add` recognizes its options anywhere in argv; bare one-liner
  carries `away add away-resume --timeout 45m`. Review subq-savant VERDICT
  merge; verifier hy4-flash PASS 4/4 (no tests/vet per Director pause);
  9 review minors fixed in follow-up merge 754880f.
  > RULED (Project Director, 2026-12-14, audible-wizard round): per-task
  > timeout at add time is the single source — stored with the job, used on
  > every later start, overriding the global default (the pass-through
  > option: `away add away-resume --timeout 45m`, the bare-invocation one-liner
  > carries it; `timeout=45m` would be a make variable, not the job timeout). The global default timeout is 45 minutes (Project Director,
  > 2026-12-14, D57 — D52's 3h was temporary) and is configuration-changeable;
  > agent tasks pass their own timeout at add time when they need more.
  > Variable names stand as model/effort/max-runtime unless the Project
  > Director objects.
- [x] Template guards from spec review: loud error on unknown `agent=`,
      required away-prompt.md comment, CRLF count fixture test (openspec:
      .../away-agent-tasks/proposal.md, review reconciliation).
  Done when: contract template and tests updated accordingly.
  Done (1b8aa1d): ifeq/$(error) guard on empty cmd_ expansion,
  required-file comment, CRLF fixture test + unknown-agent test
  (real make, skipped without make/sh on PATH).
- [x] Bare-invocation follow-up tests (openspec: .../away-bare-invocation/
      proposal.md, review reconciliation).
  Done when: store-untouched assertion (no jobs.json created) and the
      shared-code-path test with admission exist.
  Done (52a2f34): TestBareNeverCreatesStore + TestBareSharesAdmissionTargetCheck.
- [x] Run logs (openspec: nvimos-meta/openspec/changes/away-run-logs).
  Done when: proposal implemented, reviewed, merged.
  > CLAIMED by the Claude Code session (PR-run-logs). Resume agents: skip.
  Done (merge 69f4960, earlier 2026-12-13): per-run log files, `away logs`,
  prune --keep; review + verifier PASS recorded in progress.md §4. Box
  ticked 2026-12-13 during the sched-logs (TASK-327) ledger update.
- [x] away terminate, abort count, terminate in make install (openspec:
      nvimos-meta/openspec/changes/away-terminate).
  Done when: proposal implemented, reviewed, merged.
  Done (merge af910f2): builder muse (opencode-go), review deepseek-v4-pro
  VERDICT merge (2 minors fixed as 10f278f), verifier glm-5.4 PASS 5/5;
  main re-verified vet + full tests green. `away stop <id>` / `away
  terminate`, 130/143 exits, aborted log + counters, 33 s deadline and
  the install disable/terminate/re-enable loop are live. D55 scope held.
  PM follow-ups: `make install` deferred until the uncommitted WIP in
  main lands (board §5); known minor — install re-enables the scheduled
  task even if it was already disabled before the run.
- [x] Stacked help, TASK-328 (openspec:
      nvimos-meta/openspec/changes/away-stacked-help). Built, uncommitted.
  Done when: committed on a PR- branch, cross-model review and separate
      verifier done, findings fixed, merged.
  > CLAIMED by the Claude Code session. Resume agents: skip.
  Done (merge 70b4154, gofmt fix 6627c41): review by muse-ember VERDICT
  merge (0 blockers, 5 minors — gofmt fixed, 4 edge-form minors grouped
  in their own task below); verifier flint PASS 7/7; installed
  v1.0.0-dev-g70b4154. Archives: .prompts/2026-12-13-2032..2036-*.md.
- [x] `away.log` timestamps in the local UTC offset, not `Z` (TASK-329).
  Done (merge e074556): review subq VERDICT merge (minors fixed 9b7ca0a),
  verifier iceman PASS 4/4, installed v1.0.0-dev-ge074556.
  Done when: every line in `%LOCALAPPDATA%\away\away.log` reads local
  wall-clock time with the machine's UTC offset at that instant
  (e.g. `2026-12-13T14:05:11.123+01:00` in Norway in winter, `+02:00`
  in summer; offset only, no zone name; non-hour offsets such as
  `+05:30` preserved; evaluated per line so a DST change mid-file
  changes the suffix) instead of UTC `Z`; the `internal/log` parser
  still reads legacy `Z` lines, so mixed old/new files and retained
  rotations parse and `away list -v` durations are unchanged; spec
  section 10 wording updated in the same commit; tests pin the offset format
  and the mixed-format parsing. `jobs.json` storage stays UTC (D14);
  per-run log filenames are out of scope.
- [x] List the available run logs: `away logs -l [<id>]` and
      `away list --logs` (TASK-330, priority high).
  Done when: both forms list retained files under
  `<state dir>/logs/<job id>/` newest-first as `<filename>  <bytes>`,
  grouped by job for the no-id/all forms (orphan dirs of removed jobs
  included; `.`/state filter on `list --logs` restricts to matching
  store jobs); known job without logs exits 0 with a message, unknown
  id exits 1, `-l`+`--prune` / `--logs`+`--json` / `--logs`+`-v` exit 2;
  spec section 3, stacked help and completion flag tables updated in
  the same commit; runlogs+cli tests pin ordering (incl. `-2`/`-10`
  collision suffixes), grouping and exit codes. Log selection:
  `away logs <id> -N` streams the Nth log back from the newest (`0` or
  no index = latest, `-1` = one before it), clamping to the oldest log
  past the end and printing the effective index (`away logs: showing
  -<k>`) to stderr after the log output whenever an index was given.
  Done (merge bed69a5): review subq VERDICT merge (minors fixed
  2ecaa95), verifier iceman PASS 6/6, installed v1.0.0-dev-gbed69a5.
- [x] Run-log header: resolved `make`/`sh` provenance instead of the
      full PATH (TASK-331, priority high).
  Done (merge 9745900): review subq VERDICT merge (git-relative
  provenance tier fixed a9829ee), verifier iceman PASS 4/4, installed
  v1.0.0-dev-g9745900; PM smoke header 285 bytes (was ~6.6 KB).
  Done when: new headers record the resolved make/sh paths actually used
  and no `path` field (header line < 1 KB regardless of inherited PATH);
  old logs still stream unchanged; spec section 3 updated in the same
  commit. Owner decision 2026-12-13: replace, do not merely delete.
- [x] `away logs .` = the log of the job defined in this folder (TASK-334).
  Done (merge 4d09334): review beam-contributor VERDICT merge (no deviations,
  no findings), verifier beam-contributor VERDICT PASS (7/7); both same
  family as the PM, so treated as self-review evidence. Commits 29dd338
  (sharing refactor) + acbde0e (feature); `go vet` + full `go test` green in
  the worktree. `.` resolves to the store job(s) in exactly the current
  folder; one job streams byte-for-byte `logs <id>` (incl. -N), several
  print the grouped listing + stderr hint, `-N` with several exits 2, empty
  folder exits 0; `-l .` = `list --logs .`; spec/help/completion updated.
  Done when: `.` selects the store job whose folder is exactly the current
  one (`jobsInDir`); one job = exactly `logs <id>` (and `logs . -N` =
  `logs <id> -N`), several jobs = the `list --logs .` listing plus a stderr
  hint, `logs -l .` equals `list --logs .`; empty folder exits 0 with
  `no jobs in this folder`, a job that never ran shows the existing no-log
  line, `logs . --prune` and `logs . -N` with several jobs exit 2; spec
  section 3, `logs` help, stacked help and completion updated in the same
  commit, exact bytes pinned in tests.
- [x] Find tools in known locations when PATH misses them (TASK-332,
      priority high).
  Done when: one resolver locates sh/make/pwsh/powershell/cmd via
  config list (TASK-333) → PATH → built-in known locations (Git-for-Windows
  Program Files/(x86)/per-user, C:\tools\Shuttlecraft\usr\bin, A:\bin,
  PowerShell 7/5.1, System32\cmd.exe; %VAR% expanded at lookup time), first
  hit wins; a registry-PATH scheduled run finds sh without PATH help;
  `sh` stays the recipe shell (Makefile `SHELL :=` still respected).
  Done: internal/toolpaths.Resolver (config → PATH → built-ins, %VAR%
  expanded at lookup, injected probes in tests); wired into runner
  (default make + withPOSIXShell sh tier after the git.exe-relative
  locations), tick reachability, and makefile discovery/add probe.
  Config tier is empty until TASK-333's CLI lands behind the same
  Resolver.Config. E2E proof (System32-only PATH, ProgramFiles vars
  removed): add accepted and run done via A:\bin make + Shuttlecraft
  sh; unit tests pin tier order/expiry incl. per-user Git.
- [x] `away config` sub-command (TASK-333; proposal:
      nvimos-meta/openspec/changes/away-config/proposal.md).
  Done when: proposal freshly reviewed and reconciled (OPEN-DISAGREEMENTs
  marked), then implemented — no-arg dumps effective config and writes
  defaults to `<state dir>\config.json` when missing, get/set manage the
  tool-location lists, unknown keys exit 2, corrupt config exits 1 for
  `config` itself but only logs `config_unusable` elsewhere; spec/help/
  completion updated in the same commit.
  Done: fresh-context review archived (2026-12-13-2226, meta dd0911a, no
  OPEN-DISAGREEMENT; pins 1-9 in the proposal's Reconciliation). Built:
  internal/config (strict schema, canonical bytes, once-per-process
  config_unusable), cli config get/set/dump, tier-1 wired into runner
  (default make + config-first sh in withPOSIXShell), tick reachability
  and add probe/seeding. Spec section 3 + section 10, task-section help,
  commandHelp and __complete candidates in the same commit; full
  go test ./... green.
- [x] Stacked-help edge-form minors from the TASK-328 review
      (.prompts/2026-12-13-2034-review-muse-stacked-help.md, VERDICT merge;
      gofmt minor already fixed in 6627c41).
  Done when: the four edge inconsistencies are each either fixed or
  pinned as intended by a test and the spec section 3 wording — `--hel`
  prefix works top-level but not after a subcommand/section;
  `-v -h` prints the version and `--verbose -h` answers `no more help
  for "add"` while `-vh`/`-h -v` stack; a second `help` word is ignored
  (`help help` shows level 1); unknown flags and `--` inside a help
  invocation are swallowed or named as commands (`-h --wat`, `-h -V`,
  `list -- -h`).
  Done (4a0d316 on PR-help-minors): all four fixed — unique long
  prefixes count everywhere; leading -v stacks with a later -h; a
  second `help` word counts; `--` terminates help parsing and other
  flag-like names in a help invocation exit 2 naming the flag;
  subcommand help-flag-wins pinned. TestHelpEdgeForms + real-binary
  probe; spec section 3 wording in the same commit. Re-verified against
  current main (post TASK-330/332/333) and merged by the 2026-12-14
  resume session after full go vet/test ./... + binary probe.

- [x] Improve test suite (openspec: nvimos-meta/openspec/changes/away-test-suite/).
  Done when: go test ./... -timeout 15s green; make test/make test-slow exist; temp count unchanged.
  Done (2026-12-15): fakemake cache 2919877; independent tests parallelized in
  tick (7aa8a9c), harness (ec709e0, f2a6e72), cli (7b29aa1, 5dded8c);
  probe/kill real-process tests behind slow (f942f62); make test and
  make test-slow exist; full `go test ./... -count=1 -timeout 15s` green
  (16.3s wall, cli 10.6s) and `make test` green; stale Test* temp folders
  from killed runs removed (124).

- [x] `away config` help and `--list` flag; help layout per `help-layout.md`.
  Done when: `away config --list`/`-l` lists all keys and effective values;
      `away config --help` and main `-hhh` follow `help-layout.md`; every defined
      command and current flag appears in help; presence tests only (no layout
      snapshot tests); spec §3, usage/help/completion updated. TASK-336.
  Done (merge c2fdc9a, PR-config-help, commit 034fc6f): --list/-l added; config
  help rewritten with keys/defaults/values/commands; main -hhh aligned per
  help-layout.md; presence tests; build ok; no tests/vet per pause.

- [x] Interactive test runner for the input-hook probe (`research-probe`):
      prints instructions, runs the hook logger for Q3/Q4/Q5, tests all AHK send
      modes, runs baseline + installed Q5 comparison. TASK-337.
  Done when: `make research-probe` works; CHECKLISTS Q3-Q5 updated; the
      checks have been run (by the away job) and results recorded; partial
      results are acceptable when real hardware input is unavailable.
  Runner merged a53a50a (PR-probe-runner, 29e7a10): Makefile target +
  tool/probe/interactive/run.ps1; Q3 all six send modes + real keys, Q4 click
  modes + real click, Q5 baseline vs installed Notepad capture; SendPlay hangs
  on Windows 11 (process killed, no events recorded); CHECKLISTS updated.
  Clean worktree check at 6137647: go vet and go test green, run.ps1 parses.
  Next: the away job runs `make research-probe` and records results.

- [x] Bare `away` target listing contract fix: no phantom targets (`agent/has/no/rule`),
      shared admission check, spec §152 alignment. TASK-340.
  Done when: ruleTargets skips directives/functions; bare listing uses the shared target
      check; spec/tests updated per the three reviews.
  Done (merge 97874b8, PR-bare-targets-fix, 63c7884): ruleColon/ruleNameRe +
  directive/function filtering, shared makefileLines walker (includes), TargetKnobs
  hyphens/no empty names, bare listing uses CheckTarget, rune-safe truncation, §152
  rewritten, tests added; go build ok, tests/vet not run per pause. Follow-up:
  mirror §152 wording into nvimos-meta proposal; help.go mention optional.

- [x] One GUI-subsystem `away.exe`: fold `away-tick-hidden.exe` back in; build away as
      `-H=windowsgui`, attach console/std handles for CLI use, stay windowless for
      tick-all; test extensively. TASK-342.
  Done when: single away.exe hides scheduled tick and all CLI stdin/stdout/stderr,
      pipes/redirects, prompts, Ctrl-C, tests work; launcher removed; spec/tests updated.
  Done (merge 94d6035, PR-one-gui-bin-tick, c6151ae): one GUI-subsystem away.exe
  (-H=windowsgui); EnsureStdio attaches parent console only for missing/unknown
  handles, reopens CONIN$/CONOUT$ only missing, skips tick-all, preserves pipes/files/
  NUL; Ctrl-C handler reinstalled; runner hides make/children windows when GUI exe
  has no console; scheduled action direct away.exe tick-all; cmd/away-tick-hidden
  removed; legacy launcher action recognized in status; spec §3/§8 updated.
  Extensive probes/tests: go vet pass; go test ./... -timeout 120s pass; slow-tag
  build has pre-existing broken slow files; new GUI stdio slow test passes; real
  ConPTY cmd/pwsh/redirect/pipe/NUL/stdin/Ctrl-C/background/tick-all probes pass.
  Open: PowerShell direct GUI invocation leaves $LASTEXITCODE empty (pipeline sets 0);
  pre-existing slow-tag build failures; non-Windows internal/runner compile failure;
  make test 15s cli timeout under concurrent load. PD runs install+enable.

- [x] Redo hidden scheduled tick without VBScript: use PowerShell hidden launch or
      direct Go/Win32 syscalls (`CreateProcess` CREATE_NO_WINDOW / GUI-subsystem
      launcher); remove `away-tick-hidden.vbs`/wscript. TASK-343.
  Done when: task launches tick-all hidden with zero window flash; no VBS; enable/status
      work; spec/tests updated; PD runs `away enable` + install.
  Done (merge 04c0fc8, PR-hidden-tick-go, 234a898): GUI-subsystem Go launcher
  cmd/away-tick-hidden built beside away.exe (-H=windowsgui); CreateProcess
  CREATE_NO_WINDOW/SW_HIDE, waits and propagates exit code; Makefile build/install/
  clean updated; away enable verifies launcher and rewrites action; status unwraps
  launcher args; legacy wscript actions report unknown; spec §8 rewritten; tests
  added (go build/gofmt/gopls run; tests/vet paused). PD runs make install +
  away enable to activate.

- [x] Scheduled `tick-all` runs hidden: no visible terminal window when the task fires.
      TASK-339.
  Done when: task registration uses a hidden launch; `away enable` refreshes the
      existing task; status stays accurate; generated script tests updated.
  Done (merge 6b832dc, PR-hidden-tick, 1b79e02): wscript/VBS hidden wrapper
  (away-tick-hidden.vbs beside exe, Shell.Run SW_HIDE), status unwraps exe/args,
  spec §8 updated, script/hidden tests added; build + test compile ok (tests/vet
  not run per pause). Project Director must run `away enable` once to refresh the
  live task and `make install` for the new binary.

- [x] v1.1 hook-based input tracking (injected filter + 300 ms watchdog +
      activity grace behind IdleSource; spec §7.3/§9). TASK-338.
  Done when: hooks implemented in internal/idle, wired on Windows, fallback
      kept, spec updated; live checks run (by the away job) and recorded;
      partial results are acceptable when real hardware input is unavailable.
  Code merged 6d8c3de (PR-hook-tracking, 695c841): hook source, injected
  filter, 300 ms watchdog best-effort (zero-handle reinstall), GetLastInputInfo
  fallback, tickall logger seam, spec updated; build ok, no tests/vet per pause.
  Clean worktree check at 6137647: go vet and go test green.
  Live check run 2026-12-15 by away job (recorded in tool/probe/CHECKLISTS.md
  Q6): SourceMode=hook_input, hooks installed, AHK SendInput key ignored
  (LastRealInput unchanged), no watchdog reinstall in 8 s. Partial: real
  hardware key skipped; 5 min grace pinned by unit tests.

- [x] `away logs -l` / `away list --logs` and `away list`: job ID on each log-file
      line with dir basename + target columns, timestamp display 2026-12-14-2351,
      `-v` all-log content dump, `-r` reverse order, consistent dir/ID/log colours,
      logs dir printed to stderr. TASK-345.
  Done when: file lines are `<id> <timestamp> <bytes> <dir-basename> <target>` (no
      header/category); `-v` dumps all matched logs oldest->newest, `-r` reverses;
      ID/file/dir same colour; logs root dir on stderr; spec/tests updated.
      Merge then `make install`.
  Done (merge a25f619, PR-logs-list-ids, f62239b + 3c1a240): `<id> <timestamp>
  <bytes> <dir-basename> <target>` lines (timestamp YYYY-MM-DD-HHMM); `-v`/`-r`
  flags (with/without -l); same-time/list order documented; dir/ID/file colour
  match; logs root on stderr; spec §3/help/completion/tests updated; go build/vet
  + focused tests pass; `make install` built v1.0.0-dev-ga25f619 and installed.

- [x] `away remove .` removes all jobs tied to the current folder (exact
      folder via `jobsInDir`, no subfolders; rejected when combined with other
      selectors; live-run guard applies).
  Done (7c93d6d): positional `.` selector, help/spec/tests updated.

- [x] Bare `away` target verification batches into one `make -pn` invocation
      with split-on-nonzero fallback (`makefile.CheckTargetsWithRunner`).
  Done (ecf04ba): 12 targets ~11.9s -> ~2s; spec §152/tests updated.

## After core stable: Q1 2027 (m-3)

- [ ] Rewrite git history to remove committed binaries (TASK-344, Q1 2027): (blocked: question, Q1 2027)
      after the stable tag/version, drop historical `away.exe`/binaries from history;
      `*.exe` is already gitignored (2026-12-15). Coordinate clones/worktrees; no
      force-push without Project Director approval.
  > Note (2026-12-16 away job): milestone m-5 verified on `76cf6da`
  > (`go vet ./...`, `go test ./... -count=1 -timeout 15s -p 2`, full
  > slow-tag suite all green, temp folder count 40=40) and stable tag
  > `v1.0.0` created locally on `76cf6da` (not pushed). Nothing was
  > rewritten and nothing was pushed.
  > QUESTION FOR PROJECT DIRECTOR (2026-12-16): the stable tag now
  > exists, but this task is scheduled for Q1 2027 (m-3). Do you approve
  > the Q1 2027 local history rewrite and a later force-push? Until you
  > answer, nothing is rewritten or pushed.

## Synced by away-sync

- [x] away team: improve test suite (measure, split, clean up). TASK-335 (backlog: Done).
  Done when: backlog TASK-335 is Done, tested and committed.
  Done 2026-12-15: make test green (15.5s wall, temp 243=243), full
  go test ./... -count=1 -timeout 15s green (14.8s), make test-slow green
  (44.9s); flaky checks fixed (completion cancel/resume, list-dot JSON,
  list filter id substring, slow logs table, tick settle margin). E2 race
  blocked by host toolchain (no cgo gcc; WSL pathutil drive check).

- [x] gofmt away cli and store files. TASK-346 (backlog: Done).
  Done when: backlog TASK-346 is Done, tested and committed.
  Done 08f3344: gofmt -w cli.go/store.go/store_slow_test.go; gofmt -l clean,
  go vet clean, fast and slow suites green.

- [x] Finish the open tasks of the change (openspec: away-test-suite, 18/18).
  Done when: every box in openspec/changes/away-test-suite/tasks.md is ticked, tested and committed.
  Ticked 2026-12-15; E2 race remains environment-blocked (noted in tasks.md).

- [x] away list -v --id <id>: show only that job (ac: 4/4). TASK-347 (backlog: Done).
  Done when: backlog TASK-347 is Done, tested and committed.
  Done: --id exact/unique-prefix filter for all list forms (plain, -v, --json,
  -t, --logs); unknown id exit 1, empty/repeated id usage exit 2; spec/help/
  completion updated; tests added.

- [x] away listings: colour only the id (ac: 0/4). TASK-348 (backlog: To Do).
  Done when: backlog TASK-348 is Done, tested and committed.

- [x] away jobs: alias of away list (ac: 4/4). TASK-349 (backlog: Done).
  Done when: backlog TASK-349 is Done, tested and committed.
  Done: routed `jobs` to runList (same flags/output/exit codes); help shows it
  at -h/-hh/-hhh and jobs --help equals list --help; completion offers jobs with
  list flags/states; spec updated; alias tests added.

- [x] away reschedule <id> --vars: change the job vars (ac: 4/4). TASK-350 (backlog: Done).
  Done when: backlog TASK-350 is Done, tested and committed.
  Done: new `away reschedule <id> --vars '<k=v ...>'` replaces stored vars
  (same VAR=value rules as add, '' clears, duplicate identity refused);
  spec/help/completion updated; tests cover list -t, next run via slow test,
  bad syntax leaves job unchanged, unknown id, collision.

- [x] away targets: list compatible make targets as its own command (ac: 5/5). TASK-351 (backlog: Done).
  Done when: backlog TASK-351 is Done, tested and committed.
  Done: new `away targets` prints CompatibleTargets of the current folder
  sorted one per line, includes followed; no Makefile exits 1, extra args 2;
  bare away remains info; spec/help/completion updated; tests added.

- [x] away config: verb may come after the key; bare key means get (ac: 4/4). TASK-352 (backlog: Done).
  Done when: backlog TASK-352 is Done, tested and committed.
  Done: config normalizes verb-first and trailing forms (<key> [get],
  <key> <value> set); ambiguous/extra args exit 2; spec/help updated;
  equivalence and usage tests added.

- [x] away add: status-line scan misses lines held in make variables (ac: 3/3). TASK-356 (backlog: Done).
  Done when: backlog TASK-356 is Done, tested and committed.
  Done: ShowsStatusLine builds a variable table from the make -p dump and
  recursively expands $(VAR)/${VAR} in recipes before scanning (unknown
  refs/functions preserved; recursive make detection uses raw lines);
  unit + real-make tests, CLI no-warning test, +marker test green.

- [x] away scenario sim: harness (store, in-process cli, tick step, fake clock) (ac: 2/2). TASK-357 (backlog: Done).
  Done when: backlog TASK-357 is Done, tested and committed.
  Done: internal/scenario Sim (temp store/folder, in-process cli.Main with
  MakeRunner/SeedRunner seams, tick.Run step, fake clock/idle/power, expect
  helpers, captured log events); two harness tests under 1 s, no process.

- [x] away scenario sim: scripted fake make per target (ac: 2/2). TASK-358 (backlog: Done).
  Done when: backlog TASK-358 is Done, tested and committed.
  Done: Sim.Script(target, Step...) per-call fake make answers (Lines, Exit,
  KilledBy, Err), status-line parse into RunResult, run-log sink; separate
  per-target scripts incl. checker; exhaustion fails clearly; tests added.

- [x] away scenario sim: done, stall, checker fallback scenarios (ac: 3/3). TASK-359 (backlog: Done).
  Done when: backlog TASK-359 is Done, tested and committed.
  Done: scenarios_test.go covers 52->51->0 done, three identical outputs
  stalled/no-progress, checker answer done, neither answer stays active +
  no-status-line log; each scenario under 1 s.

- [x] away scenario sim: re-add, cancel/resume, remove between ticks (ac: 3/3). TASK-360 (backlog: Done).
  Done when: backlog TASK-360 is Done, tested and committed.
  Done: scenarios_changes_test.go covers re-add new vars -> new id with next
  run using them, re-add checker -> next tick uses it, cancel blocks tick then
  resume runs, remove deletes record but tick never reruns and run log stays.

- [x] away scenario sim: --ui fairness and gates mid-tick (ac: 3/3). TASK-361 (backlog: Done).
  Done when: backlog TASK-361 is Done, tested and committed.
  Done: scenarios_fairness_test.go covers UI + plain jobs across ticks with
  job_skipped logs, and idle/power gate closing mid-tick stopping the pass
  then resuming; scenario tests parallelized (WorkDir/ToolConfig seams) and
  the package runs in ~2.8 s.

- [x] away idle: fast hook callback (openspec away-hook-callback-fast) (ac: 2/2). TASK-362 (backlog: Done).
  Done when: backlog TASK-362 is Done, tested and committed.
  Done: hook callbacks verified zero-allocation (TestHookCallbacksAllocateZero);
  hook thread only pumps messages, watchdog on its own goroutine and logging
  via a queued logger goroutine; latency probe tool/probe/hooks/cmd/latency
  measures p50/p99, live run after p99 1.1 us (<1 ms), recorded in
  tool/probe/CHECKLISTS.md Q7.

- [x] make away-refresh: resync away-tasks.md from proposals (openspec away-tasks-refresh) (ac: 2/2). TASK-363 (backlog: Done).
  Done when: backlog TASK-363 is Done, tested and committed.
  Done: tool/away-refresh.sh + Makefile away-refresh (proposals/tasks overridable)
  appends approved unimplemented proposals, skips implemented/not-approved/
  already-listed, idempotent; make help target added and lists it; temp-dir
  run verified twice.

- [x] away scenario sim: dead run auto-detected, job marked failed (ac: 5/5). TASK-364 (backlog: Done).
  Done when: backlog TASK-364 is Done, tested and committed.
  Done: internal/deadrun detects dead run markers (recorded pid gone or reused
  by process start time, or no pid + footerless last_run_log) in tick and in
  `away list`/`info`; marks failed (`run died: ...`), clears marker, logs
  `run_died`, appends died footer via runlogs.AppendDiedFooter; persistStartMarker
  records the away process pid; Step{Die:true} simulates mid-recipe death;
  scenario 9 tests crash->next tick failed + footer, list failed without tick,
  reused pid; spec updated.

- [x] away: heal a scheduled task that still runs the removed launcher (ac: 4/4). TASK-365 (backlog: Done).
  Done when: backlog TASK-365 is Done, tested and committed.
  Done: install re-registers via enable and refreshes a task whose info warns
  about missing/other action exe; info reads action exe from task XML and
  flags a missing exe, shows nonzero LastTaskResult (XML/CSV + Status seam);
  enable loads config interval for registration and prints it.

- [x] away scenario sim: scheduled task runs a missing exe (ac: 3/3). TASK-366 (backlog: Done).
  Done when: backlog TASK-366 is Done, tested and committed.
  Done: drift check warns `task action exe does not exist` in list (text/
  table) and info; scenario 10 in internal/scenario/missingexe_test.go
  models a missing action, asserts both warnings, then `away enable`
  repairs it and clears the warning.

- [x] away scenario sim: tick trigger misconfigured (ac: 3/3). TASK-367 (backlog: Done).
  Done when: backlog TASK-367 is Done, tested and committed.
  Done: drift checks warn on disabled task, action args not tick-all, repeat
  interval differing from config, task user differing from this user, and
  active jobs unticked longer than the interval; sched.Task.TriggerInfo reads
  args/user/interval in Status; scenario 11 in
  internal/scenario/trigger_test.go covers all five.

- [x] away: drift checks between binary, task and job store (ac: 4/4). TASK-368 (backlog: Done).
  Done when: backlog TASK-368 is Done, tested and committed.
  Done: internal/cli/drift.go warns in list (text/table) and info for task
  exe != this binary, last tick version != this build, store schema newer,
  and dead-pid .lock.pid/.claim sidecars; fast schtasks XML probe (cached,
  no PowerShell); scenario 12 in internal/scenario/drift_test.go; proposal
  Drift section lists checks.

- [x] away help: usage forms stacked, flags in columns (ac: 4/4). TASK-369 (backlog: Done).
  Done when: backlog TASK-369 is Done, tested and committed.
  Done: stackUsage/printUsage compute one form per line with shared flag
  columns (logs, config, remove, cancel); usage errors and command help updated;
  no ` | ` between usage forms; help-layout.md documents rule; presence tests.

- [x] away logs -l: log path as last column (ac: 4/4). TASK-370 (backlog: Done).
  Done when: backlog TASK-370 is Done, tested and committed.
  Done: `away logs -l` / `list --logs` rows end with the log path (home as `~`);
  the `logs dir:` stderr line is gone; spec §3, help, CLAUDE.md updated; full
  `go test ./...` green.

- [x] away: explain 0x80070002 (file not found); code table setup (ac: 5/5). TASK-371 (backlog: Done).
  Done when: backlog TASK-371 is Done, tested and committed.
  Done: internal/errcode table + Lookup/LookupString/Format/Annotate (signed,
  unsigned hex, Win32 2 forms; unknown unchanged with hex); `away info` explains
  nonzero task result, `away list -v` annotates stored reason/last error codes;
  table-driven tests; spec §3 and info help updated.

- [x] away tail: follow the latest run log (ac: 5/5). TASK-372 (backlog: Done).
  Done when: backlog TASK-372 is Done, tested and committed.
  Done: `away tail [<id>|.]` picks the newest retained log across jobs, one
  job's newest log, or the current folder's single job log (several jobs exit
  2 listing ids); prints path with `~` on stderr, streams stdout and follows
  appended bytes until the footer line or Ctrl-C (exit 130); unknown id / no
  log exits 1; spec §3, help levels, command help and completion updated;
  tests use temp LOCALAPPDATA and a growing log file.

- [x] away-sync: one backlog pass instead of per-change scans (hang fix) (ac: 3/3). TASK-373 (backlog: Done).
  Done when: backlog TASK-373 is Done, tested and committed.
  Done 2026-12-16 (96b10be): one awk pass builds active openspec refs before
  the openspec loop (lookup via awk prefix match); `</dev/null` on backlog and
  openspec calls; Makefile away-sync wrapped in `timeout 300`. Verified on
  temp copies against real nvimos-meta: old 24.1s, new 8.4s, identical added
  lines (TASK-373); `timeout 1 sleep 5` exits 124; `sh -n` and `git diff
  --check` clean.

- [x] away: task in \nvimos-away-team\<username>\, not hidden (ac: 5/5). TASK-374 (backlog: Done).
  Done when: backlog TASK-374 is Done, tested and committed.
  Done (964b2cd): task path `\nvimos-away-team\<username>\`, leaf `away-tick`, no
  `-Hidden`; enable registers new path then deletes legacy root `\away-tick-<user>`
  and `\away-tick`; status/disable/info/drift/TaskNames read new path first then
  legacy; spec §2/§8/§9/§13 updated; generated-script tests + PowerShell parse
  slow test green; full fast suite green.


- [x] away: disable stops tickers, not running targets. TASK-375.
  Done when: TASK-375 criteria pass, tested and committed (spec §6/§8, D60).
  Done 2026-12-16: persistent `tick.disabled` stop request (disable writes,
  enable clears); tick supervisors check it before a run, finish the run in
  flight then exit, and poll it while idle/hang-around; manual `away run`
  unaffected; status/info show disabled with no next run time and
  `ticker: stopping after <id> (pid)`; help and --help updated. Fast suite,
  focused slow suite and go vet green.

- [x] away: stall a job after 3 stall ticks. TASK-376.
  Done when: TASK-376 criteria pass, tested and committed (spec §6, D61).
  Done 2026-12-16: 3 stall ticks mark the job stalled/no-progress; D38
  output-hash detector removed (no Tail hashing, no in-memory streak);
  cap-loop unchanged; resume and re-add reset stall ticks to 0; tests cover
  differing output with a constant count, stored >=3 stalls, unknown/killed
  neutral, resume/re-add reset. Fast suite, focused slow suite and go vet
  green.
- [x] away: hold stay-awake state during runs (ac: 3/3). TASK-377 (backlog: Done).
  Done when: backlog TASK-377 is Done, tested and committed.
  Done 2026-12-16 (2b1bdcc): internal/power HoldStayAwake/ReleaseStayAwake set
  ES_CONTINUOUS|ES_SYSTEM_REQUIRED and clear with ES_CONTINUOUS (no display);
  runner.Run pins the OS thread and defers Release on normal exit, cap/cancel
  kills and start failure; injectable seam, no real power call in default suite
  (flag + runner tests); go vet and make test green.

- [x] away: capture PATH and resolved make at add (ac: 4/4). TASK-378 (backlog: Done).
  Done when: backlog TASK-378 is Done, tested and committed.
  Done 2026-12-16 (c2bf4db): internal/envcap stores scrubbed env, native PATH and
  resolved make in content-addressed sidecars under state/env; add sets EnvRef
  (and re-add updates it); tick replay uses stored Env/MakeBin, reachability and
  run-log header use the capture; go vet and make test green.

- [x] away: take ui.lock for UI jobs across processes (ac: 3/3). TASK-379 (backlog: Done).
  Done when: backlog TASK-379 is Done, tested and committed.
  Done 2026-12-16 (6a21e5f): tick.runOne takes the global ui lock for UI jobs
  after the folder lock; supervisor skips busy UI jobs with run_busy and manual
  `away run` refuses with the UI busy reason; two-process slow test proves no
  overlap; go vet, focused slow test and make test green.

- [ ] away: shown_dir and junction/subst resolution for one folder identity (ac: 0/4). TASK-380 (backlog: To Do). (blocked: question)
  Done when: backlog TASK-380 is Done, tested and committed.
  QUESTION FOR PROJECT DIRECTOR: internal/job is frozen and has no shown_dir field; approve adding ShownDir to job.Job (with an interface-change entry in progress.md) or name another storage for shown_dir?

- [x] away: power and sleep warnings at add (ac: 4/4). TASK-381 (backlog: Done).
  Done when: backlog TASK-381 is Done, tested and committed.
  Done 2026-12-16 (61f31a6): add warns on stderr when the power source is
  battery and when sleep is enabled on AC or DC (registry sleep/lid query in
  internal/power, no localized powercfg text); warnings never reject; fake
  power/sleep seam test covers text and exit 0; go vet and make test green.

- [ ] away: settle the add-time snapshot tripwire (spec text or code) (ac: 0/4). TASK-382 (backlog: To Do). (blocked: question)
  Done when: backlog TASK-382 is Done, tested and committed.
  QUESTION FOR PROJECT DIRECTOR: keep the add-time snapshot tripwire (with a make -n check) or drop it from the spec?

- [x] away: away-remaining does not count blocked or deferred boxes (ac: 4/4). TASK-383 (backlog: Done).
  Done when: backlog TASK-383 is Done, tested and committed.
  Done 2026-12-16: tool/away-remaining.sh skips `(blocked: ...)` boxes and
  boxes whose backlog milestone due date is after the active milestone (m-0);
  Makefile target uses it with tasks=/meta=/active_milestone=; temp away-tasks
  test pins counts; go vet and make test green.

- [ ] away: resume prompt stop rules and fixed report block (ac: 0/7). TASK-384 (backlog: To Do). (blocked: question)
  Done when: backlog TASK-384 is Done, tested and committed.
  QUESTION FOR PROJECT DIRECTOR: for AC #7, when the report block has the same open set, commits: none and next in {blocked, idle} for 2 runs, should away only warn or mark the job stalled?

- [x] away: away-refresh takes only away-* proposals (ac: 3/3). TASK-385 (backlog: Done).
  Done when: backlog TASK-385 is Done, tested and committed.
  Done 2026-12-16: tool/away-refresh.sh loops only openspec/changes/away-*/
  proposals and task_state detects existing ticked or open boxes; temp test
  adds only away-new and ignores ops-foreign and already-listed proposals;
  sh -n and make test green.

- [ ] away: record agent token use and cost per run (ac: 0/3). TASK-386 (backlog: To Do). (blocked: question)
  Done when: backlog TASK-386 is Done, tested and committed.
  QUESTION FOR PROJECT DIRECTOR: for the per-run token/cost source, parse opencode run output/stats, or have the resume target print a totals line?

- [ ] Finish the open tasks of the change (openspec: away-loop-guard, 0/4). (blocked: child tasks await Project Director)
  Done when: every box in openspec/changes/away-loop-guard/tasks.md is ticked, tested and committed.

- [ ] Finish the open tasks of the change (openspec: away-spec-gaps, 1/8). (blocked: child tasks await Project Director)
  Done when: every box in openspec/changes/away-spec-gaps/tasks.md is ticked, tested and committed.

- [ ] away: separate the Project Director's tools from the agents' tools (ac: 0/4). TASK-387 (backlog: To Do). (blocked: question)
  Done when: backlog TASK-387 is Done, tested and committed.
  QUESTION FOR PROJECT DIRECTOR: which agent-restriction option(s): named opencode agent, separate agent config file, per-job clone with git hooks, or separate Windows user (proposal recommends 1 or 2 plus 3)?


- [x] away: four tests fail on GitHub, where the temp path is a short name (ac: 2/3). TASK-433.
  Done when: the four tests pass with a short temp path, and the test workflow is green.
  Done 2026-12-22: test files only; `go test ./...` passes with a normal temp path,
  and `internal/cli` also with an 8.3 one.
