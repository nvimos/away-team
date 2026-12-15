// targets: list the schedulable make targets of the current folder
// (TASK-351): the literal rule targets away add would accept, including
// rules from included makefiles.
package cli

import (
	"fmt"
	"io"
	"os"

	"away/internal/args"
	"away/internal/makefile"
)

const targetsUsage = "away targets"

func runTargets(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("targets", withHelp(args.Spec{}), argv, targetsUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 || len(res.Opts) > 0 {
		fmt.Fprintln(errw, "usage: "+targetsUsage)
		return ExitUsage
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(errw, "away targets: %v\n", err)
		return ExitRejected
	}
	targets, err := makefile.CompatibleTargets(wd)
	if err != nil {
		fmt.Fprintf(errw, "away targets: %v\n", err)
		return ExitRejected
	}
	for _, t := range targets {
		fmt.Fprintln(out, t)
	}
	return ExitOK
}
