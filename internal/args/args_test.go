package args

import (
	"reflect"
	"strings"
	"testing"
)

// cliSpec is close to the real shapes the away CLI declares: a
// required-argument long (max-run), boolean longs (json, ui), and
// short options with and without values (-i, -t, -h).
var cliSpec = Spec{
	Shorts:    map[byte]Arity{'h': NoArg, 'i': NoArg, 't': RequiredArg},
	ShortLong: map[byte]string{'h': "help"},
	Longs: map[string]Arity{
		"help": NoArg, "json": NoArg, "ui": NoArg,
		"max-run": RequiredArg, "older-than": RequiredArg,
	},
}

type want struct {
	opts []Opt
	args []string
}

func TestParseTable(t *testing.T) {
	cases := []struct {
		name string
		spec Spec
		in   []string
		want want
		err  string // substring of the expected error; empty = success
	}{
		// Short bundling.
		{"single short", cliSpec, []string{"-i"}, want{opts: []Opt{{Name: "i", Short: 'i'}}}, ""},
		{"bundled shorts", cliSpec, []string{"-ihi"}, want{opts: []Opt{
			{Name: "i", Short: 'i'}, {Name: "help", Short: 'h', Long: "help"}, {Name: "i", Short: 'i'},
		}}, ""},
		{"bundled with trailing value short", cliSpec, []string{"-it", "5s"}, want{opts: []Opt{
			{Name: "i", Short: 'i'}, {Name: "t", Short: 't', Value: "5s", HasValue: true},
		}}, ""},
		{"inline short value", cliSpec, []string{"-it5s"}, want{opts: []Opt{
			{Name: "i", Short: 'i'}, {Name: "t", Short: 't', Value: "5s", HasValue: true},
		}}, ""},
		{"inline value survives dashes", cliSpec, []string{"-t-5"}, want{opts: []Opt{
			{Name: "t", Short: 't', Value: "-5", HasValue: true},
		}}, ""},
		{"dangling short value", cliSpec, []string{"-t"}, want{}, "requires a value"},
		{"unknown short in bundle", cliSpec, []string{"-ix"}, want{}, "-x: unknown option"},

		// Long forms.
		{"long bool", cliSpec, []string{"--json"}, want{opts: []Opt{{Name: "json", Long: "json"}}}, ""},
		{"long with space value", cliSpec, []string{"--max-run", "20m"}, want{opts: []Opt{
			{Name: "max-run", Long: "max-run", Value: "20m", HasValue: true},
		}}, ""},
		{"long with = value", cliSpec, []string{"--max-run=20m"}, want{opts: []Opt{
			{Name: "max-run", Long: "max-run", Value: "20m", HasValue: true},
		}}, ""},
		{"long = empty is set", cliSpec, []string{"--max-run="}, want{opts: []Opt{
			{Name: "max-run", Long: "max-run", Value: "", HasValue: true},
		}}, ""},
		{"long space empty is set", cliSpec, []string{"--max-run", ""}, want{opts: []Opt{
			{Name: "max-run", Long: "max-run", Value: "", HasValue: true},
		}}, ""},
		{"long value containing =", cliSpec, []string{"--max-run=a=b"}, want{opts: []Opt{
			{Name: "max-run", Long: "max-run", Value: "a=b", HasValue: true},
		}}, ""},
		{"dangling long value", cliSpec, []string{"--max-run"}, want{}, "requires a value"},
		{"bool long rejects = value", cliSpec, []string{"--json=1"}, want{}, "takes no value"},
		{"unknown long", cliSpec, []string{"--wat"}, want{}, "--wat: unknown option"},
		{"unknown long with value", cliSpec, []string{"--wat=1"}, want{}, "--wat: unknown option"},
		{"empty long name", cliSpec, []string{"--=1"}, want{}, "--: unknown option"},

		// Negation (long-only, boolean options only).
		{"negate json", cliSpec, []string{"--no-json"}, want{opts: []Opt{
			{Name: "json", Long: "json", Negated: true},
		}}, ""},
		{"negate help", cliSpec, []string{"--no-help"}, want{opts: []Opt{
			{Name: "help", Long: "help", Negated: true},
		}}, ""},
		{"negation of valued option is unknown", cliSpec, []string{"--no-max-run"}, want{}, "--no-max-run: unknown option"},
		{"negation is long-only", cliSpec, []string{"-no-json"}, want{}, "-n: unknown option"},

		// `--` termination and positionals.
		{"terminator", cliSpec, []string{"--json", "--", "--ui", "wet=1", "--"}, want{
			opts: []Opt{{Name: "json", Long: "json"}},
			args: []string{"--ui", "wet=1", "--"},
		}, ""},
		{"trailing terminator", cliSpec, []string{"--"}, want{}, ""},
		{"positional with =", cliSpec, []string{"--json", "wet=1", "n=200"}, want{
			opts: []Opt{{Name: "json", Long: "json"}},
			args: []string{"wet=1", "n=200"},
		}, ""},
		{"bare dash is positional", cliSpec, []string{"-"}, want{args: []string{"-"}}, ""},
		{"mixed", cliSpec, []string{"-i", "--json", "id", "--ui"}, want{
			opts: []Opt{{Name: "i", Short: 'i'}, {Name: "json", Long: "json"}, {Name: "ui", Long: "ui"}},
			args: []string{"id"},
		}, ""},

		// StopAtFirstArg (add-style): first positional freezes parsing.
		{stopSpecName, stopSpec, []string{"--ui", "--max-run=1h", "all", "wet=1", "--ui"}, want{
			opts: []Opt{{Name: "ui", Long: "ui"}, {Name: "max-run", Long: "max-run", Value: "1h", HasValue: true}},
			args: []string{"all", "wet=1", "--ui"},
		}, ""},
		{stopSpecName, stopSpec, []string{"--", "--ui", "x"}, want{args: []string{"--ui", "x"}}, ""},
		{stopSpecName, stopSpec, []string{"--ui", "--", "all"}, want{
			opts: []Opt{{Name: "ui", Long: "ui"}}, args: []string{"all"},
		}, ""},
		{stopSpecName, stopSpec, []string{"--wat", "all"}, want{}, "--wat: unknown option"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := tc.spec.Parse(tc.in)
			if tc.err != "" {
				if err == nil {
					t.Fatalf("Parse(%v) succeeded, want error containing %q", tc.in, tc.err)
				}
				if !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("error %q lacks %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%v): %v", tc.in, err)
			}
			if !reflect.DeepEqual(res.Opts, tc.want.opts) || !reflect.DeepEqual(res.Args, tc.want.args) {
				t.Fatalf("got %+v / args %v, want %+v / %v", res.Opts, res.Args, tc.want.opts, tc.want.args)
			}
		})
	}
}

const stopSpecName = "stop-at-first-positional"

var stopSpec = Spec{
	StopAtFirstArg: true,
	Longs:          map[string]Arity{"ui": NoArg, "max-run": RequiredArg},
}

// TestBoolAndValueAccessors pins the canonical-name resolution: -h and
// --help report the same name, last occurrence wins, negation yields
// false.
func TestBoolAndValueAccessors(t *testing.T) {
	res, err := cliSpec.Parse([]string{"-h", "--json", "--no-json"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Help() || res.Bool("help") != true {
		t.Fatalf("help not visible through both spellings: %+v", res.Opts)
	}
	if res.Bool("json") {
		t.Fatal("--no-json must win over --json (last occurrence)")
	}
	if res.Seen("json") != true {
		t.Fatal("negated option still counts as seen")
	}
	res, err = cliSpec.Parse([]string{"--max-run=1h", "--max-run=2h"})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := res.Value("max-run"); !ok || v != "2h" {
		t.Fatalf("Value(max-run) = %q,%v want 2h,true", v, ok)
	}
}

// TestErrorNamesOption pins the usage-error contract: the message names
// the offending option exactly as written.
func TestErrorNamesOption(t *testing.T) {
	_, err := cliSpec.Parse([]string{"--wat", "-x"})
	if err == nil || err.Error() != `--wat: unknown option` {
		t.Fatalf("first offending option must be reported, got %v", err)
	}
}
