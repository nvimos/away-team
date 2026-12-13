CHANGES-NEEDED

# Review: PR-io (wave E) — `internal/idle`, `internal/power`, stop monitor, CLI gate wiring

Reviewer: Muse Ember 1.1 Free (`opencode/muse-ember-1.1-free`)
Date: 2026-12-12
Branch reviewed: `PR-io` at `0c3c9d7` in `../nvimos-away-team-io`, commits
`9dc9c03..0c3c9d7` (7 commits). Diff base is merge-base `eeb3422..HEAD`
(17 files, +1427/−99) because `main` advanced two docs-only commits
(`b54e737`, `cabaa59`) after the branch point; `git diff main..HEAD`
therefore also shows converse docs deletions, which are not part of this
wave and were excluded. Frozen `internal/job/job.go` is untouched (empty
diff verified). This review modifies no code; the only file written is
this review, in the main repo.

Checked against: `away-spec.md` §7.1 (battery hysteresis, D5:
start ≥35% discharging; stop <30% after two consecutive readings 10 s
apart; charging and unknown/255 exempt; warn-once on unknown), §7.3
(v1 `GetLastInputInfo`, 10-minute idle threshold, 5-minute activity-run
grace; activity-run gap 60 s per §13-Q3), §9 (`killed_by` recorded
explicitly, never inferred), §12 items 6–7, and the frozen contracts in
`internal/job/job.go:77-109` (`RunOutcome.KilledBy`, `PowerStatus`,
`PowerChecker`, `IdleSource` zero-time = unknown/fail-closed).

## Verification performed (this worktree, every shell command time-bounded)

- `go vet ./...` — clean, exit 0.
- `go test ./... -timeout 300s` — PASS, exit 0 (cli 98.1 s, runner
  51.9 s, tick 10.4 s, sched 4.2 s, harness/spike packages pass;
  job/cmd/spike-leaf packages report no test files).
- `GOOS=linux GOARCH=amd64 go build ./internal/... ./cmd/...` — exit 0.
  `GOOS=linux go vet` on the four scoped packages — exit 0. So the
  non-Windows stubs compile and vet. Note: `GOOS=linux go build ./...`
  fails in `tool/spike/sleep/cmd/hold`, which imports the Windows-only
  `tool/spike/sleep` package; that file is unchanged from `main` and
  untouched by this diff — pre-existing, not a wave-E defect.
- `go test -race` could not be run: no `gcc` on this host
  (`CGO_ENABLED=1` → `gcc: executable file not found`). Race findings
  below are by code reading, unconfirmed by the detector.
- `gofmt -l` on all wave-E files — clean. (`gofmt -l internal/cli`
  also lists pre-existing `cli.go`/`routing_test.go`, not in this diff.)

## Summary

The core of the wave is right and should be kept: the frozen seams are
implemented faithfully (zero time = fail-closed unknown at the idle
gate in `internal/tick/tick.go:292-299`; checker error = fail-closed at
the power gate, unknown reading = exempt, `tick.go:306-325`); the
battery decision tables pin the literal spec boundaries
(`internal/power/power_test.go`: 29/30/31/34 blocked, 35/36 allowed,
charging/AC/unknown exempt, 30% does not stop, 29% does); the stop
monitor relabels only a runner `cancel` from a confirmed buffered
monitor cause and only while the parent context is alive
(`tick.go:358-360`), so `cap` is preserved and no `killed_by` is
fabricated — spec §9 honoured; Win32 layouts are correct
(`LASTINPUTINFO` 8 bytes with `cbSize` set, `internal/idle/idle_windows.go:30-33`;
`SYSTEM_POWER_STATUS` 4 bytes + 2×`uint32`, `power_windows.go:23-30`);
the `uint32` tick subtraction is the standard modulo-2³² idiom and is
correct for any idle < 49.7 days regardless of uptime; LazyDLL failure
paths fail closed (zero time / `Unknown` + error); `AWAY_FAKE_IDLE=1`
wins over both real sources and is named in `gate_mode`
(`internal/cli/tickall.go:105-140`).

No BLOCKER was found on the normal paths. The verdict is
CHANGES-NEEDED for two majors: a sentinel-value bug in the charging
test (F1) and a dead, untested, localized-prose sleep parser shipped
in this wave while the frozen `HibernateIdleSeconds` is never
populated (F2). The remaining findings are minor/test-strength items.

## Findings

### F1 (major, battery policy) — `BatteryFlag` 255 (unknown) is read as "charging"

`internal/power/power_windows.go:33` tests charging as a bitmask:
`BatteryFlag&0x08`. But `BatteryFlag == 255` is the documented
*unknown* sentinel, not a mask — and `255 & 0x08 != 0`. So a reading
with unknown flag bits, a known percent (say 29%), AC offline, is
mapped to `Charging: true` (`power_windows.go:44-52`) and thereby
exempted by both percent rules (`power.go:61`, `power.go:72-75`):
a run starts at 29% and never stops. The exemption in spec §7.1 is
for *confirmed* charging and for unknown *percent* (255 percent →
`Unknown`, handled correctly at `power_windows.go:48-52`); unknown
flag ≠ confirmed charging. This only bites when flag=255 accompanies
a valid percent, which is why it is major, not blocker — but it is a
one-line sentinel bug in the exact policy under review. Fix: treat
`BatteryFlag == 255` as charging=false before the bit test (and
decide/document `ACLineStatus == 255` explicitly — currently treated
as on-battery, which is the safe direction for start/stop, worth a
comment). The mapping in `Status()` is currently untestable (direct
proc call, no test coverage of `windowsChecker` at all); extract a
pure `systemPowerStatus → job.PowerStatus` mapping and table-test the
255 cases, as the policy tables already do for `StartAllowed`.

### F2 (major, spec §7.1/§7.2, dead + untested code) — sleep/HIBERNATEIDLE parser is unwired, localized-prose-based, and `HibernateIdleSeconds` is never populated

`power_windows.go` never sets the frozen `PowerStatus.HibernateIdleSeconds`
(`internal/job/job.go:97`) — it is always 0. The HIBERNATEIDLE query
instead lives in `internal/power/sleep.go`, but `QuerySleep` /
`SleepWarnings` / `ParseSleepQuery` / `Describe` have **no production
caller anywhere in this branch** (grep-verified) and **no tests**.
Worse, the parser contradicts its own spec basis: §7.1 and §12 item 7
require HIBERNATEIDLE read via `CallNtPowerInformation`/registry GUID
values, "never parse localized `powercfg` prose", yet
`sleep.go:39-40,91` regex-anchor on the English labels
`Current AC/DC Power Setting Index:` and the segment terminator
`power setting guid:` (despite the comment at `sleep.go:81-83`
claiming segmentation is by GUID text only), and `sleep_windows.go`
shells `powercfg` output. On a localized Windows that parsing yields
nil indexes → no warnings (fail-safe, warn-only, zero gate impact —
hence not a blocker), but the code as merged is dead, untested, and
spec-noncompliant. Sub-bug: in the unknown-source branch
(`sleep.go:137-142`) standby/hibernate fall back to the DC index but
the lid value does not, so the "either index warns" comment is false
for LIDACTION. Either wire this properly (GUID/value reads, tests,
a real caller in `add`/`status`) or defer it explicitly — do not
merge a dead parser.

### F3 (minor, drift) — tick start gate duplicates the battery policy; warn-once only fires at the start gate

`tick.go:312` re-implements `power.StartAllowed`
(`power.go:60-62`) with a hard-coded `>= 35` instead of calling it /
using `BatteryStartPercent`. The two expressions are identical
today; the duplication is pure drift risk in the policy this wave
exists to own. Similarly, `WarnUnknownOnce` is invoked only from the
start gate (`tick.go:313-319`): an unknown percent that first appears
mid-run (stop-monitor polls at `stop.go:80` never warn) produces no
warning unless a later start gate in the same session reads unknown.
Spec §7.1 wants warn-once per session on unknown; add the call on
the monitor path too (or document why start-gate-only is intended).

### F4 (minor, test strength) — key constants are mirrored, not pinned, by the tracker/stop tests

The prompt for this wave rightly insists tests prove behaviour over
restating code. The power tables do this well (literal percents).
The tracker/stop tests partially do not: `tracker_test.go:76,84,100`
derives expectations from `ActivityStopAfter`/`ActivityGap`
themselves, so changing 5 min → 10 min or 60 s → 10 min keeps those
tests green; the stop integration tests override `StopPoll` to
10 ms/5 ms and would still pass with `LowReadingsToStop` = 3 or
`ActivityStopAfter` = 10 min (the always-low fake eventually fires;
the accelerated clock eventually fires). Nothing pins: stop spacing
= 10 s (`StopPoll`), exactly 2 low readings, activity stop at
exactly 300 s. (The 60 s gap *is* partly pinned by literals —
59 s current / 61 s new-run in `tracker_test.go`.) Add literal
timeline assertions (299 s no-stop / 300 s stop; one low reading at
StopPoll spacing does not fire — flappy covers ≥2 already).
Relatedly, the `LowReading` assertion inside the `StopReason` table
(`power_test.go:68-70`) is tautological given
`LowReading == (StopReason == "battery")` (`power.go:101-103`) and
adds no independent coverage.

### F5 (minor, test strength/races) — parent-shutdown test does not stage its claimed race; fakes have unsynchronized cross-goroutine access; cap-preservation untested

`TestStopMonitorParentShutdownStaysCancel` uses `StopPoll: 100ms`
but cancels the parent (in the runner) immediately, so the monitor
very likely polls zero times — the comment "even though the battery
monitor has seen low readings" (`stop_test.go:146-149`) is not what
the test stages. The interesting races — monitor fired, then parent
dies before the runner returns; monitor fired while runner reports
`cap` (must stay `cap`, `tick.go:358` requires `KilledByCancel`) —
are untested. Extract the relabel decision into a pure helper and
table-test it (cause × parent-alive × runner label). Separately,
`activeIdle.offset` is written by the runner goroutine
(`stop_test.go:193-195`) while the monitor goroutine reads it via
`LastRealInput`, and `fakeClock.now` is mutated by `now()` readers
across goroutines — unsynchronized, would trip `-race` (not runnable
here, see Verification). Use atomics/mutexes in the fakes. (The
`lowAfterStart.calls` counter is safe by happens-before through
goroutine launch/join; `offset` is not.)

### F6 (minor, wiring honesty) — `gate_mode` is derived from GOOS/env, not from the wired implementation; wiring test assumes Windows and inherits ambient env

`idlePowerModes()` (`tickall.go:110-118`) computes mode strings from
`runtime.GOOS` + env, duplicating the dispatch inside
`idle.Source()`/`power.Checker()` (`power.go:40-45`). Accurate today
because the constructors are fixed, but the substituted sources in
`TestTickAllFailClosedSourcesPin` still log `idle=lastinput_info`
while a zero-time fake is wired — and the test enshrines that
mismatch (`wiring_test.go:154-155`). That test also never clears
`AWAY_FAKE_IDLE` (ambient env would flip it to the fake path; the
sibling test at `wiring_test.go:176` does clear it) and asserts the
Windows mode strings unconditionally, unlike
`TestTickAllGateModeNamesRealSources` which branches by GOOS — it
would fail on a Linux test host. Tie the mode to the actual source
(type switch / constructor-reported mode) at least for the fake
seam, and make the pin test platform-branch like its sibling.

### F7 (minor, tracker contract edges) — `NewTracker` does not enforce non-nil; tracker lifetime comment vs per-cycle recreation

`tracker.go:27-28` claims "New enforces that [non-nil Source]" —
`NewTracker` (`tracker.go:42-44`) performs no check, and a nil source
panics on first `Observe`. Production is safe (`tick.go` only builds
it when `opts.Idle != nil`), but the documented contract is false.
Also `stop.go:119-121` says the tracker "lives across jobs" — true
only within a cycle; `tick.go:224` recreates it every cycle. That is
harmless here (the 10-minute idle start gate makes any pre-cycle
activity run expired by construction), but the comment should say
per-cycle. Edge in the Windows source: `dwTime == 0` (no input event
recorded since boot) is not mapped to the frozen zero/unknown; it
returns boot time, so a never-touched, long-up session reads as
"idle since boot". Defensible semantics, but it deserves an explicit
comment/decision against the prompt's "zero = fail closed".

### F8 (minor, stale comments) — `tick.go` package/Options docs still describe the pre-wave-E placeholders

`tick.go:29-33` ("Without it the CLI wires fail-closed placeholders
(D35b)") and `tick.go:90-94` ("production CLI wires fail-closed
placeholders… wave E plugs the real sources") are now false —
`cli/tickall.go` wires the real sources. Update to point at
`gate_mode`/`gate_idle`/`gate_power_error` loudness. (The idle.go
header's v1.1 injected-input TODO and the `stop.go` design comments
are accurate and kept.)

## What was checked and found sound

- Frozen contract match: `internal/job` untouched; both seams
  compile-checked into `job.IdleSource`/`job.PowerChecker` at the
  `idle.Source()`/`power.Checker()` return types; `KilledBy`
  vocabulary (`cap`/`cancel` from runner, `battery`/`activity` only
  via tick relabel, `tick.go:358`) matches `job.go:58,81` and spec §9.
- Battery: start ≥35 discharging-only, stop <30 after 2 consecutive
  monitor polls a `StopPoll` (10 s) apart, low-streak reset on any
  non-low (charging/AC/unknown/error), checker error never stops a
  running job (`power.go:71-79`, `stop.go:79-90`) — all as specified.
- Idle/activity: zero → not idle (fail closed); 60 s gap with `>`
  boundary (exactly 60 s stays in-run); stop only for the *current*
  run at ≥5 min while the last event is within the gap; expired runs
  never fire (`tracker.go:51-85`); epoch stub/fake correctly never
  fires activity stops.
- Stop monitor lifecycle: buffered cause channel (send never blocks),
  `cancel` + `done` wait on every wired path (`tick.go:351-357`),
  inert (nil,nil,nil) when no seams wired, no goroutine leak on
  normal/error returns (a panicking runner would strand the watcher,
  but the process is dying anyway).
- Windows: struct sizes/alignment correct, `cbSize` set before call,
  `GetTickCount64` truncation idiom correct, failure returns map to
  fail-closed zero/unknown; no new dependencies (`go.mod` unchanged).
- `GOOS=linux` build+vet pass for `internal/...` + `cmd/...`
  (pre-existing spike-tool failure under `./...` noted above).
