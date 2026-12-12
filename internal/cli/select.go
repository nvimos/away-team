// Selection parsing for `away cancel -i` (away-spec.md section 3.2):
// commas and spaces as separators, inclusive ranges (1-4), reversed ranges
// normalized (20-10 == 10..20), duplicates collapsed, result sorted.
package cli

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ParseSelection parses a selection string into 1-based line numbers.
// Tokens are separated by commas and/or whitespace (spaces, tabs, and
// the CR/LF that terminates a line read from stdin, so an
// Enter-terminated line parses exactly like a space-separated one);
// each token is a single number or an inclusive range N-M (M<N is
// normalized). Anything else, zero, or a malformed range is an error.
func ParseSelection(s string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if a, b, ok := strings.Cut(tok, "-"); ok {
			lo, err1 := strconv.Atoi(a)
			hi, err2 := strconv.Atoi(b)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("invalid selection %q", tok)
			}
			if lo < 1 || hi < 1 {
				return nil, fmt.Errorf("selections are 1-based: %q", tok)
			}
			if lo > hi {
				lo, hi = hi, lo
			}
			for n := lo; n <= hi; n++ {
				if !seen[n] {
					seen[n] = true
					out = append(out, n)
				}
			}
			continue
		}
		n, err := strconv.Atoi(tok)
		if err != nil {
			return nil, fmt.Errorf("invalid selection %q", tok)
		}
		if n < 1 {
			return nil, fmt.Errorf("selections are 1-based: %q", tok)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out, nil
}
