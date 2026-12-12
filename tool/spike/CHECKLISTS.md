# W0 spike — owner-gated live checklists

> **Q3-Q5 NOT BUILT:** The injected-flag (keyboard, mouse), hook-interaction,
> and activity-grace checks from spec section 12 items 1-3 and 6 remain open
> and are delegated to wave E.

**Author:** DeepSeek V4.1 Flash Free (`opencode/deepseek-v4.1-flash-free`)

**Status: built, NOT run.** Every check below takes over the owner's machine
(sleep, input, desktop). Per the brief §6/§8 and spec §12 items 1–3 and 6, run
one only when the owner says so in that request. Building the check is not
permission to run it. The PM records results in `progress.md`; this file stays
the checklist, not the result log.

Rules for whoever runs a check:

- Owner present, work saved, machine on AC, no away job running.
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

**Code built (not run):** `tool/spike/sleep/sleep_windows.go` and
`tool/spike/sleep/cmd/hold`.

### Preconditions and setup

1. Owner at the machine; AC connected; sleep timeout currently known.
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
   go build -o "$env:TEMP\away-spike-sleep-hold.exe" ./tool/spike/sleep/cmd/hold
   ```

### Run

6. Start the holder in a normal PowerShell and note the time:
   ```powershell
   & "$env:TEMP\away-spike-sleep-hold.exe" -duration 10m
   ```
   Expected output: `holding ES_CONTINUOUS|ES_SYSTEM_REQUIRED ... display not requested`.
7. Do not touch keyboard or mouse. Leave it alone for at least 3 minutes.
8. In the elevated window, during the hold:
   ```powershell
   powercfg /requests
   ```
   Expected: a SYSTEM request attributed to `away-spike-sleep-hold.exe`. Paste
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
- That another away component called Hold on the right thread; only the spike
  holder's own thread is locked here.
- Behaviour across a user logoff or task kill; Release is best-effort then.
