// Package args implements a small GNU getopt_long-style argument parser
// for the away CLI. No third-party dependencies (go.mod stays empty).
//
// Semantics (owner request, 2026-12-12):
//
//   - Short options bundle: `-jwf` == `-j -w -f`. When a bundled short
//     option takes a value, the rest of the bundle IS the value (`-j5`);
//     if it ends the bundle, the value is the next argv element
//     (`-j 5`). Both forms are supported for required-argument shorts.
//   - Long options take `--name=value` and `--name value` forms.
//   - Negation: for every boolean (no-argument) long option `--name`,
//     `--no-name` is also accepted and marks the option negated.
//     Negation is long-only (`-no-json` is a short-bundle error).
//   - `--` terminates option parsing; everything after it is positional.
//   - Unknown options are errors naming the offending option (the caller
//     maps that to a usage error, exit 2).
//   - A bare `=` is only special after an option name: a positional
//     token containing `=` (e.g. `wet=1`) passes through verbatim.
//   - `-` alone is a positional argument.
//
// By default options may appear anywhere before `--` (GNU permute-style
// scanning of the argv slice). Spec.StopAtFirstArg switches to
// scan-until-first-positional, used by `add`, whose target and
// VAR=value positionals must be taken verbatim.
package args

import (
	"fmt"
	"strings"
)

// Arity describes how many values an option consumes.
type Arity int

const (
	// NoArg is a boolean flag.
	NoArg Arity = iota
	// RequiredArg consumes exactly one value.
	RequiredArg
)

// Spec declares the options a command accepts. A nil map means the
// command accepts no options of that kind.
type Spec struct {
	// Shorts maps a short-option letter to its arity.
	Shorts map[byte]Arity
	// ShortLong optionally names the long form a short option stands
	// for, so both spellings report the same canonical Opt.Name
	// (e.g. 'h' -> "help").
	ShortLong map[byte]string
	// Longs maps a long-option name (without dashes) to its arity.
	Longs map[string]Arity
	// StopAtFirstArg ends option scanning at the first positional
	// argument; the positional and everything after it are returned
	// verbatim (a later `--` is kept as a literal positional).
	StopAtFirstArg bool
}

// Opt is one parsed option occurrence.
type Opt struct {
	// Name is the canonical name: the long name when one exists
	// (directly or via ShortLong), otherwise the short letter.
	Name string
	// Short is the short letter, or 0 for long-only options.
	Short byte
	// Long is the long name, or "" for short-only options.
	Long string
	// Value is the consumed value, if any.
	Value string
	// HasValue distinguishes an empty explicit value (`--max-run=`)
	// from no value at all.
	HasValue bool
	// Negated is set for the `--no-name` spelling of a boolean long
	// option.
	Negated bool
}

// Result is the parse outcome: options in order of appearance, then
// positional arguments.
type Result struct {
	Opts []Opt
	Args []string
}

// Seen reports whether the option appeared at all (negated counts).
func (r *Result) Seen(name string) bool {
	for _, o := range r.Opts {
		if o.Name == name {
			return true
		}
	}
	return false
}

// Bool reports the boolean state of the named no-argument option; the
// last occurrence wins, and a negated spelling yields false. Options
// with a value are reported as seen with a true value only if they
// appeared non-negated.
func (r *Result) Bool(name string) bool {
	v := false
	for _, o := range r.Opts {
		if o.Name == name {
			v = !o.Negated
		}
	}
	return v
}

// Value returns the last value of the named option and whether it was
// seen (even with an empty explicit value).
func (r *Result) Value(name string) (string, bool) {
	var v string
	seen := false
	for _, o := range r.Opts {
		if o.Name == name {
			v, seen = o.Value, true
		}
	}
	return v, seen
}

// Help reports whether a help option (-h / --help) appeared.
func (r *Result) Help() bool { return r.Bool("help") }

// ParseError describes a rejected option. Option is the offending
// spelling as the user wrote it (e.g. `--wat` or `-x`). For an
// ambiguous prefix, Candidates holds the matches (always two or more)
// and Reason is empty.
type ParseError struct {
	Option     string
	Reason     string
	Candidates []string
}

func (e *ParseError) Error() string {
	if len(e.Candidates) > 1 {
		return fmt.Sprintf("ambiguous flag %q, could be: %s",
			e.Option, strings.Join(e.Candidates, ", "))
	}
	return fmt.Sprintf("%s: %s", e.Option, e.Reason)
}

func unknown(opt string) error {
	return &ParseError{Option: opt, Reason: "unknown option"}
}

// Parse scans args per the spec. On error, nothing is returned: the
// caller prints err (which names the offending option) as a usage error.
func (s Spec) Parse(args []string) (*Result, error) {
	res := &Result{}
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			res.Args = append(res.Args, args[i+1:]...)
			return res, nil
		case len(a) > 2 && a[0] == '-' && a[1] == '-':
			n, err := s.parseLong(a[2:], args, i, res)
			if err != nil {
				return nil, err
			}
			i += n
		case len(a) > 1 && a[0] == '-':
			n, err := s.parseShort(a[1:], args, i, res)
			if err != nil {
				return nil, err
			}
			i += n
		default:
			if s.StopAtFirstArg {
				res.Args = append(res.Args, args[i:]...)
				return res, nil
			}
			res.Args = append(res.Args, a)
			i++
		}
	}
	return res, nil
}

// longArity resolves a long name, following the automatic `--no-`
// negation of boolean options. The returned bool reports negation.
func (s Spec) longArity(name string) (Arity, string, bool, bool) {
	if ar, ok := s.Longs[name]; ok {
		return ar, name, false, true
	}
	if rest, ok := strings.CutPrefix(name, "no-"); ok {
		if ar, ok := s.Longs[rest]; ok && ar == NoArg {
			return NoArg, rest, true, true
		}
	}
	return 0, "", false, false
}

// parseLong handles one `--name[=value]` token (name without the
// dashes). A required-argument long without `=` consumes the next argv
// element as its value. Returns how many argv elements were consumed.
func (s Spec) parseLong(body string, args []string, i int, res *Result) (int, error) {
	written := "--" + body
	name := body
	var value string
	hasValue := false
	if idx := strings.Index(body, "="); idx >= 0 {
		name, value, hasValue = body[:idx], body[idx+1:], true
	}
	ar, canon, negated, ok, cands := s.resolveLong(name)
	if !ok {
		if len(cands) > 1 {
			return 0, ambiguousFlag("--"+name, cands)
		}
		return 0, unknown("--" + name)
	}
	opt := Opt{Name: canon, Long: canon, Negated: negated}
	if ar == RequiredArg {
		switch {
		case hasValue:
			opt.Value, opt.HasValue = value, true
		case i+1 < len(args):
			opt.Value, opt.HasValue = args[i+1], true
			res.Opts = append(res.Opts, opt)
			return 2, nil
		default:
			return 0, &ParseError{Option: written, Reason: "requires a value"}
		}
	} else if hasValue {
		return 0, &ParseError{Option: written, Reason: "takes no value"}
	}
	res.Opts = append(res.Opts, opt)
	return 1, nil
}

// parseShort handles one short bundle (letters without the dash).
// Returns how many argv elements were consumed. A required-argument
// short takes the rest of the bundle as its inline value (`-j5`), or
// the next argv element when it ends the bundle (`-j 5`).
func (s Spec) parseShort(bundle string, args []string, i int, res *Result) (int, error) {
	for j := 0; j < len(bundle); j++ {
		ar, c, ok, cands := s.resolveShort(bundle[j])
		if !ok {
			if len(cands) > 1 {
				return 0, ambiguousFlag("-"+string(bundle[j]), dashedCandidates(cands))
			}
			return 0, unknown("-" + string(bundle[j]))
		}
		name := string(c)
		if ln, ok := s.ShortLong[c]; ok {
			name = ln
		}
		opt := Opt{Name: name, Short: c, Long: s.ShortLong[c]}
		if ar == RequiredArg {
			switch {
			case j+1 < len(bundle):
				opt.Value, opt.HasValue = bundle[j+1:], true
			case i+1 < len(args):
				opt.Value, opt.HasValue = args[i+1], true
				res.Opts = append(res.Opts, opt)
				return 2, nil
			default:
				return 0, &ParseError{Option: "-" + string(c), Reason: "requires a value"}
			}
			res.Opts = append(res.Opts, opt)
			return 1, nil
		}
		res.Opts = append(res.Opts, opt)
	}
	return 1, nil
}
