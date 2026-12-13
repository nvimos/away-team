// Prefix matching for commands and flags (openspec:
// nvimos-meta/openspec/changes/away-prefix-matching, approved
// 2026-12-13). Typing is forgiven, guessing is not: a case-insensitive
// prefix resolves when exactly one candidate has it; an ambiguous
// prefix reports its candidates and runs nothing.
package args

import (
	"sort"
	"strings"
)

// ResolveCommand resolves a first argument against an ordered list of
// subcommand names (display order, used verbatim in ambiguous-command
// messages). An exact match wins even when case differs (`LIST` →
// `list`); otherwise a unique case-insensitive prefix resolves. ok is
// false with two or more candidates when the prefix is ambiguous, and
// with none when nothing matches (the caller decides fall-through).
func ResolveCommand(arg string, names []string) (resolved string, candidates []string, ok bool) {
	for _, n := range names {
		if strings.EqualFold(arg, n) {
			return n, nil, true
		}
	}
	lower := strings.ToLower(arg)
	for _, n := range names {
		if strings.HasPrefix(strings.ToLower(n), lower) {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil, true
	}
	return "", candidates, false
}

// ambiguousFlag builds the ambiguous-option error: the message quotes
// what the user typed and lists the candidates (always two or more —
// a single match would have resolved).
func ambiguousFlag(option string, candidates []string) error {
	return &ParseError{Option: option, Candidates: candidates}
}

// resolveLong resolves a typed long-option name (dashes stripped) per
// the prefix rules. Exact match — including the automatic `--no-`
// negation form of a boolean long — wins; otherwise a unique
// case-insensitive prefix resolves; two or more matches refuse with
// the candidate list (sorted, display tokens with their `--no-` forms).
func (s Spec) resolveLong(typed string) (ar Arity, canon string, negated bool, ok bool, cands []string) {
	if ar, canon, negated, ok = s.longArity(typed); ok {
		return ar, canon, negated, true, nil
	}
	if typed == "" {
		// A bare `--` never reaches here (handled in Parse), but an
		// empty name must not prefix-match everything.
		return 0, "", false, false, nil
	}
	lower := strings.ToLower(typed)
	var matches []string
	for name := range s.Longs {
		if strings.HasPrefix(strings.ToLower(name), lower) {
			matches = append(matches, name)
		}
		if s.Longs[name] == NoArg && strings.HasPrefix("no-"+strings.ToLower(name), lower) {
			matches = append(matches, "no-"+name)
		}
	}
	sort.Strings(matches)
	if len(matches) == 1 {
		tok := matches[0]
		if rest, isneg := strings.CutPrefix(tok, "no-"); isneg {
			return NoArg, rest, true, true, nil
		}
		return s.Longs[tok], tok, false, true, nil
	}
	if len(matches) > 1 {
		dashed := make([]string, len(matches))
		for i, m := range matches {
			dashed[i] = "--" + m
		}
		return 0, "", false, false, dashed
	}
	return 0, "", false, false, nil
}

// resolveShort resolves one bundle letter. Single letters are their
// own prefix: an exact spec hit wins (case-sensitive, so -v and -V
// stay distinct when both are defined); otherwise a unique
// case-insensitive match resolves to that letter; otherwise unknown.
func (s Spec) resolveShort(c byte) (ar Arity, letter byte, ok bool, cands []byte) {
	if ar, ok = s.Shorts[c]; ok {
		return ar, c, true, nil
	}
	lc := lowerByte(c)
	var matches []byte
	for k := range s.Shorts {
		if lowerByte(k) == lc {
			matches = append(matches, k)
		}
	}
	if len(matches) == 1 {
		return s.Shorts[matches[0]], matches[0], true, nil
	}
	if len(matches) > 1 {
		sort.Slice(matches, func(i, j int) bool { return matches[i] < matches[j] })
		return 0, 0, false, matches
	}
	return 0, 0, false, nil
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// dashedCandidates renders short candidates with their dash.
func dashedCandidates(cands []byte) []string {
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = "-" + string(c)
	}
	return out
}
