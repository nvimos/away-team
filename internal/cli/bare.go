// Bare `away` invocation: context-aware listing of schedulable make
// targets in the current directory, with schedule one-liners; brief
// help when the directory offers nothing compatible (owner, 2026-12-13;
// openspec away-bare-invocation).
package cli

import (
	"fmt"
	"io"
	"os"

	"away/internal/makefile"
)

// bareBrief is the no-compatible-targets text: one line of what away
// is, the two commands that matter, and the pointer to full help.
const bareBrief = `away runs make targets while the machine is idle.

  away add <dir> <target> [VAR=value ...]   schedule a target
  away list [-v]                            show scheduled tasks

run "away -h" for full help.`

// runBare implements the no-argument invocation. It never schedules
// anything and never creates state: the store is not opened.
func runBare(cfg Config, out, errw io.Writer) int {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(out, bareBrief)
		return ExitOK
	}
	targets, err := makefile.CompatibleTargets(wd)
	if err != nil || len(targets) == 0 {
		// No Makefile, unreadable set, or nothing schedulable: the
		// brief text is the answer (absorbed, not an error).
		fmt.Fprintln(out, bareBrief)
		return ExitOK
	}
	fmt.Fprintln(out, "make targets in this folder that away can run:")
	for _, t := range targets {
		fmt.Fprintf(out, "  away add . %s\n", t)
	}
	return ExitOK
}
