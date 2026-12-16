#!/bin/sh
# away-remaining: print the remaining-work status line, counting only
# actionable open boxes (openspec: away-loop-guard, TASK-383).
# Skips:
#   - ticked boxes
#   - boxes whose first line carries "(blocked: ...)" (documented in away-tasks.md)
#   - boxes whose backlog task milestone due date is after the active milestone
# usage: tool/away-remaining.sh <tasks-file> [meta-dir] [active-milestone-id]
tasks=${1:?usage: away-remaining.sh <tasks-file> [meta-dir] [active-milestone-id]}
meta=${2:-../nvimos-meta}
active_m=${3:-m-0}
[ -f "$tasks" ] || { echo "missing $tasks" >&2; exit 1; }

milestone_due() { # milestone_due <milestone-id>
  for f in "$meta"/backlog/milestones/*.md; do
    [ -f "$f" ] || continue
    id=$(awk -F': *' '/^id:/ { v=$2; gsub(/["\r]/,"",v); print v; exit }' "$f")
    if [ "$id" = "$1" ]; then
      awk -F': *' '/^due_date:/ { v=$2; gsub(/["\r]/,"",v); print v; exit }' "$f"
      return 0
    fi
  done
  return 1
}

task_milestone() { # task_milestone <TASK-id>
  id=${1#TASK-}
  for f in "$meta/backlog/tasks/task-$id - "*.md; do
    [ -f "$f" ] || continue
    awk -F': *' '/^milestone_id:/ { v=$2; gsub(/["\r]/,"",v); print v; exit }' "$f"
    return 0
  done
  return 1
}

active_due=$(milestone_due "$active_m" || true)

n=$(grep '^- \[ \]' "$tasks" | tr -d '\r' | while IFS= read -r line; do
  case "$line" in
    *"(blocked:"*) continue ;;
  esac
  task=$(printf '%s\n' "$line" | grep -o 'TASK-[0-9][0-9]*' | head -n 1)
  if [ -n "$task" ]; then
    ms=$(task_milestone "$task" || true)
    if [ -n "$ms" ] && [ "$ms" != "$active_m" ] && [ -n "$active_due" ]; then
      due=$(milestone_due "$ms" || true)
      if [ -n "$due" ] && awk -v a="$due" -v b="$active_due" 'BEGIN { exit !(a > b) }'; then
        continue
      fi
    fi
  fi
  echo x
done | wc -l | tr -d ' ')

if [ "$n" -gt 0 ]; then
  echo "remaining work = yes [count=$n]"
else
  echo "remaining work = no [count=0]"
fi
