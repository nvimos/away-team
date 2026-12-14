# Review - PR-logs-dot (TASK-334 `away logs .`) - subq-savant

Reviewer: subq-savant (`opencode-go/subq-savant-1.4-free`), fresh context.
Worktree: `C:\Users\jazzo\ws\nvimos-away-team-logs-dot`, branch `PR-logs-dot` at `acbde0e`.
Range: `0cf0b08..acbde0e` - `29dd338` (sharing refactor) + `acbde0e` (feature).
Read: the diff, the touched files, TASK-334, `away-spec.md` section 3.
Ran in the worktree: `go vet ./...` (clean), `go test ./... -count=1` (all packages green), `gofmt -l` on the touched files (clean).

## Deviations from TASK-334

None in behaviour.

## Findings

MINOR `internal/cli/list.go:83-84` - `jobsInCurrentDir`'s comment calls it "the `.` selector shared by `list .` and `logs .`", but `runList` still resolves `.` inline (`internal/cli/list.go:183-190`) and only `cancel.go` calls the helper; the comment (and the `29dd338` subject "share the folder jobs ... filters") overstates what is shared. No behaviour impact.
MINOR `.prompts/2026-12-14-1248-builder-muse-logs-dot.md:129` - the builder's Response section is still "(pending)", so its reported commands and output cannot be checked from the file; I re-ran vet and the full suite myself instead (green).

## Checked against the review prompt

1. Semantics - `internal/cli/cancel.go:601-690` (`-l .` and the dot body form) and `:695-762` (single-job path is the unchanged id form): literal `.` only (any other arg still goes through `findJob`, including `./`, `..`, state words - pinned by `TestLogsDotEmptyFolder`); exact folder via `jobsInDir`; ids sorted (`list.go:102`); 0 jobs -> `no jobs in this folder`, exit 0; several + `-N` -> exit 2 with `away logs: several jobs in this folder; name one to read a log` + usage; several -> `printRunLogGroups(filterRunLogGroups(runlogs.List(dir), folderJobs))` plus the stderr hint, the same stdout path as `list --logs .`; one job -> the id path with clamp and `showing` line; `-l .` -> no hint, empty -> `no run logs found`.
2. `jobsInCurrentDir` (`internal/cli/list.go:88-104`) opens the store and uses `os.Getwd`; errors are reported `away logs: <err>` with `ExitRejected` (= 1). No state is created on the empty path: `openStore` only builds a struct (`internal/cli/cli.go:236-242`), `Store.Load` never writes (`internal/store/store.go:221-235`), `log.New` is lazy (`internal/log/log.go:46-48`); `TestLogsDotEmptyCreatesNoState` (`internal/cli/logs_dot_test.go:229-241`) asserts it.
3. Prune - `internal/cli/cancel.go:554-558` and `:569-573`: `logs . --prune --keep N` exits 2 before any pruning.
4. Completion - `internal/cli/completion.go:364-371`: `logs` offers `.` then the ids; `cancel`/`resume` offer ids only.
5. Help - `internal/cli/help.go:87-100`: the basic `-h` line stays within 24 lines (`TestHelpLevels`, `internal/cli/args_test.go:84-86`), `-hh`/`-hhh` name the dot forms; `logs --help` (`internal/cli/usage.go:27-90`) pins every new form.
6. Spec section 3 - `away-spec.md:86-90` (usage) and `:143-152` (dot paragraph, `-l .`, prune guard); consistent with the code.
7. Tests - temp state (`logsState`) + `chdir` with cleanup (`internal/cli/add_test.go:75-87`), dot output compared against the id/list forms instead of restating code, fabricated logs via `writeRunLog`; no test touches the real LOCALAPPDATA.
8. Scope - only the 9 owned files changed in `0cf0b08..HEAD`; `internal/job`, `internal/runlogs`, `internal/tick`, `internal/log` untouched; worktree clean; both commit trailers (`Built by: opencode-go/muse-ember-1.1-free`, `Co-Authored-By: agent <agent@it-agent.no>`) present.

VERDICT: merge
