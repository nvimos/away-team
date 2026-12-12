// Author: Muse Ember 1.1 Free (opencode/muse-ember-1.1-free)
package dur

import (
	"encoding/json"
	"testing"
)

func TestParseValid(t *testing.T) {
	const day = int64(86400)
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},    // unset sentinel (plain-zero exception)
		{"00", 0},   // plain zero, any spelling
		{"0s", 0},   // zero with unit
		{"0m0s", 0}, // combined zero
		{"1s", 1},
		{"90s", 90},
		{"1m", 60},
		{"20m", 20 * 60}, // default --max-run
		{"1h", 3600},
		{"1h30m", 5400},
		{"30m1h", 5400}, // any order
		{"1h1h", 7200},  // repeated units sum
		{"1d", day},
		{"1w", 7 * day},
		{"1mo", 30 * day}, // mo = 30 days fixed
		{"2mo", 60 * day},
		{"1y", 365 * day}, // y = 365 days fixed
		{"1y2mo3w4d5h6m7s", 365*day + 60*day + 21*day + 4*day + 5*3600 + 6*60 + 7},
		{" 20m ", 1200}, // outer whitespace trimmed
		{"007m", 420},   // leading zeros in a component
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): unexpected error %v", c.in, err)
			continue
		}
		if got.Seconds != c.want {
			t.Errorf("Parse(%q) = %d s, want %d", c.in, got.Seconds, c.want)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	cases := []string{
		"",                       // empty
		"   ",                    // whitespace only
		"120",                    // plain integer (non-zero) needs a unit
		"1",                      // plain integer
		"-5m",                    // negative
		"-0",                     // signed zero still a sign
		"+5m",                    // explicit sign rejected
		"1.5h",                   // fractions not allowed
		"1.5",                    // fraction / plain
		"h",                      // missing number
		"1h30",                   // missing unit on last component
		"1x",                     // unknown unit
		"1ms",                    // ms is not an accepted unit (parses m, then s without number)
		"1ns",                    // ns not accepted
		"1H",                     // uppercase units rejected
		"1MO",                    // uppercase rejected
		"1h 30m",                 // internal whitespace
		"1 h",                    // whitespace between number and unit
		"abc",                    // garbage
		"1h30x",                  // trailing garbage unit
		"--5m",                   // double sign
		"999999999999999999999y", // component overflow
		"9223372036854775807y",   // multiply overflow
	}
	for _, in := range cases {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %v, want error", in, got)
		}
	}
}

func TestParseMoVsM(t *testing.T) {
	// "mo" must win over "m": 1mo is a month, 1m1... is minutes.
	if d, err := Parse("1mo1m"); err != nil || d.Seconds != 30*86400+60 {
		t.Errorf("Parse(1mo1m) = %v, %v; want month+minute", d, err)
	}
	if d, err := Parse("1m"); err != nil || d.Seconds != 60 {
		t.Errorf("Parse(1m) = %v, %v; want 60", d, err)
	}
}

func TestStringAndRoundTrip(t *testing.T) {
	cases := []struct {
		secs int64
		want string
	}{
		{0, "0s"},
		{1, "1s"},
		{59, "59s"},
		{60, "1m"},
		{90, "1m30s"},
		{1200, "20m"},
		{3600, "1h"},
		{5400, "1h30m"},
		{86400, "1d"},
		{7 * 86400, "1w"},
		{14 * 86400, "2w"},
		{30 * 86400, "1mo"},
		{365 * 86400, "1y"},
		{366 * 86400, "1y1d"},
		{-90, "-1m30s"},
	}
	for _, c := range cases {
		d := Duration{Seconds: c.secs}
		if got := d.String(); got != c.want {
			t.Errorf("Duration{%d}.String() = %q, want %q", c.secs, got, c.want)
		}
		if c.secs >= 0 {
			back, err := Parse(d.String())
			if err != nil || back.Seconds != c.secs {
				t.Errorf("round-trip %q: Parse(String()) = %v, %v, want %d", c.want, back, err, c.secs)
			}
		}
	}
}

func TestJSONRoundTrip(t *testing.T) {
	d := Duration{Seconds: 1200}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"20m"` {
		t.Errorf("Marshal = %s, want %q", b, `"20m"`)
	}
	var back Duration
	if err := json.Unmarshal(b, &back); err != nil || back != d {
		t.Errorf("round-trip = %v, %v; want %v", back, err, d)
	}
	// Zero marshals as "0s" and back.
	b, _ = json.Marshal(Duration{})
	if string(b) != `"0s"` {
		t.Errorf("zero Marshal = %s, want %q", b, `"0s"`)
	}
	// Accepted legacy/input forms.
	forms := map[string]int64{
		`"20m"`:          1200,
		`"1h30m"`:        5400,
		`"0s"`:           0,
		`1200`:           1200, // bare seconds number
		`{"Seconds":42}`: 42,   // pre-marshaler default struct encoding
		`null`:           0,
	}
	for in, want := range forms {
		var v Duration
		if err := json.Unmarshal([]byte(in), &v); err != nil {
			t.Errorf("Unmarshal(%s): %v", in, err)
			continue
		}
		if v.Seconds != want {
			t.Errorf("Unmarshal(%s) = %d, want %d", in, v.Seconds, want)
		}
	}
	// Bad forms error.
	for _, in := range []string{`"120"`, `"nope"`, `{"Seconds":"x"}`, `1.5`} {
		var v Duration
		if err := json.Unmarshal([]byte(in), &v); err == nil {
			t.Errorf("Unmarshal(%s) succeeded, want error", in)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := (Duration{Seconds: 5}).Validate(); err != nil {
		t.Errorf("positive Validate: %v", err)
	}
	if err := (Duration{}).Validate(); err != nil {
		t.Errorf("zero Validate: %v", err)
	}
	if err := (Duration{Seconds: -1}).Validate(); err == nil {
		t.Error("negative Validate succeeded, want error")
	}
}
