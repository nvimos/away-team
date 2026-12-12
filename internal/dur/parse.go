// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
//
// Parse, String and JSON forms for the frozen Duration type (internal/dur/dur.go,
// which is not modified here). Semantics per brief §2 decision #2 / spec §3.1:
//
//   - Units: s, m, h, d, w, mo (=30 days fixed), y (=365 days fixed).
//   - Combined forms allowed ("1h30m"); any order, repeated units sum.
//   - Plain integers are an error ("120" needs a unit) — except a plain
//     zero ("0", "00", ...), which parses to the zero Duration (unset).
//   - "0s"/"0m" etc. also parse to zero. Zero is the "unset" sentinel:
//     callers for which zero is meaningless (--older-than) must check
//     IsZero and reject; for --max-run zero means "no cap".
//   - Negative values are errors ("-5m", any leading sign).
//   - No fractions ("1.5h"), no other units ("1ms", "1ns"), no internal
//     whitespace, uppercase units rejected. Outer whitespace is trimmed.
//   - Overflow beyond int64 seconds is an error. Note Std() still
//     overflows time.Duration for values over ~292 years; callers clamp.
package dur

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// unitSeconds maps each accepted unit suffix to seconds. "mo" must be
// tried before "m" during parsing (longest match).
var unitSeconds = map[string]int64{
	"s":  1,
	"m":  60,
	"h":  60 * 60,
	"d":  24 * 60 * 60,
	"w":  7 * 24 * 60 * 60,
	"mo": 30 * 24 * 60 * 60,
	"y":  365 * 24 * 60 * 60,
}

// Parse parses a duration string into a Duration. See package notes.
func Parse(s string) (Duration, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return Duration{}, fmt.Errorf("dur: empty duration")
	}
	if t[0] == '-' || t[0] == '+' {
		return Duration{}, fmt.Errorf("dur: signed duration %q not allowed", s)
	}
	// Plain-integer fast path: digits only. Only zero is valid (unset).
	if isAllDigits(t) {
		n, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return Duration{}, fmt.Errorf("dur: invalid duration %q: %v", s, err)
		}
		if n == 0 {
			return Duration{}, nil
		}
		return Duration{}, fmt.Errorf("dur: plain integer %q without unit (want e.g. 20m, 1h30m; units s m h d w mo y)", s)
	}

	var total int64
	rest := t
	for len(rest) > 0 {
		// Number: one or more ASCII digits.
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i == 0 {
			return Duration{}, fmt.Errorf("dur: invalid duration %q: expected number at %q", s, rest)
		}
		numStr := rest[:i]
		rest = rest[i:]
		if rest == "" {
			return Duration{}, fmt.Errorf("dur: invalid duration %q: missing unit after %q", s, numStr)
		}
		num, err := strconv.ParseInt(numStr, 10, 64)
		if err != nil {
			return Duration{}, fmt.Errorf("dur: invalid duration %q: number %q out of range", s, numStr)
		}
		// Unit: longest match first ("mo" before "m").
		var mult int64
		if strings.HasPrefix(rest, "mo") {
			mult = unitSeconds["mo"]
			rest = rest[2:]
		} else {
			m, ok := unitSeconds[string(rest[0])]
			if !ok {
				return Duration{}, fmt.Errorf("dur: invalid duration %q: unknown unit at %q (want s m h d w mo y)", s, rest)
			}
			mult = m
			rest = rest[1:]
		}
		// Checked multiply/add in int64 seconds.
		if num != 0 && mult > maxInt64/num {
			return Duration{}, fmt.Errorf("dur: duration %q overflows", s)
		}
		add := num * mult
		if total > maxInt64-add {
			return Duration{}, fmt.Errorf("dur: duration %q overflows", s)
		}
		total += add
	}
	return Duration{Seconds: total}, nil
}

const maxInt64 = int64(^uint64(0) >> 1)

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// Validate reports whether d is a legal stored duration (non-negative).
func (d Duration) Validate() error {
	if d.Seconds < 0 {
		return fmt.Errorf("dur: negative duration %d", d.Seconds)
	}
	return nil
}

// String returns the canonical form ("0s", "20m", "1h30m", "1mo").
// Greedy decomposition y > mo > w > d > h > m > s, so 30d renders as
// "1mo" and 14d as "2w". A manually constructed negative renders with '-'.
func (d Duration) String() string {
	if d.Seconds == 0 {
		return "0s"
	}
	neg := d.Seconds < 0
	n := d.Seconds
	if neg {
		n = -n
	}
	units := []struct {
		suffix string
		secs   int64
	}{
		{"y", unitSeconds["y"]},
		{"mo", unitSeconds["mo"]},
		{"w", unitSeconds["w"]},
		{"d", unitSeconds["d"]},
		{"h", unitSeconds["h"]},
		{"m", unitSeconds["m"]},
		{"s", 1},
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for _, u := range units {
		if n >= u.secs {
			fmt.Fprintf(&b, "%d%s", n/u.secs, u.suffix)
			n %= u.secs
		}
	}
	return b.String()
}

// MarshalJSON encodes as the canonical string form ("20m", "0s").
// UnmarshalJSON additionally accepts a bare number (seconds) and the
// legacy default struct form {"Seconds":1200} written before this
// marshaler existed, so old store files keep loading.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON implements json.Unmarshaler.
func (d *Duration) UnmarshalJSON(data []byte) error {
	t := strings.TrimSpace(string(data))
	if t == "null" {
		d.Seconds = 0
		return nil
	}
	if strings.HasPrefix(t, "{") {
		var legacy struct {
			Seconds int64
		}
		if err := json.Unmarshal(data, &legacy); err != nil {
			return fmt.Errorf("dur: invalid duration object: %v", err)
		}
		d.Seconds = legacy.Seconds
		return nil
	}
	if strings.HasPrefix(t, "\"") {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("dur: invalid duration string: %v", err)
		}
		v, err := Parse(s)
		if err != nil {
			// Tolerate a leading '-' only via direct seconds form
			// ("-1200" never valid); report the parse error as-is.
			return err
		}
		d.Seconds = v.Seconds
		return nil
	}
	// Bare number: seconds.
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return fmt.Errorf("dur: invalid duration %q", t)
	}
	d.Seconds = n
	return nil
}

// MarshalText encodes as the canonical string form.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(d.String()), nil
}

// UnmarshalText parses the canonical string form (see Parse).
func (d *Duration) UnmarshalText(text []byte) error {
	v, err := Parse(string(text))
	if err != nil {
		return err
	}
	d.Seconds = v.Seconds
	return nil
}
