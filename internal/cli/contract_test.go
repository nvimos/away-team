//go:build slow

package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestContractPrintsTemplateBytes pins the three labelled template
// parts byte for byte (openspec away-agent-tasks lane R1: "tests pin
// the template bytes").
func TestContractPrintsTemplateBytes(t *testing.T) {
	var out, errw bytes.Buffer
	if code := runContract(&out, &errw, nil); code != ExitOK {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitOK, errw.String())
	}
	if errw.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", errw.String())
	}
	got := out.String()
	for _, part := range []struct{ label, body string }{
		{"Makefile:", contractMakefile},
		{"away-prompt.md:", contractPrompt},
		{"away-tasks.md:", contractTasks},
	} {
		want := part.label + "\n" + part.body
		if !strings.Contains(got, want) {
			t.Fatalf("output lacks the pinned %s part:\n%q\nwant:\n%q", part.label, got, want)
		}
	}
	if strings.Count(got, "Makefile:\n")+strings.Count(got, "away-prompt.md:\n")+strings.Count(got, "away-tasks.md:\n") != 3 {
		t.Fatalf("output does not have exactly three labelled parts:\n%s", got)
	}
}

// TestContractTemplatePins: the `|| true` tolerance and the guard
// comments are part of the contract (the agent's exit code never fails
// the session; both targets must exist before away add away-resume
// succeeds; away-prompt.md is required; checkbox counting is column 0).
func TestContractTemplatePins(t *testing.T) {
	for _, want := range []string{
		"(cmd_$(agent)) || true",
		"required by away",
		"away-prompt.md",
		"required",
		"agent ?= claude",
		"model ?= default",
		"effort ?= default",
		"max-runtime ?= 45m",
		"$(model)",
		"$(max-runtime)",
		"$(effort)",
		"$(error agent '$(agent)' has no cmd_$(agent)",
		"^- \\[ \\]",
	} {
		if !strings.Contains(contractMakefile+contractPrompt+contractTasks, want) {
			t.Fatalf("template lacks %q", want)
		}
	}
}

// TestContractWritesNoFiles: the command prints only; nothing appears
// in the working directory.
func TestContractWritesNoFiles(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	var out, errw bytes.Buffer
	if code := runContract(&out, &errw, nil); code != ExitOK {
		t.Fatalf("exit = %d, want %d", code, ExitOK)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("command wrote files: %v", entries)
	}
}

// TestContractArgIsUsageError: any argument is a usage error (exit 2).
func TestContractArgIsUsageError(t *testing.T) {
	var out, errw bytes.Buffer
	if code := runContract(&out, &errw, []string{"--verbose"}); code != ExitUsage {
		t.Fatalf("exit = %d, want %d (stderr: %s)", code, ExitUsage, errw.String())
	}
	if !strings.Contains(errw.String(), "usage: away contract") {
		t.Fatalf("stderr = %q, want a usage line", errw.String())
	}
}

// TestContractRouting pins the subcommand routing: `away contract`
// (and its unique prefixes) reach runContract through Main.
func TestContractRouting(t *testing.T) {
	for _, args := range [][]string{{"contract"}, {"contr"}, {"CONTRACT"}} {
		var out, errw bytes.Buffer
		code := Main(Config{Args: args, Stdout: &out, Stderr: &errw})
		if code != ExitOK {
			t.Fatalf("Main(%v) exit = %d, want %d (stderr: %s)", args, code, ExitOK, errw.String())
		}
		if !strings.Contains(out.String(), "Makefile:") {
			t.Fatalf("Main(%v) output lacks the Makefile part", args)
		}
	}
}

// TestContractAwayRemainingCountsCRLF (spec review P5): the template's
// away-remaining target counts `^- \[ \]` boxes correctly in a CRLF
// away-tasks.md (Windows core.autocrlf=true is the normal case) and
// skips indented boxes. Real make + sh, skipped without make on PATH.
func TestContractAwayRemainingCountsCRLF(t *testing.T) {
	makeExe, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make on PATH: %v", err)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh on PATH: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(contractMakefile), 0o644); err != nil {
		t.Fatal(err)
	}
	tasks := strings.Join([]string{
		"- [ ] first",
		"- [ ] second",
		"  - [ ] indented, not counted",
		"- [x] done, not counted",
		"",
	}, "\r\n")
	if err := os.WriteFile(filepath.Join(dir, "away-tasks.md"), []byte(tasks), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(makeExe, "-s", "-C", dir, "away-remaining").CombinedOutput()
	if err != nil {
		t.Fatalf("make away-remaining: %v\n%s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "remaining work = yes [count=2]"; got != want {
		t.Fatalf("CRLF count = %q, want %q", got, want)
	}
}

// TestContractUnknownAgentFailsLoud (spec review): a typo'd agent=
// makes make fail at parse time with the agent named, instead of
// silently running nothing.
func TestContractUnknownAgentFailsLoud(t *testing.T) {
	makeExe, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make on PATH: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(contractMakefile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "away-prompt.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(makeExe, "-C", dir, "agent=cloobe", "away-remaining").CombinedOutput()
	if err == nil {
		t.Fatalf("make with agent=cloobe succeeded, want a loud parse error\n%s", out)
	}
	if !strings.Contains(string(out), "no cmd_cloobe") {
		t.Fatalf("error output %q does not name the agent", out)
	}
}

// TestContractHelpMentioned: the general help and `away contract
// --help` mention the command.
func TestContractHelpMentioned(t *testing.T) {
	var out bytes.Buffer
	Main(Config{Args: []string{"-hh"}, Stdout: &out, Stderr: &out})
	if !strings.Contains(out.String(), "away contract") {
		t.Fatalf("help text lacks \"away contract\":\n%s", out.String())
	}
	out.Reset()
	Main(Config{Args: []string{"contract", "--help"}, Stdout: &out, Stderr: &out})
	if !strings.Contains(out.String(), "three labelled parts") {
		t.Fatalf("contract --help = %q, want the detailed help", out.String())
	}
}
