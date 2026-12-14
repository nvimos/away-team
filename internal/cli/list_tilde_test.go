package cli

import "testing"

func TestTildeDir(t *testing.T) {
	t.Parallel()
	const home = `C:\Users\me`
	for _, c := range []struct{ dir, want string }{
		{`C:\Users\me\ws\x`, "~/ws/x"},
		{`c:\users\ME\ws`, "~/ws"},
		{`C:\Users\me`, "~"},
		{`C:\Users\meg\ws`, "C:/Users/meg/ws"},
		{`Q:\moo`, "Q:/moo"},
	} {
		if got := tildeDir(c.dir, home); got != c.want {
			t.Errorf("tildeDir(%q) = %q, want %q", c.dir, got, c.want)
		}
	}
	if got := tildeDir(`Q:\moo`, ""); got != "Q:/moo" {
		t.Errorf("unknown home: %q", got)
	}
}
