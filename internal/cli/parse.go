// Shared argument-parsing plumbing: every subcommand parses its argv
// through internal/args (GNU getopt_long semantics, owner request
// 2026-12-12) with a -h/--help option that prints the common help text.
package cli

import (
	"fmt"
	"io"
	"strings"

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
		printUsage(errw, usage)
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
		fmt.Fprintf(errw, "away %s: takes no options or arguments\n", cmd)
		printUsage(errw, usage)
		return ExitUsage
	}
	return -1
}

// usageForm is one form of a command's usage: a head ("away logs <id>")
// and optional flag tokens placed in shared flag columns.
type usageForm struct {
	head  string
	flags map[int]string
}

// stackUsage lays out one form per line: "away <cmd>" aligned under the
// first, each shared flag in its own column (missing flags leave a gap).
// Layout is computed from the forms, never hand-padded. Forms with no
// shared flags simply print their head.
func stackUsage(forms ...usageForm) string {
	headW := 0
	cols := 0
	for _, f := range forms {
		if len(f.flags) > 0 {
			if len(f.head) > headW {
				headW = len(f.head)
			}
			for i := range f.flags {
				if i+1 > cols {
					cols = i + 1
				}
			}
		}
	}
	colW := make([]int, cols)
	for _, f := range forms {
		for i, tok := range f.flags {
			if len(tok) > colW[i] {
				colW[i] = len(tok)
			}
		}
	}
	lines := make([]string, 0, len(forms))
	for _, f := range forms {
		var b strings.Builder
		b.WriteString(f.head)
		if len(f.flags) > 0 {
			b.WriteString(strings.Repeat(" ", headW-len(f.head)+2))
			for i := 0; i < cols; i++ {
				if i > 0 {
					b.WriteString("  ")
				}
				tok := f.flags[i]
				b.WriteString(tok)
				if i < cols-1 {
					b.WriteString(strings.Repeat(" ", colW[i]-len(tok)))
				}
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// printUsage prints a usage block: the first line after "usage: ", the
// rest indented to align the command under the first "away".
func printUsage(w io.Writer, usage string) {
	lines := strings.Split(usage, "\n")
	fmt.Fprintln(w, "usage: "+lines[0])
	for _, l := range lines[1:] {
		fmt.Fprintln(w, "       "+l)
	}
}
