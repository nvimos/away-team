package main

import "testing"

// The launcher passes its command line through the Windows quoting
// rules (CommandLineToArgvW), so the child's os.Args match what the
// scheduled task registered: quoted paths with spaces, doubled
// backslashes before a quote, an empty argument kept as "".
func TestJoinCommandLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		want string
	}{
		{"plain", []string{`C:\tools\away.exe`, "tick-all"}, `C:\tools\away.exe tick-all`},
		{"path with spaces", []string{`C:\some dir\away.exe`, "tick-all"}, `"C:\some dir\away.exe" tick-all`},
		{"empty argument", []string{"away.exe", ""}, `away.exe ""`},
		{"embedded quote", []string{`C:\x\a"b.exe`}, `"C:\x\a\"b.exe"`},
		{"trailing backslash in a quoted path", []string{`C:\some dir\`}, `"C:\some dir\\"`},
		{"no program at all", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := joinCommandLine(tc.argv); got != tc.want {
				t.Errorf("joinCommandLine(%v) = %q, want %q", tc.argv, got, tc.want)
			}
		})
	}
}
