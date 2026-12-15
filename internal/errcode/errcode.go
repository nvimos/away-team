// Package errcode maps stable OS error codes to short plain-language
// explanations (openspec away-explain-codes, TASK-371). One lookup
// accepts the signed int form, the unsigned 32-bit/hex form, and the
// Win32 error number form (HRESULT_FROM_WIN32).
package errcode

import (
	"fmt"
	"strconv"
	"strings"
)

// Entry is one code-table row. Code is the canonical HRESULT/uint32
// value; Alt lists Win32 error numbers that wrap into it.
type Entry struct {
	Code int64
	Alt  []int64
	Text string
}

// table is the code table: adding a code is one row.
var table = []Entry{
	{
		Code: int64(0x80070002),
		Alt:  []int64{2},
		Text: "file not found: the task's program does not exist; run `away enable` to re-register",
	},
}

func keyOf(code int64) uint32 {
	if code >= 0 && code <= 0xFFFFFFFF {
		return uint32(code)
	}
	return uint32(int32(code))
}

// Lookup explains a code given in signed decimal, unsigned decimal or
// hex (parsed to int64) with its unsigned or negative form. It returns
// the canonical 32-bit value, the explanation and whether it matched.
func Lookup(code int64) (uint32, string, bool) {
	k := keyOf(code)
	for _, e := range table {
		canon := keyOf(e.Code)
		if k == canon {
			return canon, e.Text, true
		}
		for _, a := range e.Alt {
			if k == keyOf(a) || (k < 0x10000 && k == uint32(a)) {
				return canon, e.Text, true
			}
		}
	}
	return k, "", false
}

// LookupString parses one token as a code (decimal signed/unsigned or
// 0x-prefixed hex) and looks it up.
func LookupString(s string) (uint32, string, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, "", false
	}
	if strings.HasPrefix(t, "0x") || strings.HasPrefix(t, "0X") {
		u, err := strconv.ParseUint(t[2:], 16, 32)
		if err != nil {
			return 0, "", false
		}
		return Lookup(int64(u))
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return 0, "", false
	}
	return Lookup(n)
}

// Format renders a nonzero code for display: signed decimal plus hex
// for HRESULT-shaped values, and the explanation when known. Unknown
// codes print unchanged (with the hex form for HRESULTs).
func Format(code int) string {
	u := uint32(code)
	base := fmt.Sprintf("%d (0x%08X)", code, u)
	if _, text, ok := Lookup(int64(code)); ok {
		return base + ": " + text
	}
	return base
}

// Annotate returns s unchanged unless the whole string is a known code;
// then the explanation is appended. This keeps stored reasons and
// errors readable wherever they are printed (list -v).
func Annotate(s string) string {
	if _, text, ok := LookupString(s); ok {
		return s + " (" + text + ")"
	}
	return s
}
