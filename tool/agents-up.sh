#!/usr/bin/env bash
# Sends a hello to every agent named in roster.md and prints who answers.
# Suspended agents are asked too: a test call is how they get back on the
# roster. Results go to roster-events.tsv; roster.md itself is the PM's.
#
#   agents-up.sh --roster     ask all, 4 at a time (bare: no-op)
#   env: only=<text>          just the agents whose name contains text
#        dry=1                print the names, call nobody
#        time_limit=<seconds> limit per agent, default 22
set -u

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
events=$root/roster-events.tsv
prompt='Reply with exactly one word: hello'
time_limit=${time_limit:-22}

# names prints one agent per line, in roster order. Everything from "Poor work" on is history, not roster.
names() {
  sed '/^### Suspended/,$d' "$root/roster.md" | tr -d '\r' |
    grep -oE '`((opencode-go|opencode|google)/[^` *]+|vibe -p|ask-gemini)`|^## Claude subagents' |
    sed -e 's/`//g' -e 's/^vibe -p$/vibe/' -e 's/^## Claude.*/claude\/haiku/' |
    awk '!seen[$0]++' |
    grep -F -- "${only:-}"
}

# call runs one agent on the prompt, headless, in the current (empty) folder.
call() {
  case $1 in
    vibe) timeout -k 5 "$time_limit" vibe -p "$prompt" --max-turns 1 --trust ;;
    claude/haiku)
      env -u CLAUDECODE timeout -k 5 "$time_limit" claude -p "$prompt" --model haiku \
        --tools "" --strict-mcp-config --no-session-persistence ;;
    ask-gemini) timeout -k 5 "$time_limit" pwsh -command "woot '$prompt'" ;;
    *) timeout -k 5 "$time_limit" opencode run --archived -m "$1" "$prompt" ;;
  esac
}

# reason prints the most telling line of an agent's output, cleaned up.
reason() {
  local text
  text=$(sed -e 's/\x1b\[[0-9;]*[A-Za-z]//g' "$1/err" "$1/out" | tr -d '\r' | tr '\t' ' ' |
    grep -vE '^ *$|^> ')
  { grep -iE "$quota" <<<"$text" || grep -iE 'error|not found|not recognized|denied' <<<"$text" || tail -1 <<<"$text"; } |
    head -1 | sed -E -e 's/^[ |]+//' -e 's/.*"message": ?"([^"]+)".*/\1/' | cut -c1-110
}

quota='quota|budget|credit|rate.?limit|free limit|limit reached|usage limit|too many requests|high demand|\b(402|429)\b'

# one asks a single agent, prints its line and records the event.
one() {
  local agent=$1 width=$2 tmp start secs rc result event why='' window=unknown last
  tmp=$(mktemp -d)
  # One fixed empty folder: opencode's background server keeps it open, so a
  # fresh one per call could not be removed.
  mkdir -p "${TMPDIR:-/tmp}/away-agents-up"
  start=$SECONDS
  (cd "${TMPDIR:-/tmp}/away-agents-up" && call "$agent") </dev/null >"$tmp/out" 2>"$tmp/err"
  rc=$?
  secs=$((SECONDS - start))

  last=$(awk -F'\t' -v a="$agent" '$2 == a { e = $3 } END { print e }' "$events")
  if [ "$rc" = 0 ] && grep -qi hello "$tmp/out"; then
    result=up event=ok
    [ "$last" = suspend ] && event=resume
  else
    why=$(reason "$tmp")
    if grep -qiE "$quota" <<<"$why"; then
      result=quota event=suspend
      case ${why,,} in
        *minute*) window=minute ;;
        *month*) window=month ;;
        *day* | *daily*) window=day ;;
        *hour*) window=hour ;;
      esac
    elif [ "$rc" = 124 ] || [ "$rc" = 137 ]; then
      result=timeout event=
    else
      result=failed event=
      why=${why:-exit $rc, no answer}
    fi
  fi
  rm -rf "$tmp"

  printf "%7s %-${width}s %3ds%s\n" "$result" "$agent" "$secs" "${why:+  $why}"
  # A timeout or another failure says nothing about credits: not recorded.
  if [ -n "$event" ]; then
    [ "$event" = suspend ] || window=
    printf '%s\t%s\t%s\t%s\t\t%s\n' "$(date '+%Y-%m-%d %H:%M')" "$agent" "$event" \
      "$window" "${why:-test call}" >>"$events"
  fi
}

if [ "${1:-}" = --one ]; then
  one "$2" "$3"
  exit 0
fi


if [ "${1:-}" = --names ]; then
  names
  exit 0
fi

if [ "${1:-}" = --roster ]; then
	list=$(names)
	if [ -z "$list" ]; then
	  echo "no agent in roster.md matches '${only:-}'" >&2
	  exit 1
	fi
	if [ "${dry:-}" = 1 ]; then
	  echo "$list"
	  exit 0
	fi
	width=$(awk '{ if (length > w) w = length } END { print w }' <<<"$list")
	tr '\n' '\0' <<<"$list" | xargs -0 -P 4 -I{} bash "${BASH_SOURCE[0]}" --one {} "$width"
  exit 0
fi

