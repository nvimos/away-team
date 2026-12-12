// Shared argument-parsing plumbing: every subcommand parses its argv
// through internal/args (GNU getopt_long semantics, owner request
// 2026-12-12) with a -h/--help option that prints the common help text.
package cli

import (
	"fmt"
	"io"

	"away/internal/args"
)

// withHelp copies a subcommand's spec and adds the help option (-h and
// --help, canonical name "help").
func withHelp(s args.Spec) args.Spec {
	shorts := map[byte]args.Arity{'h': args.NoArg}
	for c, a := range s.Shorts {
		shorts[c] = a
	}
	shortLong := map[byte]string{'h': "help"}
	for c, n := range s.ShortLong {
		shortLong[c] = n
	}
	longs := map[string]args.Arity{"help": args.NoArg}
	for n, a := range s.Longs {
		longs[n] = a
	}
	s.Shorts, s.ShortLong, s.Longs = shorts, shortLong, longs
	return s
}

// parseSub parses a subcommand's argv. On a parse error it prints the
// offending option (the error names it) plus the usage line, and returns
// nil (the caller exits ExitUsage).
func parseSub(cmd string, spec args.Spec, argv []string, usage string, errw io.Writer) *args.Result {
	res, err := spec.Parse(argv)
	if err != nil {
		fmt.Fprintf(errw, "away %s: %v\n", cmd, err)
		fmt.Fprintln(errw, "usage: "+usage)
		return nil
	}
	if res.Help() {
		return res
	}
	return res
}

// noArgsCmd parses argv for a command that accepts no options beyond
// -h/--help: help prints the help text and exits 0; any other option or
// positional is a usage error. Returns -1 when the caller should proceed.
func noArgsCmd(cmd string, argv []string, usage string, out, errw io.Writer) int {
	res := parseSub(cmd, withHelp(args.Spec{}), argv, usage, errw)
	if res == nil {
		return ExitUsage
	}
	if res.Help() {
		printHelp(out)
		return ExitOK
	}
	if len(res.Args) > 0 || len(res.Opts) > 0 {
		fmt.Fprintf(errw, "away %s: takes no options or arguments\nusage: %s\n", cmd, usage)
		return ExitUsage
	}
	return -1
}
