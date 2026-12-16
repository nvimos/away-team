#!/bin/sh
# away-sync: add open Backlog.md tasks (label project:away) from active
# milestones (due today or later) and unfinished away-* OpenSpec changes
# referenced by those tasks to away-tasks.md. Only adds lines, never ticks.
# Uses the installed backlog/openspec, else npx -y.
# usage: tool/away-sync.sh <meta-dir> [tasks-file]
meta=${1:?usage: away-sync.sh <meta-dir> [tasks-file]}
tasks=${2:-away-tasks.md}
[ -d "$meta" ] || { echo "missing $meta" >&2; exit 1; }
[ -f "$tasks" ] || { echo "missing $tasks" >&2; exit 1; }
tasks_abs=$(cd "$(dirname "$tasks")" && pwd)/$(basename "$tasks")

tool() { # tool <bin> <npm-package> args...
  bin=$1; pkg=$2; shift 2
  if command -v "$bin" >/dev/null 2>&1; then "$bin" "$@" </dev/null; else npx -y "$pkg" "$@" </dev/null; fi
}

# box_has <regex>: true when a checkbox item (its lines up to the next
# unindented line) mentions the regex. Header/prose mentions outside a box
# do not count.
box_has() {
  awk -v re="$1" '
    /^- \[[ xX]\]/ { inbox = 1 }
    !/^- \[[ xX]\]/ && /^[^ \t]/ { inbox = 0 }
    inbox && $0 ~ re { found = 1; exit }
    END { exit found ? 0 : 1 }
  ' "$tasks_abs"
}

# Active milestones: due_date today or later (ISO dates compare as strings).
today=$(date +%Y-%m-%d)
active_ids=$(awk -v today="$today" '
  FNR == 1 { id = "" }
  /^id:/ { id = $0; sub(/^id:[ \t]*/, "", id); gsub(/["\r]/, "", id) }
  /^due_date:/ {
    due = $0; sub(/^due_date:[ \t]*/, "", due); gsub(/["\r]/, "", due)
    if (id != "" && due >= today) print id
  }' "$meta"/backlog/milestones/*.md)

milestone_of() { # milestone_of <task-file>: milestone_id or empty
  awk -F': *' '/^milestone_id:/ { v = $2; gsub(/["\r]/, "", v); print v; exit }' "$1"
}

is_active_milestone() { # is_active_milestone <milestone-id>
  [ -n "$1" ] || return 1
  case "
$active_ids
" in
    *"
$1
"*) return 0 ;;
  esac
  return 1
}

task_file() { # task_file <TASK-id>
  for f in "$meta/backlog/tasks/task-${1#TASK-} - "*.md; do
    [ -f "$f" ] && { printf '%s\n' "$f"; return 0; }
  done
  return 1
}

task_active() { # task_active <TASK-id>
  f=$(task_file "$1") || return 1
  is_active_milestone "$(milestone_of "$f")"
}

change_in_active_task() { # change_in_active_task <openspec-change-name>
  printf '%s\n' "$active_refs" | awk -v n="$1" 'index($0, n) == 1 { f = 1; exit } END { exit f ? 0 : 1 }'
}

# One pass over all backlog tasks: every "openspec/changes/<ref>" token of a
# non-Done project:away task whose milestone is active.
active_refs=$(awk -v act="$active_ids" '
  BEGIN { n = split(act, a, "\n"); for (i = 1; i <= n; i++) if (a[i] != "") on[a[i]] = 1 }
  function flush() {
    if (file != "" && !done && away && ms != "" && (ms in on)) printf "%s", refs
  }
  FNR == 1 { flush(); file = FILENAME; done = 0; away = 0; ms = ""; refs = "" }
  /^status: Done/ { done = 1 }
  /^  - project:away/ { away = 1 }
  /^milestone_id:/ && ms == "" {
    v = $0; sub(/^milestone_id: */, "", v); gsub(/["\r]/, "", v); ms = v
  }
  {
    s = $0
    while ((i = index(s, "openspec/changes/")) > 0) {
      s = substr(s, i + 17)
      match(s, /^[A-Za-z0-9._-]*/)
      refs = refs substr(s, 1, RLENGTH) "\n"
    }
  }
  END { flush() }' "$meta"/backlog/tasks/*.md)

heading_done=
add() { # add <line> <done-when> <label>
  if [ -z "$heading_done" ] && ! grep -q '^## Synced by away-sync' "$tasks_abs"; then
    printf '\n## Synced by away-sync\n\n' >> "$tasks_abs"
  fi
  heading_done=1
  printf -- '- [ ] %s\n  Done when: %s\n\n' "$1" "$2" >> "$tasks_abs"
  echo "added $3"
}

cd "$meta" || exit 1

# Backlog: section headers are "Status:" at column 0, tasks are indented.
# Duplicate-ID warnings go to stdout too; only "  [PRI] TASK-n - title" or
# "  TASK-n - title" lines under a status header count.
tool backlog backlog.md task list -l project:away --exclude-status Done --plain 2>/dev/null |
  awk '
    /^[A-Z][A-Za-z ]*:$/ { status = substr($0, 1, length($0) - 1); next }
    status != "" && /^  (\[[A-Z]+\] )?TASK-[0-9]+ - / {
      line = $0; sub(/^  (\[[A-Z]+\] )?/, "", line)
      id = line; sub(/ - .*/, "", id)
      title = line; sub(/^TASK-[0-9]+ - /, "", title)
      print id "\t" status "\t" title
    }' |
  while IFS='	' read -r id status title; do
    task_active "$id" || continue
    box_has "(^|[^0-9A-Za-z])$id([^0-9]|\$)" && continue
    add "$title. $id (backlog: $status)." "backlog $id is Done, tested and committed." "$id"
  done

# OpenSpec: "name   N/M tasks   age"; only away-* changes with N < M
# referenced by an open project:away task in an active milestone.
tool openspec @fission-ai/openspec list 2>/dev/null |
  awk '$1 ~ /^away-/ && $2 ~ /^[0-9]+\/[0-9]+$/ && $3 == "tasks" {
         split($2, n, "/"); if (n[1] + 0 < n[2] + 0) print $1 "\t" $2 }' |
  while IFS='	' read -r name progress; do
    change_in_active_task "$name" || continue
    box_has "openspec: $name" && continue
    add "Finish the open tasks of the change (openspec: $name, $progress)." \
      "every box in openspec/changes/$name/tasks.md is ticked, tested and committed." "$name"
  done
