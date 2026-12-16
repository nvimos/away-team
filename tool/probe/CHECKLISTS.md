# W0 probe — live checklists

> **Q3-Q6 BUILT, NOT RUN:** The keyboard/mouse injected-flag, hook-interaction,
> and activity-grace probe checks (spec section 12 items 1-3 and 6) now have
> buildable probe code under `tool/probe/hooks/` (legacy path name). Live checks
> are run by the Project Director or by an away job through `make
> research-probe` (Project Director, 2026-12-15).

**Author:** DeepSeek V4.1 Flash Free (`opencode/deepseek-v4.1-flash-free`)

**Q3-Q5 status: DONE (Project Director, 2026-12-15),** live run
`make research-probe real=1`, all checks pass:

- Calibration measured the layout's key codes (d=0x47, e=0x4b, f=0x45).
  No layout is assumed.
- Q3: SendInput, SendEvent, Send, Send {Raw} and SendText (VK_PACKET 0xe7) are
  all `injected=true flags=0x10`. SendPlay sends nothing (blocked on Windows).
  Real keys are `injected=false flags=0x0`.
- Q4: AHK Click, Click Right and Send {Click} are `injected=true flags=0x1`.
  Real clicks are `injected=false flags=0x0`.
- Q5: the hook and the input box both got abc123{Enter} complete and in
  order. The text is the same with and without the hook.
- Lower-IL injection (0x02) was not exercised: no lower-integrity injector
  was run.

**Other checks: built, NOT run.** Every check below takes over the Project Director's
machine (sleep, input, desktop). Live checks are run by the Project Director or
by an away job on the machine (Project Director, 2026-12-15). An away job runs
them unattended; when a check needs real hardware input it cannot supply (a
physical key or click), it records the partial results and notes the skipped
hardware reference instead of blocking. The PM records results in
`progress.md`; this file stays the checklist, not the result log.

Why these need the interactive desktop: the probe code is a Windows low-level
keyboard/mouse hook (`WH_KEYBOARD_LL`/`WH_MOUSE_LL`) that only receives events
from the active desktop session; the checks compare injected keys (AutoHotkey
sends) with real hardware keystrokes, which unit tests cannot produce. The
current v1 away build does not use these hooks — they are only for the v1.1
input-hook work, gated on these probe results.

Rules for whoever runs a check:

- Project Director present, work saved, machine on AC, no away job running.
- Away job: run through `make research-probe`; record partial results when
  real hardware input is required and note what was skipped.
- One section at a time. Stop at the first failure and record what was seen.
- Record exact wall-clock times, the exact command lines, and raw tool output.
  Do not translate or parse localized Windows text; paste it.
- Restore every machine setting changed here (sleep timeouts, task, files).
- Delete helper processes and logs afterwards; confirm none remain.

---

## Q2 — SetThreadExecutionState holds off sleep (D8)

**Question:** does `ES_CONTINUOUS|ES_SYSTEM_REQUIRED` on a long-lived, locked OS
thread keep the machine from sleeping for the run, while deliberately not
keeping the display on, and does `Release` restore normal sleep?

**Code built (not run):** `tool/probe/sleep/sleep_windows.go` and
`tool/probe/sleep/cmd/hold`.

### Preconditions and setup

1. Project Director at the machine; AC connected; sleep timeout currently known.
2. Save the current sleep settings before changing them, for example:
   ```powershell
   powercfg /query SCHEME_CURRENT SUB_SLEEP STANDBYIDLE
   ```
   Paste the output; labels may be localized.
3. In an **elevated** PowerShell, shorten the sleep timeout so a failure shows
   up quickly:
   ```powershell
   powercfg /change standby-timeout-ac 1
   ```
4. Record a baseline sleep-event count (Kernel-Power event 42 means the system
   entered sleep):
   ```powershell
   (Get-WinEvent -FilterHashtable @{LogName='System'; ProviderName='Microsoft-Windows-Kernel-Power'; Id=42} -ErrorAction SilentlyContinue | Measure-Object).Count
   ```
5. Build the holder:
   ```powershell
   go build -o "$env:TEMP\away-probe-sleep-hold.exe" ./tool/probe/sleep/cmd/hold
   ```

### Run

6. Start the holder in a normal PowerShell and note the time:
   ```powershell
   & "$env:TEMP\away-probe-sleep-hold.exe" -duration 10m
   ```
   Expected output: `holding ES_CONTINUOUS|ES_SYSTEM_REQUIRED ... display not requested`.
7. Do not touch keyboard or mouse. Leave it alone for at least 3 minutes.
8. In the elevated window, during the hold:
   ```powershell
   powercfg /requests
   ```
   Expected: a SYSTEM request attributed to `away-probe-sleep-hold.exe`. Paste
   the raw block. (The display may turn off; that is allowed and expected.)
9. After the hold says `released`, leave the machine idle for 2–3 minutes.
10. Re-count event 42. Expected: no new 42 during the hold; at least one new 42
    after release (the machine actually sleeps again).
11. Wake the machine, restore the original timeout, e.g.
    `powercfg /change standby-timeout-ac <original-minutes>`, and confirm with
    `powercfg /query`.
12. Remove the built exe.

### Pass / fail

- PASS: no new sleep event during the hold, `powercfg /requests` shows the
  request, release restores sleep within the shortened timeout.
- FAIL: system sleeps (event 42) while the holder runs; the holder dies early;
  the request survives after release; or the display requirement was
  unexpectedly held (it must not be).

### What this does NOT prove

- Lid-close, hibernate, or Modern Standby behaviour; only the AC standby path
  tested above.
- That another away component called Hold on the right thread; only the probe
  holder's own thread is locked here.
- Behaviour across a user logoff or task kill; Release is best-effort then.

---

## Q3 - Keyboard injected flag (spec section 12 item 1)

**Question:** which AHK SendInput / SendEvent / SendPlay modes set
`LLKHF_INJECTED` (0x10) (and `LLKHF_LOWER_IL_INJECTED`, 0x02) on a
keystroke? This gates the v1.1 hook work: only events with neither injection
bit are treated as real user input.

**Code built (not run):** `tool/probe/hooks/decode.go` (pure decoders,
unit-tested on every OS) and `tool/probe/hooks/` (Windows-only
`WH_KEYBOARD_LL` logger, `cmd/hooks`).

**Interactive runner:** `make research-probe` (Q3 portion) builds the
logger, detects AutoHotkey (PATH/known locations), runs all six send modes
(`SendInput`, `SendEvent`, `SendPlay`, `Send`, `SendRaw`, `SendText`) one key
per mode, prompts for a real hardware key reference, parses the log, and
prints `injected`/`flags` per mode. Temp output stays under `%TEMP%`.

### Preconditions and setup

1. Project Director at the machine; save work; no away job running.
2. Run `make research-probe` (it builds the logger and detects AutoHotkey).
   Manual fallback:
   ```powershell
   go build -o "$env:TEMP\away-probe-hooks.exe" ./tool/probe/hooks/cmd/hooks
   ```
3. AutoHotkey v2 installed. The runner sends one key per mode:
   `SendInput a`, `SendEvent b`, `SendPlay c`, `Send d`, `SendRaw e`,
   `SendText f`.
4. Output log under `%TEMP%\away-probe-interactive\hooks.log`.

### Run

5. Start the logger (the runner does this):
   ```powershell
   & "$env:TEMP\away-probe-hooks.exe" -duration 60s -out "$env:TEMP\hooks-q3.log"
   ```
   Expected first line: the tab-separated header
   `ts kind event injected vk scan button x y flags`.
6. While it runs, trigger the AHK script (each mode once). Do not type on
   the real keyboard during the run if you want a clean record, or do, to
   contrast hardware vs injected lines.
7. Wait for the logger to exit (or press Ctrl-C). Inspect the log:
   ```powershell
   Get-Content "$env:TEMP\hooks-q3.log"
   ```
8. For each AHK mode, find the corresponding `WM_KEYDOWN` line and read its
   `flags` column and `injected` column.

### Pass / fail

- PASS: the log shows one line per injected keystroke with `injected=true`
  where the flag carries 0x10 (and possibly 0x02), and hardware keystrokes
  show `injected=false` with neither bit. The exact set of modes that set
  0x10 is recorded in `progress.md`.
- FAIL: the logger exits early, drops events, does not call
  `CallNextHookEx` (system input stalls), or the flags column is missing the
  0x10 bit for modes the Project Director expected to be injected.

### What this does NOT prove

- Does not prove the v1.1 hook survives a locked/idle desktop or a
  300 ms watchdog reinstall; that is a separate check.
- Does not prove injected input is excluded from activity accounting; that
  needs Q6 and the v1.1 integration.
- Does not run on a machine without an interactive desktop and AHK.

---

## Q4 - Mouse injected flag (spec section 12 item 2)

**Question:** does an AHK-injected click set `LLMHF_INJECTED` (0x01) (and
`LLMHF_LOWER_IL_INJECTED`, 0x02)?

**Code built (not run):** same as Q3.

**Interactive runner:** `make research-probe` (Q4 portion) runs `Click`,
`Click "Right"` and `Send "{Click}"`, prompts for a real click, parses
`WM_*BUTTONDOWN` lines, and prints `injected`/`flags`.

### Preconditions and setup

1. Project Director at the machine; save work; no away job running.
2. Run `make research-probe` (Q4 portion).
3. AHK click scripts (the runner uses these):
   ```ahk
   Click
   Click "Right"
   Send "{Click}"
   ```
4. Output file, e.g. `$env:TEMP\hooks-q4.log`.

### Run

5. Start the logger:
   ```powershell
   & "$env:TEMP\away-probe-hooks.exe" -duration 60s -out "$env:TEMP\hooks-q4.log"
   ```
6. Trigger the AHK click while it runs.
7. Let it exit; inspect the log for `WM_LBUTTONDOWN` / `WM_LBUTTONUP` lines.

### Pass / fail

- PASS: the injected click's lines show `injected=true` with 0x01 (and
  possibly 0x02) in `flags`; a real mouse click shows `injected=false`.
- FAIL: no event recorded, `injected=false` for the AHK click, or the
  logger stalls input.

### What this does NOT prove

- Does not prove multi-button, wheel, or move injection; only one click
  path is exercised.
- Does not prove the decoder's lower-IL handling matches a real lower-IL
  injector; that bit is observed, not synthesized here.

---

## Q5 - Hook interaction (spec section 12 item 3)

**Question:** does an AHK SendInput sequence complete and in order while the
low-level hook is installed, versus uninstalled?

**Code built (not run):** same as Q3.

**Interactive runner:** `make research-probe` (Q5 portion) runs the sequence
`SendInput "abc123{Enter}"` twice — baseline (no hook) and installed (hook) —
into the probe's own input box (`tool/probe/inputbox`, window class
`AwayProbeInputBox`). For both runs it captures the box's final text and the
keys the box received, compares them with the installed hook log's
`WM_KEYDOWN` vk order (expected codes from the current keyboard layout), and
reports pass/fail per check. Each AHK script runs with a hard 15 s timeout;
its script, stdout and stderr stay in `ahk/<nn>-<name>.*` under the temp
folder, and a failed run prints `ahk-failed`. `make research-probe real=1`
adds the real key/click reference steps to Q3/Q4.

### Preconditions and setup

1. Project Director at the machine; save work; no away job running.
2. Run `make research-probe` (Q5 portion).
3. An AHK script sending a known sequence, e.g.
   ```ahk
   SendInput abc123{Enter}
   ```
4. Two output files, one per run.

### Run

5. **Uninstalled baseline:** run the AHK script with no logger running;
   note whether the full sequence arrives in the target window.
6. **Installed:** start the logger, then run the same AHK script; capture
   the log.
7. Compare the logged `WM_KEYDOWN`/`WM_KEYUP` sequence (vk + order) against
   the uninstalled baseline and against the characters AHK intended.

### Pass / fail

- PASS: installed and uninstalled runs deliver the same complete, in-order
  sequence; the log contains every key with no drops or reordering.
- FAIL: missing keys, reordering, doubled events, or the target application
  receiving a different sequence with the hook installed.

### What this does NOT prove

- Does not prove behaviour on a locked desktop (the hook callback still
  fires, but the target window may not receive input).
- Does not prove the 300 ms watchdog or reinstall path.

---

### Q3-Q5 away-job re-run (2026-12-16)

Run by an away job on the interactive desktop with AutoHotkey v2 installed.
Command: `make research-probe` (without `real=1`, so the hardware reference
steps were skipped and reported as `skipped real-input reference`). Exit 0.

```
Calibration: sent [abcdef123], box got [abcdef123]
  a=0x41 b=0x42 c=0x43 d=0x47 e=0x4b f=0x45 1=0x31 2=0x32 3=0x33
Q3 input box text: [abdef]
  SendInput (a)   vk=0x41  injected=true  flags=0x10
  SendEvent (b)   vk=0x42  injected=true  flags=0x10
  SendPlay (c)    vk=0x43  (none, expected: SendPlay is blocked on Windows)
  Send (d)        vk=0x47  injected=true  flags=0x10
  SendRaw (e)     vk=0x4b  injected=true  flags=0x10
  SendText (f)    vk=0xe7  injected=true  flags=0x10
Q4 results (mouse button-down lines):
  captured 3 button-down events
    WM_LBUTTONDOWN injected=true  flags=0x1
    WM_RBUTTONDOWN injected=true  flags=0x1
    WM_LBUTTONDOWN injected=true  flags=0x1
Q5 comparison:
  expected      : 0x41,0x42,0x43,0x31,0x32,0x33,0xd
  hook saw      : 0x41,0x42,0x43,0x31,0x32,0x33,0xd
  box baseline  : 0x41,0x42,0x43,0x31,0x32,0x33,0xd
  box installed : 0x41,0x42,0x43,0x31,0x32,0x33,0xd
  RESULT: PASS
```

Result: PASS (partial, same as the Project Director run). Skipped: real hardware
key/click reference lines (no physical input available to the away job);
lower-IL injection (no lower-integrity injector run). Temp folder and probe
exes removed; no probe processes or windows left open; temp-folder count
unchanged (272).

## Q6 live check: v1.1 production hook source (TASK-338, 2026-12-15)

Run by an away job on the interactive desktop with AutoHotkey v2 installed.
Command: a temporary live-check program (removed after the run) imported
`away/internal/idle`, called `idle.Source()`, polled `LastRealInput()` every
50 ms for 8 s, and logged hook events through `idle.SetHookLogger`; AHK
`SendInput "x"` targeted `tool/probe/inputbox` (window class
`AwayProbeInputBox`) at ~2 s into the run.

Raw output:

```
AHK_EXIT=0
--- livehook stdout ---
source_mode=hook_input
t=0ms last_real_input=2026-12-15T19:22:27.7965275+01:00
changes=0
hook_log t=+-499ms hook_installed keyboard=true mouse=true
--- livehook stderr ---
--- inputbox keys ---
40	ready	away-probe-input
2390	WM_KEYDOWN	0x58
2390	WM_CHAR	0x78
8957	exit	stop-file
```

Result: PASS (partial). `SourceMode()` reports `hook_input`; both hooks
installed; the AHK-injected key reached the input box (`WM_KEYDOWN 0x58`),
and `LastRealInput()` did not move (`changes=0`), so injected input is not
counted as activity. The 8 s run covered ~26 watchdog ticks with no
`hook_reinstalled` event. Skipped: a real hardware key/click reference
(no physical input available to the away job) and the 5-minute live grace
window (pinned by unit tests `TestTrackerShouldStop*`). Temp files removed.

## Q7 hook callback latency (TASK-362, 2026-12-16)

Probe: `tool/probe/hooks/cmd/latency` (built from `tool/probe/hooks`),
run by an away job on the interactive desktop. It installs a low-level
keyboard hook, injects `A` key down/up with `keybd_event` for 2 s per
mode and records callback work before `CallNextHookEx` with
QueryPerformanceCounter. "before" formats a timestamp and flushes a log
line inside the callback (the old probe style); "after" mirrors the
production callback (atomic timestamp + injected-bit test only).
`CallNextHookEx` itself is outside the sample: downstream third-party
hooks dominate whole-chain time, but away always calls it.

Command:

```
go build -o "$env:TEMP\away-probe-latency.exe" ./tool/probe/hooks/cmd/latency
& "$env:TEMP\away-probe-latency.exe" -duration 2s
```

Raw output:

```
mode=before samples=952 p50_us=29.3 p99_us=128.1 max_us=1870.6 p99_under_1ms=true
mode=after samples=950 p50_us=0.5 p99_us=1.1 max_us=63.2 p99_under_1ms=true
```

Result: PASS. The after callback p99 is 1.1 us (target under 1 ms); the
before logging callback is ~100x slower at p99 (128 us) and had a
1.87 ms tail spike. Unit test `TestHookCallbacksAllocateZero` pins zero
allocations per callback; the hook thread only pumps messages, with the
watchdog on its own goroutine and logging on a queued logger goroutine.
Temp probe exe removed after the run.

## Q6 - Activity grace (spec section 12 item 6)

**Question:** with real hardware input, under 5 minutes of input followed by
leaving does not stop a job; over 5 minutes does. In v1 the detector is
`GetLastInputInfo` plus a 5-minute grace; once hooks land, injected input
must not count as activity.

**Code built (not run):** the decoder in `tool/probe/hooks/decode.go` (so
injected events can be excluded), plus the existing `GetLastInputInfo` path in
the frozen `internal/*` (not touched by this probe).

### Preconditions and setup

1. Project Director at the machine on AC; save work; no away job running.
2. A real away job running with a known idle/cap policy, or the equivalent
   manual reproduction the Project Director uses.
3. A way to produce real hardware input (keyboard/mouse) for a measured
   duration, then stop.
4. A timer.

### Run

5. Start a job that would be stopped by activity.
6. Produce real hardware input for **under 5 minutes**, then leave the machine
   idle. Record wall-clock times.
7. Observe: the job must NOT be stopped.
8. Repeat with real hardware input for **over 5 minutes**, then leave idle.
9. Observe: the job IS stopped (activity detected).
10. (Hooks variant, once v1.1 lands) repeat steps 6-9 but with an injected
    input stream instead of hardware: injected input must NOT count as
    activity at any duration.

### Pass / fail

- PASS: under 5 minutes of real input does not stop the job; over 5 minutes
  does; injected input (per the decoder) never counts as activity.
- FAIL: either threshold behaves backwards, or injected input stops a job.

### What this does NOT prove

- Does not prove the exact policy for a sustained non-away injected stream
  (open design point, W5); only that injected bits are decodable.
- Does not prove behaviour across RDP / pen / touch / on-screen keyboard,
  which set the injected bit (D23 caveat); those are documented, not tested
  here.
- Does not modify or exercise `internal/*` (frozen for this probe).
