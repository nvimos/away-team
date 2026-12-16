package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TASK-342: make builds one away binary with the GUI-subsystem linker flag
// on Windows, installs that single binary, and no longer mentions the
// removed TASK-341 hidden launcher. Presence only, no layout.
func TestMakefileBuildsOneGUIBinary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	mk := string(data)
	for _, want := range []string{
		"-H=windowsgui",
		"gui_ldflags",
		"-o away$(GOEXE) ./cmd/away",
	} {
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile lacks %q (single GUI-subsystem away.exe build)", want)
		}
	}
	for _, bad := range []string{"away-tick-hidden", "cmd/away-tick-hidden", "LAUNCHER"} {
		if strings.Contains(mk, bad) {
			t.Errorf("Makefile still references removed launcher %q", bad)
		}
	}
}

// The built away.exe is gitignored; the removed launcher entries are gone.
func TestGitignoreDropsLauncher(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	gi := string(data)
	if !strings.Contains(gi, "*.exe") && !strings.Contains(gi, "/away.exe") {
		t.Error(".gitignore no longer ignores away.exe")
	}
	if strings.Contains(gi, "away-tick-hidden") {
		t.Error(".gitignore still references away-tick-hidden")
	}
}
