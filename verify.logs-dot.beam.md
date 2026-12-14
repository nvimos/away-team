# Verification: TASK-334 `away logs .` (beam-contributor)

Binary built: `go build -o C:\Users\jazzo\AppData\Local\Temp\opencode\away-dot.exe ./cmd/away` (worktree `C:\Users\jazzo\ws\nvimos-away-team-logs-dot`, commit `acbde0e`). Note: the prompt's `go build -o <temp>\away-dot.exe .` does not build (no Go files in repo root); `./cmd/away` was used. State exercised via `LOCALAPPDATA` override to fresh temp dirs; never the real state dir.

Deviations:
- Build command deviation: root `.` has no Go files, so used `./cmd/away` instead of `.`.

Checks:
1. PASS — one job: `away logs .` (exit 0) byte-identical to `away logs <id>`; `away logs . -1` (exit 0) identical to `away logs <id> -1` with stderr `away logs: showing -1`; never-run job prints `no run log recorded for <id>: it has not run yet` (exit 0).
2. PASS — several jobs in A: `away logs .` (exit 0) stdout equals `list --logs .` (A only) and stderr exactly `away logs: 2 jobs in this folder; name one to read a log`; `away logs -l .` (exit 0) same stdout, empty stderr; `away logs . -1` (exit 2); folder B not present.
3. PASS — empty folder: `away logs .` (exit 0) stdout `no jobs in this folder`, no state file created; `away logs -l .` (exit 0) stdout `no run logs found`.
4. PASS — guards: `away logs . --prune --keep 1` (exit 2); `away logs ./` (exit 1); `away logs ..` (exit 1); `away logs <id>` (exit 0) unchanged.
5. PASS — subfolder: job in a subfolder of cwd does not appear in `away logs .` (exit 0, `no jobs in this folder`) nor `away logs -l .` (exit 0, `no run logs found`).
6. PASS — completion: `away __complete logs ""` (exit 0) contains `.` and the job ids; `away __complete cancel ""` (exit 0) does not contain `.`.
7. PASS — `go vet ./...` (exit 0) and `go test ./internal/cli/ -run 'TestLogsDot' -count=1` (exit 0, 7 tests pass) from the worktree.

VERDICT: PASS
