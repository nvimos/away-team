// reschedule: replace the stored make variables of one job (TASK-350).
package cli

import (
	"fmt"
	"io"
	"maps"
	"strings"

	"away/internal/args"
	"away/internal/job"
	"away/internal/pathutil"
)

const rescheduleUsage = "away reschedule <id> --vars '<k=v ...>'"

// parseVarsSpec parses the single shell-quoted --vars value: whitespace-
// separated VAR=value tokens, each with a non-empty name. The whole value
// may be empty to clear all variables.
func parseVarsSpec(s string) (map[string]string, error) {
	vars := map[string]string{}
	for _, tok := range strings.Fields(s) {
		name, value, ok := strings.Cut(tok, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("invalid variable %q (want VAR=value)", tok)
		}
		vars[name] = value
	}
	return vars, nil
}

func runReschedule(cfg Config, out, errw io.Writer, argv []string) int {
	res := parseSub("reschedule", withHelp(args.Spec{
		Longs: map[string]args.Arity{"vars": args.RequiredArg},
	}), argv, rescheduleUsage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) != 1 {
		fmt.Fprintln(errw, "usage: "+rescheduleUsage)
		return ExitUsage
	}
	seenVars := 0
	rawVars := ""
	for _, o := range res.Opts {
		if o.Name != "vars" {
			continue
		}
		seenVars++
		rawVars = o.Value
	}
	if seenVars == 0 {
		fmt.Fprintln(errw, "away reschedule: --vars is required")
		fmt.Fprintln(errw, "usage: "+rescheduleUsage)
		return ExitUsage
	}
	if seenVars > 1 {
		fmt.Fprintln(errw, "away reschedule: --vars may be given only once")
		fmt.Fprintln(errw, "usage: "+rescheduleUsage)
		return ExitUsage
	}
	vars, err := parseVarsSpec(rawVars)
	if err != nil {
		fmt.Fprintf(errw, "away reschedule: %v\n", err)
		fmt.Fprintln(errw, "usage: "+rescheduleUsage)
		return ExitUsage
	}
	vars = userVars(vars)
	st, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(errw, "away reschedule: %v\n", err)
		return ExitRejected
	}
	j, err := findJob(st, res.Args[0])
	if err != nil {
		fmt.Fprintf(errw, "away reschedule: %v\n", err)
		return ExitRejected
	}
	err = st.Update(func(cur []job.Job) ([]job.Job, error) {
		for i := range cur {
			if cur[i].ID != j.ID {
				continue
			}
			for k := range cur {
				if k == i || cur[k].Target != cur[i].Target {
					continue
				}
				if pathutil.Fold(cur[k].Dir) == pathutil.Fold(cur[i].Dir) &&
					maps.Equal(cur[k].Vars, vars) {
					return nil, fmt.Errorf("job %s already has the same folder, target and vars", cur[k].ID)
				}
			}
			cur[i].Vars = vars
			return cur, nil
		}
		return nil, fmt.Errorf("no job with id %s", j.ID)
	})
	if err != nil {
		fmt.Fprintf(errw, "away reschedule: %v\n", err)
		return ExitRejected
	}
	fmt.Fprintf(out, "rescheduled %s\n", j.ID)
	return ExitOK
}
