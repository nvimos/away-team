#!/usr/bin/env bash
# Summarize trimmed away logs with opencode (make analyze-trimmed-logs).
# Writes <job>/<stamp>.log.summary beside each original log, then
# trimmed/report.<model>.md, ending with a line naming the model.
# Resumable: runs with a summary are skipped.
# Usage: analyze-trimmed.sh <logs dir> <model> <batch size> <peak 0|1> [job]
set -euo pipefail
logs="$(cygpath -u "$1")"; model="$2"; batch="$3"; peak="$4"; job="${5:-*}"
opencode_bin="${opencode_bin:-opencode}"
repo="$(cd "$(dirname "$0")/.." && pwd)"
here="$logs/trimmed"
prompt="$logs/trimmed.prompt.txt"
[ -f "$prompt" ] || { echo "missing $prompt" >&2; exit 1; }
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
cp "$prompt" "$work/prompt.txt"

# DeepSeek peak (roster.md): weekdays 01:00-04:00 and 06:00-10:00 UTC.
check_peak() {
  [ "$peak" = 1 ] && return 0
  local day hour
  day=$(date -u +%u); hour=$((10#$(date -u +%H)))
  if [ "$day" -le 5 ] && { { [ $hour -ge 1 ] && [ $hour -lt 4 ]; } || { [ $hour -ge 6 ] && [ $hour -lt 10 ]; }; }; then
    echo "peak hours: stopping, rerun off-peak (or peak=1)"; exit 0
  fi
}

# ask <mode> <attachment> <output>; runs in an empty folder.
ask() {
  { cat "$work/prompt.txt"; printf '\n===== DATA =====\n'; cat "$work/$2"; } > "$work/input.txt"
  (cd "$work" && timeout 900 "$opencode_bin" run "Follow the instructions in input.txt, MODE $1, on its DATA part." \
     -m "$model" -f input.txt) > "$3"
  sed -i 's/\x1b\[[0-9;]*m//g; s/\r$//' "$3"
}

shopt -s nullglob
all=("$here"/$job/*.trim.txt)
[ ${#all[@]} -gt 0 ] || { echo "no trimmed files: run bash '$logs/trimmed.sh' first" >&2; exit 1; }
todo=()
for t in "${all[@]}"; do
  name="${t#"$here"/}"; name="${name%.trim.txt}"
  # a log without a footer is still running: leave it for a later pass
  grep -q '^# {"end"' "$t" || continue
  [ -s "$logs/$name.log.summary" ] || todo+=("$name")
done
echo "to summarize: ${#todo[@]}"

for ((i = 0; i < ${#todo[@]}; i += batch)); do
  check_peak
  # the rules the agent worked under, so "rules broken" can be checked
  { echo "=== project rules (CLAUDE.md)"; cat "$repo/CLAUDE.md"; } > "$work/batch.txt"
  for name in "${todo[@]:i:batch}"; do
    printf '=== FILE: %s\n' "$name" >> "$work/batch.txt"
    cat "$here/$name.trim.txt" >> "$work/batch.txt"
  done
  ask per-run batch.txt "$work/answer.txt"
  # a summary is saved only when its END marker arrived: a cut-off one is retried
  printf '%s\n' "${todo[@]:i:batch}" > "$work/names.txt"
  awk -v logs="$logs" '
    NR == FNR { want[$0] = 1; next }
    /^=== FILE: / { name = substr($0, 11); body = ""; next }
    /^=== END/ {
      if (name in want) { out = logs "/" name ".log.summary"; printf "%s", body > out; close(out) }
      name = ""; next }
    name != "" { body = body $0 "\n" }' "$work/names.txt" "$work/answer.txt"
  done_now=0
  for name in "${todo[@]:i:batch}"; do
    [ -s "$logs/$name.log.summary" ] && done_now=$((done_now + 1))
  done
  echo " summarized $done_now of $((i + batch < ${#todo[@]} ? batch : ${#todo[@]} - i))"
  [ "$done_now" -gt 0 ] || { echo "no summaries in the answer:" >&2; head -20 "$work/answer.txt" >&2; exit 1; }
done

check_peak
: > "$work/digests.txt"
for t in "${all[@]}"; do
  name="${t#"$here"/}"; name="${name%.trim.txt}"
  s="$logs/$name.log.summary"
  [ -s "$s" ] || continue
  { printf '=== %s\n' "$name"; grep -E '^(digest|did|findings):' "$s" || true; } >> "$work/digests.txt"
done
{ echo "=== resume prompt (away-prompt.md)"; cat "$repo/away-prompt.md"; } >> "$work/digests.txt"
{ echo "=== project rules (CLAUDE.md)"; cat "$repo/CLAUDE.md"; } >> "$work/digests.txt"
{ echo "=== git log (away repo)"; git -C "$repo" log --all --date=iso --format='%h %ad %d %s' --since=2026-12-12
  echo "=== git tags (name, commit of an annotated tag, subject)"
  git -C "$repo" for-each-ref refs/tags --format='%(refname:short) %(*objectname:short) %(subject)'
  echo "=== git log (nvimos-meta)"; git -C "$repo/../nvimos-meta" log --all --date=iso --format='%h %ad %s' --since=2026-12-12 2>/dev/null || true
} >> "$work/digests.txt"
# the whole trimmed data too: digests lose detail, and it fits in one call
for t in "${all[@]}"; do
  name="${t#"$here"/}"; name="${name%.trim.txt}"
  { printf '=== FILE: %s\n' "$name"; cat "$t"; } >> "$work/digests.txt"
done
ask final digests.txt "$work/report.md"
{ cat "$work/report.md"; printf '\n## What each run did\n\n'
  awk '/^=== /{ name = $2 } /^did:/{ sub(/^did: */, ""); print "- " name ": " $0 }' "$work/digests.txt"
  printf '\nModel: %s\n' "$model"
} > "$here/report.${model##*/}.md"
echo "  report $here/report.${model##*/}.md"
