// Bare `away` invocation: context-aware listing of schedulable make
// targets in the current directory, with schedule one-liners; brief
// help when the directory offers nothing compatible (owner, 2026-12-13;
// openspec away-bare-invocation).
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"away/internal/dur"
	"away/internal/job"
	"away/internal/makefile"
	"away/internal/store"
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
		printScheduledHere(cfg, wd, out)
		return ExitOK
	}
	fmt.Fprintln(out, "make targets in this folder that away can run:")
	// Vars column (owner request, 2026-12-13): the `?=` knobs each
	// target actually references (recipe or target-specific
	// assignment), not file-wide overrides. Text-only scan.
	fvars := makefile.FileVars(wd)
	knobs := map[string]makefile.FileVar{}
	for _, v := range fvars {
		if v.Op == "?=" {
			knobs[v.Name] = v
		}
	}
	// Column text per target; targets with no knobs get "-".
	cols := make([]string, len(targets))
	cmds := make([]string, len(targets))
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
		// away-resume reaches model, effort and max-runtime through
		// $(prompt) rather than direct $(...) refs, so TargetKnobs
		// cannot see them. Surface any of the three contract knobs that
		// are defined with `?=` so they stay visible in the vars column.
		if t == "away-resume" {
			if len(parts) == 1 && parts[0] == "-" {
				parts = []string{}
			}
			for _, name := range []string{"model", "effort", "max-runtime"} {
				v, ok := knobs[name]
				if !ok {
					continue
				}
				prefix := name + "="
				found := false
				for _, p := range parts {
					if strings.HasPrefix(p, prefix) {
						found = true
						break
					}
				}
				if found {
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
		}
		cols[i] = "    vars: " + strings.Join(parts, " ")
		cmd := "  away add " + t
		// Only `away-resume` carries max-runtime as --timeout, and only
		// when it is defined with `?=` (the contract spelling). Values
		// defined with `=` or `:=` are not honoured here, so the knob
		// must use `?=` to take effect. An invalid duration is omitted
		// rather than printed, so the suggested command stays runnable.
		timeoutVal := ""
		if t == "away-resume" {
			if mr, ok := knobs["max-runtime"]; ok {
				timeoutVal = mr.Value
			}
		}
		if timeoutVal != "" {
			if _, err := dur.Parse(timeoutVal); err == nil {
				cmd += " --timeout " + timeoutVal
			}
		}
		cmds[i] = cmd
		if n := len(cmd); n > width {
			width = n
		}
	}
	for i := range targets {
		fmt.Fprintf(out, "%-*s%s\n", width, cmds[i], cols[i])
	}
	printScheduledHere(cfg, wd, out)
	return ExitOK
}

// printScheduledHere appends the already-scheduled section (owner
// request, 2026-12-13): active jobs in this directory, each with the
// manual-trigger command and a comment naming the target and vars.
// Strictly read-only: it only opens the store when jobs.json already
// exists, so a bare invocation still never creates state.
func printScheduledHere(cfg Config, wd string, out io.Writer) {
	dir, err := stateDir(cfg)
	if err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs.json")); err != nil {
		return
	}
	jobs, err := (&store.Store{Dir: dir}).Load()
	if err != nil {
		return
	}
	var here []job.Job
	for _, j := range jobs {
		if j.State == job.StateActive && strings.EqualFold(filepath.Clean(j.Dir), filepath.Clean(wd)) {
			here = append(here, j)
		}
	}
	if len(here) == 0 {
		return
	}
	fmt.Fprintln(out, "\nalready scheduled in this folder (trigger manually):")
	for _, j := range here {
		names := make([]string, 0, len(j.Vars))
		for k := range j.Vars {
			names = append(names, k)
		}
		sort.Strings(names)
		parts := make([]string, 0, len(names))
		for _, k := range names {
			parts = append(parts, k+"="+j.Vars[k])
		}
		comment := j.Target
		if len(parts) > 0 {
			comment += " " + strings.Join(parts, " ")
		}
		fmt.Fprintf(out, "  away run %s    # %s\n", j.ID, comment)
	}
}
