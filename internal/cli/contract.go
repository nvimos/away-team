// `away contract` (openspec: away-agent-tasks, lane R1, approved
// 2026-12-13): prints the resume-contract template to stdout in three
// labelled parts — the Makefile targets, away-prompt.md and
// away-tasks.md. It writes no files; the owner copies the parts into
// place by hand. The Makefile part carries the required-vs-example
// comments and the `|| true` tolerance (the agent's exit code must
// never fail the session; away-remaining decides progress and the D38
// stall guard catches a cleanly-exiting agent that does no work).
package cli

import (
	"fmt"
	"io"
	"strings"
)

// contractMakefile is the Makefile part. The two contract targets pin
// SHELL to sh (away runs them from sh, also when the rest of the
// Makefile uses pwsh); the agent is an ordinary make variable, so away
// knows nothing about agents; `|| true` keeps the agent's exit code
// from failing the session.
const contractMakefile = `# required by away: away-resume and away-remaining must both exist as
# literal, variable-free rules before "away add away-resume" succeeds
# (away runs these from sh, also when the rest of the Makefile uses pwsh)
away-resume away-remaining: SHELL := sh
away-resume away-remaining: .SHELLFLAGS := -c

# optional: which agent does the work (away add away-resume agent=grok)
agent ?= claude
# optional: model the agent runs as (away add away-resume model=...)
model ?= default
# optional: effort level for the agent (away add away-resume effort=...)
effort ?= default
# optional: max wall-clock for one session; also passed to away as
# --timeout so the job stores it and uses it on every start
max-runtime ?= 45m
# required: the recipe reads this file; a missing away-prompt.md makes
# the agent command fail (tolerated by || true, so the session would
# silently do nothing every run)
prompt = You are $(model). Budget at most $(max-runtime); effort $(effort). Wrap up before the limit. $$(cat away-prompt.md)

cmd_claude = claude -p "$(prompt)" --permission-mode acceptEdits
cmd_vibe   = vibe -p "$(prompt)" --trust --agent accept-edits
cmd_grok   = grok -p "$(prompt)" --permission-mode acceptEdits

# loud guard (spec review): a typo'd agent= (empty cmd_ expansion)
# must error at parse time, not silently run nothing
ifeq ($(strip $(cmd_$(agent))),)
$(error agent '$(agent)' has no cmd_$(agent) rule: define cmd_$(agent) or use agent=claude|vibe|grok)
endif

away-resume: ## one agent work session
	@($(cmd_$(agent)) || true)  # agent exit never fails the session
	@$(MAKE) -s away-remaining

away-remaining: ## unfinished tasks, as away reads them
	@test -f away-tasks.md || exit 1; \
	 n=$$(grep -c '^- \[ \]' away-tasks.md); \
	 if [ "$$n" -gt 0 ]; then echo "remaining work = yes [count=$$n]"; \
	 else echo "remaining work = no [count=0]"; fi
`

// contractPrompt is the away-prompt.md part. The file is required:
// the Makefile part reads it ($(cat away-prompt.md)); a missing file
// makes the agent's command fail (tolerated by `|| true`, so the
// session would do nothing every run).
const contractPrompt = `Resume the unfinished tasks in away-tasks.md.
First check for half-done changes: an earlier session may have been stopped mid-edit.
Do one task at a time. Test it, commit it, then tick it off.
If a task needs my decision, write the question under it and go on to the next.
Never push. End with a short report: done, not done, why.
`

// contractTasks is the away-tasks.md part. Checkboxes are counted by
// the away-remaining target as `^- \[ \]` at column 0; nested or
// indented boxes are not counted. A missing task file is an error
// (exit 1), not "no work left".
const contractTasks = `- [ ] Add a --version flag
  Done when: ` + "`mytool --version`" + ` prints the version and a test covers it.
`

// contractUsage is the usage line for a wrong-arity invocation.
const contractUsage = "away contract"

// runContract prints the three labelled template parts to stdout and
// exits 0. It takes no arguments and writes no files.
func runContract(out, errw io.Writer, rest []string) int {
	if len(rest) > 0 {
		fmt.Fprintf(errw, "away contract takes no arguments (usage: %s)\n", contractUsage)
		return ExitUsage
	}
	fmt.Fprint(out, strings.Join([]string{
		"Makefile:",
		contractMakefile,
		"away-prompt.md:",
		contractPrompt,
		"away-tasks.md:",
		contractTasks,
	}, "\n"))
	return ExitOK
}
