#!/bin/sh
# Before an away-resume run: skip it when nothing changed, else let a cheap model
# simulate the run (read only) for the working agent to compare against.
# usage: tool/away-simulate.sh <run id>
# exit 10: nothing changed since the last run (skip the agent); 0: go on.
# Writes doc-wip/away-runs/<run id>.sim.md (doc-wip/ is gitignored).
run_id=${1:?usage: away-simulate.sh <run id>}
last=doc-wip/away-last-run.md
out=doc-wip/away-runs/$run_id.sim.md
mkdir -p doc-wip/away-runs

# nothing changed: same away-repo HEAD, away-tasks.md has no uncommitted edits
# (an answer typed under a task counts as a change), and the last run found no work
if [ -f "$last" ]; then
  lh=$(sed -n 's/^ *head: *//p' "$last" | head -1)
  nx=$(sed -n 's/^ *next: *//p' "$last" | head -1 | cut -d' ' -f1)
  h=$(git rev-parse HEAD)
  lf=$(git rev-parse -q --verify "$lh^{commit}" 2>/dev/null)
  if [ -n "$lf" ] && [ "$lf" = "$h" ] && [ -z "$(git status --porcelain away-tasks.md)" ] &&
     { [ "$nx" = blocked ] || [ "$nx" = idle ]; }; then
    echo "skip: nothing changed since the last run (head $lh, next: $nx)"
    exit 10
  fi
fi

if ! command -v claude >/dev/null 2>&1; then
  echo "no simulation: claude not on PATH" > "$out"
  exit 0
fi
{ cat tool/away-simulate.prompt.md; printf '\n===== WORK PROMPT =====\n'; cat away-prompt.md; } > "$out.in"
timeout 600 claude -p "$(cat "$out.in")" --model haiku --effort low \
  --allowedTools Read Grep Glob "Bash(git log:*)" "Bash(git status:*)" \
    "Bash(git worktree list:*)" "Bash(make -s away-remaining)" \
  --disallowedTools Write Edit NotebookEdit \
  --no-session-persistence > "$out" 2>&1 || echo "(simulation failed or timed out)" >> "$out"
rm -f "$out.in"
echo "simulation: $out"
exit 0
