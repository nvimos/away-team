# Research: Go `-H=windowsgui` `away.exe` with working CLI stdio

Researcher: `opencode-go/claude-haiku-5-5` (subagent, read-only research)
Spawn: `.prompts/2026-12-15-0000-research-haiku-gui-subsystem.md`
Status: research only. No code, ledger, or Backlog/OpenSpec files were edited. Nothing pushed.

## Summary

- A `-H=windowsgui` binary is a GUI-subsystem PE. Windows does not give it a console at start. Its `GetStdHandle` values are either 0 or unusable console handles unless the parent passed real pipes or files, so Go's `os.Stdin/Stdout/Stderr` are dead by default.
- Pipes and file redirects survive. Windows passes inherited handles to a GUI process the same way as to a console process. So `away list | more`, `away list > f.txt`, and `echo y | away x` already work without any console code. Only the "no usable handle" case needs help.
- The fix is a small, conditional `AttachConsole(ATTACH_PARENT_PROCESS)` at startup. It runs only when a standard handle is zero or unattached-console (`GetFileType == FILE_TYPE_UNKNOWN`). It never calls `AllocConsole` for `tick-all`. It re-opens `CONIN$`/`CONOUT$` only for the handles that needed it, and keeps the redirected ones.
- Task Scheduler launches with no parent console, so `AttachConsole` fails with `ERROR_INVALID_HANDLE`. Doing nothing in that case is correct: no window, no hang, and `tick-all` logs to its run log.
- Background `away run` child keeps `CREATE_NO_WINDOW` and nil stdio. Go maps nil stdio to `NUL` (FILE_TYPE_CHAR), so the child never attaches.
- Recommendation: the single-binary design below. The test matrix is in section 6. Verify on Windows before merging.

## 1. How `-H=windowsgui` changes the process

Source (Win32 docs, `AttachConsole`): "This function is primarily useful to applications that were linked with /SUBSYSTEM:WINDOWS ... In that instance, the standard handles retrieved with GetStdHandle will likely be invalid on startup until AttachConsole is called. The exception to this is if the application is launched with handle inheritance by its parent process." <https://learn.microsoft.com/en-us/windows/console/attachconsole>

Source (StackOverflow, kostix, accepted answer, Go `-H=windowsgui`): a GUI-subsystem process has its three standard handles closed and is not associated with any console, "no matter if you run it from the console or not". A console-subsystem exe launched without a console gets a new one forced on it. <https://stackoverflow.com/questions/23743217/printing-output-to-a-command-window-when-golang-application-is-compiled-with-ld>

Go linker: `-H=windowsgui` only sets the PE subsystem field. The Go runtime does not allocate a console. `os.Stdin/Stdout/Stderr` are built at init from `syscall.GetStdHandle`. With a 0 handle, writes fail silently (`fmt.Println` ignores the error), and `log` (which captures `os.Stderr` at init) also writes to a dead handle.

Per launch context (behavior from the sources above; item 3 needs a Task Scheduler test):

| Launch context | Parent console? | Std handles seen by GUI exe | What we need |
|---|---|---|---|
| cmd / PowerShell, no redirect | yes | 0 or unattached console handles | AttachConsole(parent) |
| `away x \| more`, `away x > f` | yes | pipe/file (inherited) for redirected handle; others as above | attach only for non-redirected handles |
| Explorer double-click | no | 0 | nothing; exit quietly |
| Task Scheduler (session 0 or user) | no | 0 | nothing; log to file |
| CreateProcess from GUI/CLI parent with NUL stdio | depends | NUL (FILE_TYPE_CHAR) | nothing |

Note the boku article (<https://www.boku.ru/2016/02/28/posting-to-console-from-gui-app/>) says a GUI exe run from cmd "receives handles to that console", but those handles "will not work, because the console itself is not attached". That matches the MS "invalid until AttachConsole" text.

## 2. AttachConsole vs AllocConsole; reopening std streams

`AttachConsole(ATTACH_PARENT_PROCESS)` (MS docs, <https://learn.microsoft.com/en-us/windows/console/attachconsole>):
- returns nonzero on success, zero on failure; `GetLastError` gives the reason.
- If the parent has no console: `ERROR_INVALID_HANDLE`.
- If this process is already attached to a console: `ERROR_ACCESS_DENIED`.
- A process can be attached to at most one console. `FreeConsole` detaches; `AllocConsole` makes a new one.

`AllocConsole` always creates a visible window. Never call it from `tick-all`; it would flash a console from the scheduler. For other interactive commands with no parent console (Explorer double-click), prefer silent exit to a new window. If a prompt is needed with no console at all, the prompt must fail fast (EOF/error), not hang.

Reopening the handles in Go (fixconsole, <https://github.com/apenwarr/fixconsole/blob/master/fixconsole_windows.go>):
1. Read `GetStdHandle(STD_*)` BEFORE calling `AttachConsole`. The fixconsole comment says `AttachConsole` resets all `GetStdHandle` values to the console, which would throw away redirects.
2. Call `AttachConsole(ATTACH_PARENT_PROCESS)`.
3. For each handle that was invalid (0, or unattached console), take the new value from `GetStdHandle` after attach, or open `CONIN$`/`CONOUT$`. For handles that were valid redirects (pipe, disk, NUL), restore the saved value.
4. Assign `os.Stdin/Stdout/Stderr = os.NewFile(uintptr(h), "...")` and keep the originals referenced so GC does not close fd 0/1/2 (fixconsole does this).
5. Also `syscall.SetStdHandle` so any child that inherits implicitly sees the same handles; and `log.SetOutput(os.Stderr)` since `log` captured the old stderr at init.

Other sources using the same approach: the LeviLauncher main.go (`redirectStandardStreamsToConsole`, `CONOUT$`/`CONIN$`, `SetStdHandle`, `log.SetOutput`), and the Jumbleview forum sample (`AllocConsole` + `GetStdHandle` + `os.NewFile`). <https://github.com/LiteLDev/LeviLauncher/blob/main/main.go>, <https://forum.golangbridge.org/t/no-println-output-with-go-build-ldflags-h-windowsgui/7633>

Pitfalls:
- `AttachConsole` fails when the parent has no console (Task Scheduler, Explorer). Treat it as "nothing to do", not an error to print.
- Do not overwrite a redirected stdout/stderr with `CONOUT$` (`away list > f.txt` must write to the file; the status message goes to the console only if stderr is still console).
- Interactive prompts need a real console stdin. A pipe or NUL stdin must not be replaced by `CONIN$`.
- `FILE_TYPE_CHAR` is both consoles and LPT/NUL. Do not use file type alone to detect a console. Use `GetStdHandle == 0` or `GetFileType == FILE_TYPE_UNKNOWN` (unattached console returns UNKNOWN per the boku article, and MS says UNKNOWN can also mean error, so check `GetLastError` if needed).
- After attaching, the console line mode may need `\n`→`\r\n` handling. fixconsole clears `DISABLE_NEWLINE_AUTO_RETURN`; check output alignment in a real console (item unverified here).
- Ctrl-C: attaching to the parent console means Ctrl-C from that console reaches this process. Ctrl-C handling is in the runtime and is not changed by attach. Test it.
- Console close: when the parent console closes, the attached process is terminated. Acceptable for a foreground command.
- Launching a GUI exe from cmd: cmd waits for the process (it does not return the prompt early). The boku/fixconsole comments mention "cmd returns immediately", which we did not confirm. PowerShell behavior is also unconfirmed; test it.

## 3. Task Scheduler / Explorer behavior

- The Task Scheduler process has no console. `AttachConsole` returns `ERROR_INVALID_HANDLE`, so the design does nothing. The GUI exe shows no window, and `tick-all` writes only to its run log.
- The exit code is returned normally to Task Scheduler. A GUI exe ends with `os.Exit(code)` like any exe.
- The existing launcher (`cmd/away-tick-hidden`) only proves a GUI launcher can start a console child with `CREATE_NO_WINDOW`. Folding into `away.exe` means `away.exe` must itself never open a console for `tick-all`.
- Explorer double-click: no console, nothing visible. Acceptable, since `away` with no args prints usage and exits. Consider documenting.

## 4. Known patterns for dual console/GUI Go binaries

- `-H=windowsgui` + `AttachConsole(ATTACH_PARENT_PROCESS)` + `os.NewFile` on the std handle: kostix (StackOverflow 23743217), Jumbleview (same thread), boku.ru article, forum.golangbridge.org sample.
- apenwarr/fixconsole: the most complete Go module. It preserves redirects (captures handles before attach), restores valid ones, and clears `DISABLE_NEWLINE_AUTO_RETURN`. <https://github.com/apenwarr/fixconsole>. It needs `github.com/apenwarr/w32` and `golang.org/x/sys/windows`. Using it would add a dependency, which this repo avoids.
- Repo preference (zero third-party deps): the stdlib `syscall` package is enough. `syscall.NewLazyDLL("kernel32.dll")` with `AttachConsole`, `GetStdHandle`, `GetFileType`, `SetStdHandle`, and `os.OpenFile("CONIN$"/"CONOUT$")` covers everything. `syscall.Syscall` returns an errno; check `r0==0` and read `err`.

Suggested stdlib-only helpers (sketch for the implementer, not code to paste):
- `kernel32 := syscall.NewLazyDLL("kernel32.dll")`; procs `AttachConsole`, `GetFileType`.
- `GetStdHandle` and `SetStdHandle` are in `syscall` (`syscall.GetStdHandle`, `syscall.SetStdHandle`).

## 5. Recommended minimal design for away

Build change:
- Makefile install target builds `away.exe` with `-ldflags "-H=windowsgui"`. Dev/test builds may stay console (`go test` and `go build` default). Document that `go run` and `go test` binaries are console, so the GUI build is only tested through the built `away.exe`.
- Remove `cmd/away-tick-hidden` and its build/install/enable references once `away.exe` launches `tick-all` directly (out of scope for this research; noted for the implementer).

Startup (Windows only, one file `internal/cli/console_windows.go` or similar; no-op on other OS):
1. At the top of `main`, before flag parsing: `ensureStdio(command)`.
2. For each of STD_INPUT, STD_OUTPUT, STD_ERROR: `h := syscall.GetStdHandle(id)`. `needs := h == 0 || GetFileType(h) == FILE_TYPE_UNKNOWN`. Save `h` for the others.
3. If no handle needs a console, return. This is the common case for redirects and for console launches, so existing behavior is unchanged.
4. If the command is `tick-all` (or any non-interactive internal command), return without attaching. It must never create or attach a console.
5. Otherwise call `AttachConsole(ATTACH_PARENT_PROCESS)`. On failure (`ERROR_INVALID_HANDLE` = no parent console), return silently. Do not `AllocConsole`. Commands that need input then fail with a clear error on EOF/invalid stdin rather than hang.
6. On success: restore saved valid handles with `SetStdHandle`; for each needing handle, re-open `CONOUT$`/`CONIN$` (or `GetStdHandle` after attach) and set `os.Stdout/Stderr/Stdin` via `os.NewFile`. Also `log.SetOutput(os.Stderr)`.
7. Background run child (`away run` child, `detach_windows.go`): keep `CREATE_NO_WINDOW` and nil stdio. Go passes NUL handles, which are FILE_TYPE_CHAR, so the child never attaches. Keep `HideWindow`.
8. Exit codes: unchanged. Errors go to stderr (console or redirected file). `tick-all` errors go to the run log only.

Why this is minimal:
- No change for console launches or pipes (the `needs` check is false).
- No console window ever created by `away`.
- No third-party deps.
- The attach path runs only for interactive use from a terminal that gave no handles, which is the only case that needs it.

Alternatives considered:
- Always `AttachConsole` at start: breaks redirects unless handles are saved and restored. Rejected as riskier.
- `AllocConsole` as fallback: pops a window for scheduler/Explorer. Rejected.
- Keep the launcher exe: works, but splits the binary. Rejected by the user's goal.
- Separate `-H=windows` build for CLI and `-H=windowsgui` for scheduler: possible but doubles artifacts; `away enable` would need to pick the right one. Not recommended.

## 6. Test matrix (Windows, must run on a real console)

A. Terminal (cmd.exe):
1. `away.exe list` prints, exit code `echo %errorlevel%` matches.
2. Interactive prompt (any confirmation in away): prompt appears, typed input is read, exit code correct.
3. Error path: non-zero exit code reaches `%errorlevel%`; error message visible on console.
4. Ctrl-C during a long command or prompt: process stops; exit code is `0xC000013A` (STATUS_CONTROL_C_EXIT) or equivalent; no hang.

B. Terminal (PowerShell 7 / Windows PowerShell):
5. `& away.exe list` prints; `$LASTEXITCODE` correct. Confirm whether pwsh waits for the GUI exe to finish before the next prompt (unconfirmed).
6. Interactive prompt and Ctrl-C as in 2 and 4.

C. Terminal (Windows Terminal, VS Code integrated terminal): same as 1–2 (ConPTY).

D. Pipes and redirects:
7. `away.exe list | findstr x`: output piped; exit code OK.
8. `away.exe list > out.txt`: file has output; console shows nothing extra.
9. `away.exe list 2> err.txt`: stderr to file; stdout to console.
10. `away.exe list > out.txt 2>&1`: both in file.
11. `away.exe list > nul`: no output, no crash.
12. `echo y | away.exe <prompt command>`: stdin from pipe is used; prompt does not reach the console.
13. `away.exe <prompt cmd> > out.txt` (stdout redirected, stdin console): prompt appears on console, output in file.
14. `away.exe list < nul`: stdin NUL, no hang.

E. Scheduler and detached launches:
15. Task Scheduler (`schtasks /run` and a scheduled trigger), user logged on: no console window appears; run log written; Last Run Result 0.
16. Task Scheduler "run whether logged on or not": same as 15, no console or window.
17. Explorer double-click `away.exe`: no window or console; quick exit; no crash.
18. `away run` background child: child has no window; child log written; parent exits and child keeps running (current behavior preserved).

F. Go tests:
19. `go test ./...` (console binary) still passes.
20. A new test builds the GUI-subsystem binary (`go build -ldflags -H=windowsgui`) and runs it with: nil stdio via `exec.Command` (no output expected), a pipe stdout buffer, a file redirect, and stdin from a buffer. Assert output, exit code, and no panic.
21. Unit test for the `needs` decision: fake handle values (0, FILE_TYPE_PIPE, FILE_TYPE_CHAR NUL, FILE_TYPE_UNKNOWN) return the expected action. Keep Win32 calls behind an interface so the decision is testable.
22. Already attached console (console build from cmd): `ensureStdio` is a no-op, no `ERROR_ACCESS_DENIED` noise.

G. Regression:
23. Non-Windows builds unchanged (`ensureStdio` is a no-op).
24. Output line endings in a real console look right (no staircase); compare to pre-change console build.
25. Old `away-tick-hidden.exe` removed or ignored; `away enable` installs and runs `away.exe tick-all` directly.

## Pitfalls checklist
- Keep saved std handles referenced so GC does not close fd 0/1/2.
- `log` captured `os.Stderr` at init: call `log.SetOutput` after reopen.
- `GetFileType` on an invalid handle returns UNKNOWN with an error; check `GetLastError` before treating it as "unattached console".
- Never `AllocConsole` from `tick-all`.
- `go run` and `go test` produce console binaries; test the GUI build through the built exe.
- cmd/PowerShell wait behavior for GUI exes is unconfirmed; test 5 decides the docs wording.

## Sources
- MS AttachConsole: <https://learn.microsoft.com/en-us/windows/console/attachconsole>
- MS GetFileType: <https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getfiletype>
- StackOverflow 23743217 (kostix, apenwarr): <https://stackoverflow.com/questions/23743217/printing-output-to-a-command-window-when-golang-application-is-compiled-with-ld>
- apenwarr/fixconsole: <https://github.com/apenwarr/fixconsole/blob/master/fixconsole_windows.go>
- boku.ru standard handles / AttachConsole: <https://www.boku.ru/2016/02/28/posting-to-console-from-gui-app/>
- Go forum sample: <https://forum.golangbridge.org/t/no-println-output-with-go-build-ldflags-h-windowsgui/7633>
- LeviLauncher main.go (CONOUT$/CONIN$, SetStdHandle, log.SetOutput): <https://github.com/LiteLDev/LeviLauncher/blob/main/main.go>

Not verified by a real Windows run: pwsh waiting behavior, Ctrl-C exit code under the GUI build, Task Scheduler no-window behavior, line-ending output, and the Go runtime's Ctrl-C handler being unaffected by a late attach. Items 4, 5, 15–16, 24 of the test matrix cover these.
