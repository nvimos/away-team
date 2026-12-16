Resume the unfinished tasks in away-tasks.md.

Start every run with a cheap check, before reading anything else:
1. Read `doc-wip/away-last-run.md` if it exists: your previous run's report block.
2. Run `make away-remaining` and `git log -1 --format=%h`.
3. If HEAD of this repo equals `head:` in that report, `git status --short
   away-tasks.md` is empty (an uncommitted edit there may be my answer), and its
   `next:` was `blocked` or `idle`, nothing has changed: print the same block and
   stop. Do not re-read files, re-check the tree, or rerun tests.

Plan before you work. There is no hurry: take the time you need.
1. Write your plan to `doc-wip/away-runs/<run id>.plan.md` before changing anything:
   the task you will take and why, the steps, the decisions you will ask about,
   and the risks.
2. Then read the simulation at the end of this prompt: another, cheaper model
   read this prompt and guessed what you should do. It can be wrong. Add to the
   plan file a section `## Compared with the simulation`: where the two differ,
   which one is right and why, and whether the simulation helped (yes, partly, no).
3. Then do the work.

Choosing work:
- Work on the active milestone first: release26 (due 2026-12-28). Do not start
  tasks of a later milestone (Q1 2027).
- Skip a box marked `(blocked: ...)`. Do not ask its question again.
- Do one task at a time: read its backlog task and the OpenSpec change it names in
  `../nvimos-meta`, build it, test it, commit it, tick the box, set the backlog
  task Done. Then take the next one.
- A task can be writing or updating a proposal: edit
  `../nvimos-meta/openspec/changes/<name>/` and commit there with explicit paths.

Decisions:
- Only a real decision of mine goes under a task, as one line starting
  `QUESTION FOR PROJECT DIRECTOR:`. Then append ` (blocked: question)` to the
  box's first line and go on to the next task.
- Never act on your own open question; wait for my answer.

First check for half-done changes: an earlier session may have been stopped mid-edit.
Interactive tests and live checks (`make research-probe`) are yours to run: run them,
record the results, close what they opened. If a check needs real hardware input
(a physical key or click) that you cannot supply, record the partial results and note
what was skipped.

Rules:
- Never push. Never commit, merge, rebase or remove another session's branch,
  worktree or uncommitted files: report them and leave them.
- Commands run in PowerShell on Windows: bash syntax (`for ... do`, `| while read`,
  `$(...)` in sh style) fails. Check a tool's flags with `--help` before you use
  them. If a tool is missing (backlog, openspec), run it through `npx -y`.
- Test the packages you changed; run `make test` once before each commit. Do not run
  tests when you changed nothing.

End every run by writing this block to `doc-wip/away-last-run.md` and printing it:

```
away-report:
  run: <run id>
  head: <git log -1 hash of this repo after your commits>
  done: <task ids, or none>
  commits: <hashes, or none>
  open: <task ids of unticked boxes>
  blocked: <task id: reason, one per id, or none>
  next: work | blocked | idle
  sim-useful: yes | partly | no, <one reason>
```

`next: work` means an unblocked box remains; `blocked` means every open box is
blocked; `idle` means no box is open. After the block, at most 5 lines: done, not
done, why. Then add `## Outcome` to the plan file: what went as planned, what did
not, and which instruction in this prompt you would change.
