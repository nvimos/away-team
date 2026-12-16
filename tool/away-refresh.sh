#!/bin/sh
# away-refresh: append one checkbox task per approved-but-unimplemented
# OpenSpec proposal to away-tasks.md (openspec: away-tasks-refresh).
# Never ticks or removes existing lines; idempotent.
# usage: tool/away-refresh.sh <proposals-dir> [tasks-file]
# <proposals-dir> is openspec/changes (or openspec; changes/ is appended).
proposals=${1:?usage: away-refresh.sh <proposals-dir> [tasks-file]}
tasks=${2:-away-tasks.md}
[ -d "$proposals" ] || { echo "missing $proposals" >&2; exit 1; }
[ -f "$tasks" ] || { echo "missing $tasks" >&2; exit 1; }
if [ -d "$proposals/changes" ]; then
  proposals="$proposals/changes"
fi
tasks_abs=$(cd "$(dirname "$tasks")" && pwd)/$(basename "$tasks")

# task_state <name>: print ticked, open, or nothing for boxes whose text
# carries this proposal's openspec marker.
task_state() {
  awk -v name="$1" '
    function has_marker(b) {
      if (index(b, "openspec:") == 0) return 0
      if (index(b, "openspec: " name) > 0) return 1
      if (index(b, "/" name "/proposal.md") > 0) return 1
      if (index(b, "openspec/changes/" name) > 0) return 1
      return 0
    }
    function flush() {
      if (have && has_marker(buf)) {
        present = 1
        if (ticked) ticked_any = 1
      }
      have = 0; ticked = 0; buf = ""
    }
    /^- \[[ xX]\]/ { flush(); have = 1; ticked = ($0 ~ /^- \[[xX]\]/); buf = $0; next }
    /^[^ \t]/ { flush(); next }
    { if (have) buf = buf "\n" $0 }
    END {
      flush()
      if (present) print (ticked_any ? "ticked" : "open")
    }
  ' "$tasks_abs"
}

heading_done=0
if grep -q '^## Synced by away-refresh' "$tasks_abs"; then heading_done=1; fi

add() { # add <name> <proposal-path>
  if [ "$heading_done" = 0 ]; then
    printf '\n## Synced by away-refresh\n\n' >> "$tasks_abs"
    heading_done=1
  fi
  printf -- '- [ ] Implement %s (openspec: %s)  Done when: status line says implemented\n\n' "$1" "$2" >> "$tasks_abs"
  echo "added $1"
}

added=0
# Only away-* proposals belong to this repo's away-tasks.md (TASK-385).
for p in "$proposals"/away-*/proposal.md; do
  [ -f "$p" ] || continue
  name=$(basename "$(dirname "$p")")
  status=$(awk '/^Status:/ { sub(/^Status:[ \t]*/, ""); print; exit }' "$p")
  low=$(printf '%s' "$status" | tr '[:upper:]' '[:lower:]')
  first=$(printf '%s' "$low" | sed 's/[,;.(].*//')
  done_prop=0
  case "$first" in
    *implemented*|*done*|*built*) done_prop=1 ;;
  esac
  state=$(task_state "$name")
  case "$state" in
    *ticked*) done_prop=1 ;;
  esac
  if [ "$done_prop" = 1 ]; then
    echo "skipped $name (implemented)"
    continue
  fi
  case "$first" in
    approved*|"in progress"*|"needs test"*) ;;
    *)
      echo "skipped $name (not approved)"
      continue
      ;;
  esac
  case "$state" in
    *open*)
      echo "skipped $name (already in away-tasks.md)"
      continue
      ;;
  esac
  add "$name" "$proposals/$name/proposal.md"
  added=$((added + 1))
done
echo "away-refresh: added $added"
