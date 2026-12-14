package toolpaths

import (
	"path/filepath"
	"strings"
	"testing"
)

// fakeFS is an Exists probe over a fixed set of slash-cleaned paths.
type fakeFS map[string]bool

func (f fakeFS) exists(p string) bool { return f[filepath.Clean(p)] }

func fakeResolver(files []string, env []string, config map[string][]string) Resolver {
	fs := fakeFS{}
	for _, f := range files {
		fs[filepath.Clean(f)] = true
	}
	return Resolver{Config: config, Env: env, Exists: fs.exists, GOOS: "windows"}
}

func TestConfigWinsOverPATH(t *testing.T) {
	r := fakeResolver(
		[]string{`C:\cfgdir\sh.exe`, `C:\onpath\sh.exe`},
		[]string{`PATH=C:\onpath`},
		map[string][]string{"sh": {`C:\cfgdir`}},
	)
	if got := r.Lookup("sh"); got != `C:\cfgdir\sh.exe` {
		t.Fatalf("Lookup(sh) = %q, want the config dir's sh.exe", got)
	}
}

func TestConfigFileEntryAndVarExpansion(t *testing.T) {
	r := fakeResolver(
		[]string{`D:\tools\mine\make.exe`, `E:\pf\Git\usr\bin\make.exe`},
		[]string{`PATH=C:\onpath`, `PFX=D:\tools\mine`, `ProgramFiles=E:\pf`},
		map[string][]string{"make": {`%PFX%\make.exe`}},
	)
	if got := r.Lookup("make"); got != `D:\tools\mine\make.exe` {
		t.Fatalf("Lookup(make) = %q, want the config file entry", got)
	}
	// An unexpandable entry is skipped, never treated as a literal path.
	r2 := fakeResolver(
		[]string{`E:\pf\Git\usr\bin\make.exe`},
		[]string{`PATH=C:\onpath`, `ProgramFiles=E:\pf`},
		map[string][]string{"make": {`%NOPE%\make.exe`, `%ProgramFiles%\Git\usr\bin`}},
	)
	if got := r2.Lookup("make"); got != `E:\pf\Git\usr\bin\make.exe` {
		t.Fatalf("Lookup(make) with bad first entry = %q", got)
	}
}

func TestPATHWinsOverBuiltins(t *testing.T) {
	r := fakeResolver(
		[]string{`C:\onpath\sh.exe`, `C:\Program Files\Git\usr\bin\sh.exe`},
		[]string{`PATH=C:\onpath`, `ProgramFiles=C:\Program Files`},
		nil,
	)
	if got := r.Lookup("sh"); got != `C:\onpath\sh.exe` {
		t.Fatalf("Lookup(sh) = %q, want the PATH hit", got)
	}
}

func TestBuiltinKnownLocations(t *testing.T) {
	env := []string{
		`PATH=C:\registry\only`,
		`ProgramFiles=C:\Program Files`,
		`ProgramFiles(x86)=C:\Program Files (x86)`,
		`LOCALAPPDATA=C:\Users\u\AppData\Local`,
		`SystemRoot=C:\Windows`,
	}
	cases := []struct {
		name       string
		tool, file string
	}{
		{"programfiles git sh", "sh", `C:\Program Files\Git\usr\bin\sh.exe`},
		{"programfiles x86 git make", "make", `C:\Program Files (x86)\Git\usr\bin\make.exe`},
		{"per-user git sh", "sh", `C:\Users\u\AppData\Local\Programs\Git\usr\bin\sh.exe`},
		{"shuttlecraft sh", "sh", `C:\tools\Shuttlecraft\usr\bin\sh.exe`},
		{"a-bin make", "make", `A:\bin\make.exe`},
		{"pwsh 7", "pwsh", `C:\Program Files\PowerShell\7\pwsh.exe`},
		{"pwsh windowsapps", "pwsh", `C:\Users\u\AppData\Local\Microsoft\WindowsApps\pwsh.exe`},
		{"powershell system", "powershell", `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`},
		{"cmd system", "cmd", `C:\Windows\System32\cmd.exe`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := fakeResolver([]string{tc.file}, env, nil)
			if got := r.Lookup(tc.tool); got != tc.file {
				t.Fatalf("Lookup(%s) = %q, want %q", tc.tool, got, tc.file)
			}
		})
	}
	// Per-user Git must beat Shuttlecraft when both exist (list order).
	both := fakeResolver([]string{
		`C:\tools\Shuttlecraft\usr\bin\sh.exe`,
		`C:\Users\u\AppData\Local\Programs\Git\usr\bin\sh.exe`,
	}, env, nil)
	if got := both.Lookup("sh"); got != `C:\Users\u\AppData\Local\Programs\Git\usr\bin\sh.exe` {
		t.Fatalf("order: Lookup(sh) = %q, want per-user Git first", got)
	}
	// A PATH with no ProgramFiles set cannot expand the Git builtin.
	noPF := fakeResolver([]string{`C:\Program Files\Git\usr\bin\sh.exe`},
		[]string{`PATH=C:\registry\only`}, nil)
	if got := noPF.Lookup("sh"); got != "" {
		t.Fatalf("Lookup(sh) without ProgramFiles = %q, want no hit", got)
	}
}

func TestGitRelativeBeatsBuiltins(t *testing.T) {
	// PATH has Git's cmd folder (git.exe) but no sh.exe; the sh next
	// to that Git (../usr/bin) must win over the ProgramFiles builtin,
	// matching the runner's withPOSIXShell candidates.
	r := fakeResolver(
		[]string{
			`C:\tools\Shuttlecraft\cmd\git.exe`,
			`C:\tools\Shuttlecraft\usr\bin\sh.exe`,
			`C:\Program Files\Git\usr\bin\sh.exe`,
		},
		[]string{`PATH=C:\tools\Shuttlecraft\cmd`, `ProgramFiles=C:\Program Files`},
		nil,
	)
	if got := r.Lookup("sh"); got != `C:\tools\Shuttlecraft\usr\bin\sh.exe` {
		t.Fatalf("Lookup(sh) = %q, want the git-relative Shuttlecraft sh", got)
	}
	// mingw64 shape: git.exe in <root>\mingw64\bin → <root>\usr\bin.
	r2 := fakeResolver(
		[]string{
			`C:\tools\Git\mingw64\bin\git.exe`,
			`C:\tools\Git\usr\bin\sh.exe`,
			`C:\Program Files\Git\usr\bin\sh.exe`,
		},
		[]string{`PATH=C:\tools\Git\mingw64\bin`, `ProgramFiles=C:\Program Files`},
		nil,
	)
	if got := r2.Lookup("sh"); got != `C:\tools\Git\usr\bin\sh.exe` {
		t.Fatalf("Lookup(sh) mingw64 = %q, want the git-relative sh", got)
	}
}

func TestNoHitReturnsEmpty(t *testing.T) {
	r := fakeResolver(nil, []string{`PATH=C:\nowhere`, `ProgramFiles=C:\Program Files`}, nil)
	if got := r.Lookup("sh"); got != "" {
		t.Fatalf("Lookup(sh) = %q, want empty (caller keeps old behaviour)", got)
	}
	if got := r.Lookup("nosuchtool"); got != "" {
		t.Fatalf("Lookup(nosuchtool) = %q, want empty", got)
	}
}

func TestNonWindowsBuiltinsEmpty(t *testing.T) {
	r := Resolver{GOOS: "linux", Env: []string{`PATH=/usr/bin`},
		Exists: func(string) bool { return false }}
	if dirs := r.BuiltinDirs("sh"); len(dirs) != 0 {
		t.Fatalf("linux BuiltinDirs(sh) = %v, want empty", dirs)
	}
}

func TestExpandVars(t *testing.T) {
	env := []string{`ProgramFiles=C:\Program Files`, `X=1`}
	got, ok := ExpandVars(`%programfiles%\Git`, env)
	if !ok || got != `C:\Program Files\Git` {
		t.Fatalf("ExpandVars = %q, %v (case-insensitive names)", got, ok)
	}
	if _, ok := ExpandVars(`%MISSING%\x`, env); ok {
		t.Fatal("missing variable expanded as ok")
	}
	got, ok = ExpandVars(`plain`, env)
	if !ok || got != "plain" {
		t.Fatalf("ExpandVars(plain) = %q, %v", got, ok)
	}
	// BuiltinDirs of sh expands %ProgramFiles(x86)% from the fake env.
	r := fakeResolver(nil, []string{`ProgramFiles(x86)=C:\Program Files (x86)`}, nil)
	dirs := r.BuiltinDirs("sh")
	var found bool
	for _, d := range dirs {
		found = found || strings.EqualFold(d, `C:\Program Files (x86)\Git\usr\bin`)
	}
	if !found {
		t.Fatalf("BuiltinDirs(sh) = %v, missing the (x86) expansion", dirs)
	}
	// Order is the documented search order.
	want := []string{
		`C:\Program Files\Git\usr\bin`,
		`C:\Program Files (x86)\Git\usr\bin`,
		`C:\Users\u\AppData\Local\Programs\Git\usr\bin`,
		`C:\tools\Shuttlecraft\usr\bin`,
		`A:\bin`,
	}
	env2 := []string{
		`ProgramFiles=C:\Program Files`, `ProgramFiles(x86)=C:\Program Files (x86)`,
		`LOCALAPPDATA=C:\Users\u\AppData\Local`,
	}
	gotDirs := fakeResolver(nil, env2, nil).BuiltinDirs("sh")
	if len(gotDirs) != len(want) {
		t.Fatalf("BuiltinDirs(sh) = %v, want %v", gotDirs, want)
	}
	for i := range want {
		if !strings.EqualFold(gotDirs[i], want[i]) {
			t.Fatalf("BuiltinDirs(sh)[%d] = %q, want %q (full: %v)", i, gotDirs[i], want[i], gotDirs)
		}
	}
}
