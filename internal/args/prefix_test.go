// Tests for the prefix resolver (openspec: away-prefix-matching).
package args

import (
	"strings"
	"testing"
)

func TestResolveCommand(t *testing.T) {
	names := []string{"add", "resume", "prune", "list", "status", "logs",
		"run", "cancel", "remove", "stop", "enable", "disable",
		"tick-all", "help"}
	cases := []struct {
		arg        string
		resolved   string
		ok         bool
		candidates []string
	}{
		{arg: "list", resolved: "list", ok: true},
		// Case-insensitive exact wins (rule 4).
		{arg: "LIST", resolved: "list", ok: true},
		{arg: "List", resolved: "list", ok: true},
		// Unique prefixes.
		{arg: "li", resolved: "list", ok: true},
		{arg: "ad", resolved: "add", ok: true},
		{arg: "sta", resolved: "status", ok: true},
		{arg: "he", resolved: "help", ok: true},
		// Ambiguous: candidates in declaration order.
		{arg: "l", ok: false, candidates: []string{"list", "logs"}},
		{arg: "r", ok: false, candidates: []string{"resume", "run", "remove"}},
		{arg: "re", ok: false, candidates: []string{"resume", "remove"}},
		// No match: falls through to the caller's rules.
		{arg: "zorp", ok: false},
	}
	for _, tc := range cases {
		resolved, cands, ok := ResolveCommand(tc.arg, names)
		if tc.ok {
			if !ok || resolved != tc.resolved {
				t.Errorf("ResolveCommand(%q) = %q, %v; want %q", tc.arg, resolved, ok, tc.resolved)
			}
			continue
		}
		if ok {
			t.Errorf("ResolveCommand(%q) resolved to %q, want refusal", tc.arg, resolved)
		}
		if strings.Join(cands, "|") != strings.Join(tc.candidates, "|") {
			t.Errorf("ResolveCommand(%q) candidates = %v, want %v", tc.arg, cands, tc.candidates)
		}
	}
}

func TestLongFlagPrefix(t *testing.T) {
	spec := Spec{Longs: map[string]Arity{"timeout": RequiredArg, "ui": NoArg}}
	// Unique prefix resolves with its value (values untouched).
	res, err := spec.Parse([]string{"--tim", "5m"})
	if err != nil {
		t.Fatalf("--tim: %v", err)
	}
	if !res.Seen("timeout") || res.Opts[0].Value != "5m" {
		t.Fatalf("--tim resolved wrong: %+v", res.Opts)
	}
	// --i prefix rule: long flags match by prefix even at one letter.
	ispec := Spec{Longs: map[string]Arity{"interactive": RequiredArg}}
	res, err = ispec.Parse([]string{"--i", "x"})
	if err != nil || !res.Seen("interactive") || res.Opts[0].Value != "x" {
		t.Fatalf("--i: err=%v opts=%+v", err, res.Opts)
	}
	// Case-insensitive when only one casing exists.
	res, err = spec.Parse([]string{"--TIM=5m"})
	if err != nil || !res.Seen("timeout") || res.Opts[0].Value != "5m" {
		t.Fatalf("--TIM: err=%v opts=%+v", err, res.Opts)
	}
	// `=` form keeps the empty value.
	res, err = spec.Parse([]string{"--tim="})
	if err != nil || !res.Seen("timeout") || res.Opts[0].Value != "" || !res.Opts[0].HasValue {
		t.Fatalf("--tim=: err=%v opts=%+v", err, res.Opts)
	}
}

func TestLongFlagAmbiguous(t *testing.T) {
	spec := Spec{Longs: map[string]Arity{"alpha": NoArg, "amber": NoArg}}
	_, err := spec.Parse([]string{"--a"})
	if err == nil {
		t.Fatal("--a: want an ambiguity error")
	}
	pe, ok := err.(*ParseError)
	if !ok {
		t.Fatalf("err type %T", err)
	}
	want := `ambiguous flag "--a", could be: --alpha, --amber`
	if pe.Error() != want {
		t.Errorf("message = %q, want %q", pe.Error(), want)
	}
	// Exact still wins over a longer flag sharing the prefix.
	spec2 := Spec{Longs: map[string]Arity{"json": NoArg, "jsonx": NoArg}}
	res, err := spec2.Parse([]string{"--json"})
	if err != nil || !res.Seen("json") {
		t.Fatalf("exact --json: err=%v opts=%+v", err, res.Opts)
	}
	// Nothing matches: today's unknown-option error, unchanged.
	if _, err := spec.Parse([]string{"--zz"}); err == nil || strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("--zz: err=%v, want plain unknown", err)
	}
}

func TestNegationPrefix(t *testing.T) {
	spec := Spec{Longs: map[string]Arity{"json": NoArg}}
	res, err := spec.Parse([]string{"--no-j"})
	if err != nil {
		t.Fatalf("--no-j: %v", err)
	}
	if !res.Seen("json") || res.Bool("json") {
		t.Fatalf("--no-j: opts=%+v bool=%v", res.Opts, res.Bool("json"))
	}
}

func TestShortFlagCase(t *testing.T) {
	// Only one casing defined: any casing the user types resolves to it.
	spec := Spec{Shorts: map[byte]Arity{'v': NoArg}, ShortLong: map[byte]string{'v': "verbose"}}
	res, err := spec.Parse([]string{"-V"})
	if err != nil || !res.Seen("verbose") {
		t.Fatalf("-V: err=%v opts=%+v", err, res.Opts)
	}
	// Both casings defined: case disambiguates exactly as typed.
	spec2 := Spec{Shorts: map[byte]Arity{'v': NoArg, 'V': NoArg}}
	res, err = spec2.Parse([]string{"-V"})
	if err != nil || res.Opts[0].Short != 'V' {
		t.Fatalf("-V dual: err=%v opts=%+v", err, res.Opts)
	}
	res, err = spec2.Parse([]string{"-v"})
	if err != nil || res.Opts[0].Short != 'v' {
		t.Fatalf("-v dual: err=%v opts=%+v", err, res.Opts)
	}
	// No casing matches: unknown, unchanged.
	if _, err := spec2.Parse([]string{"-x"}); err == nil {
		t.Fatal("-x: want unknown option")
	}
}

func TestBundleUnaffected(t *testing.T) {
	// Bundles keep working; each letter resolves (exact or ci-unique).
	spec := Spec{
		Shorts:    map[byte]Arity{'j': NoArg, 'w': NoArg, 'f': NoArg},
		ShortLong: map[byte]string{'j': "json"},
	}
	res, err := spec.Parse([]string{"-jwf"})
	if err != nil || len(res.Opts) != 3 || res.Opts[0].Name != "json" {
		t.Fatalf("-jwf: err=%v opts=%+v", err, res.Opts)
	}
}
