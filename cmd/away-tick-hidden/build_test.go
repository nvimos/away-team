package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The launcher only reaches a machine through make (TASK-341): make
// build produces it beside away as a GUI-subsystem binary, make install
// copies both, make clean removes it. internal/sched refuses `away
// enable` when the file is missing, so this wiring is the contract that
// check depends on. Presence only, no layout.
func TestMakefileWiresHiddenLauncher(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	mk := string(data)
	for _, want := range []string{
		"./cmd/away-tick-hidden",         // built from this package
		"-H=windowsgui",                  // GUI subsystem: no console of its own
		"away-tick-hidden$(GOEXE)",       // built and installed beside away$(GOEXE)
		`"$(BIN_DIR)/$(LAUNCHER)"`,       // install copies it next to away
		"rm -f away$(GOEXE) $(LAUNCHER)", // clean removes it too
	} {
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile lacks %q (hidden launcher build/install wiring)", want)
		}
	}
}
