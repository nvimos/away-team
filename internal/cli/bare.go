// Bare `away` invocation: context-aware listing of schedulable make
// targets in the current directory, with schedule one-liners; brief
// help when the directory offers nothing compatible (owner, 2026-12-13;
// openspec away-bare-invocation).
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"away/internal/makefile"
)

// bareBrief is the no-compatible-targets text: one line of what away
// is, the two commands that matter, and the pointer to full help.
const bareBrief = `away runs make targets while the machine is idle.

  away add <target> [VAR=value ...]   schedule a target (folder is the
                                      current directory)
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
	// Vars column (owner request, 2026-12-13): the `?=` knobs each
	// target actually references (recipe or target-specific
	// assignment), not file-wide overrides. Text-only scan.
	fvars := makefile.FileVars(wd)
	if len(fvars) == 0 {
		return ExitOK
	}
	knobs := map[string]makefile.FileVar{}
	for _, v := range fvars {
		if v.Op == "?=" {
			knobs[v.Name] = v
		}
	}
	// Column text per target; targets with no knobs get "-".
	cols := make([]string, len(targets))
	width := 0
	for i, t := range targets {
		var parts []string
		for _, name := range makefile.TargetKnobs(wd, t) {
			v, ok := knobs[name]
			if !ok {
				continue
			}
			val := v.Value
			if len(val) > 20 {
				val = val[:20] + "..."
			}
			parts = append(parts, name+"="+val)
		}
		if len(parts) == 0 {
			parts = []string{"-"}
		}
		cols[i] = "    vars: " + strings.Join(parts, " ")
		if n := len("  away add " + t); n > width {
			width = n
		}
	}
	for i, t := range targets {
		fmt.Fprintf(out, "%-*s%s\n", width, "  away add "+t, cols[i])
	}
	return ExitOK
}
