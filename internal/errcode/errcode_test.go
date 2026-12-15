package errcode

import "testing"

func TestLookupFormsAndUnknown(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		code    int64
		wantOK  bool
		wantHex uint32
	}{
		{"signed", -2147024894, true, 0x80070002},
		{"unsigned decimal", 2147942402, true, 0x80070002},
		{"unsigned hex int", int64(0x80070002), true, 0x80070002},
		{"win32 2", 2, true, 0x80070002},
		{"unknown", 1234, false, 0x000004D2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hex, text, ok := Lookup(tc.code)
			if ok != tc.wantOK || hex != tc.wantHex {
				t.Fatalf("Lookup(%d) = %08X,%q,%v want %08X,%v", tc.code, hex, text, ok, tc.wantHex, tc.wantOK)
			}
			if ok && text == "" {
				t.Fatal("known code has empty explanation")
			}
		})
	}
	for _, s := range []string{"-2147024894", "0x80070002", "2147942402", "2"} {
		if _, _, ok := LookupString(s); !ok {
			t.Errorf("LookupString(%q) did not match", s)
		}
	}
	if _, _, ok := LookupString("exit code 2"); ok {
		t.Error("LookupString matched prose")
	}
}

func TestFormatAndAnnotate(t *testing.T) {
	t.Parallel()
	got := Format(-2147024894)
	if got == "" || !contains(got, "0x80070002") || !contains(got, "file not found") {
		t.Fatalf("Format known = %q", got)
	}
	if got := Format(1234); got != "1234 (0x000004D2)" {
		t.Fatalf("Format unknown = %q", got)
	}
	if got := Annotate("exit code 2"); got != "exit code 2" {
		t.Fatalf("Annotate prose changed: %q", got)
	}
	if got := Annotate("-2147024894"); !contains(got, "file not found") {
		t.Fatalf("Annotate code = %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
