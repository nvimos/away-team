//go:build slow

package sched

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGeneratedScriptsParseWithVerifiedNames parses the generated
// register script with the real PowerShell parser API and enumerates
// New-ScheduledTaskSettingsSet parameters, asserting every verified
// PS 5.1 name (D34) exists. Read-only: nothing is registered. Skips
// when powershell is not on PATH.
func TestGeneratedScriptsParseWithVerifiedNames(t *testing.T) {
	ps, err := exec.LookPath("powershell")
	if err != nil {
		t.Skip("powershell not on PATH")
	}
	reg := buildRegisterScript("away-tick", `\nvimos-away-team\alice\`, `C:\tools\away.exe`, true, 15, "away-tick-alice", "away-tick")
	if strings.Contains(reg, "-Hidden") {
		t.Errorf("register script must not use -Hidden (TASK-374):\n%s", reg)
	}
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "register.ps1")
	if err := os.WriteFile(scriptPath, []byte(reg), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Parser-API parse only (no execution of the register script).
	harness := "$tok=$null; $errs=$null; " +
		"[void][System.Management.Automation.Language.Parser]::ParseInput(" +
		"[IO.File]::ReadAllText(" + quotePS(scriptPath) + "), [ref]$tok, [ref]$errs); " +
		"if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Output $_.Message }; exit 1 }"
	out, err := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", harness).CombinedOutput()
	if err != nil {
		t.Fatalf("PowerShell parser rejects generated register script: %v\n%s\nscript:\n%s", err, out, reg)
	}
	// Parameter existence (read-only enumeration).
	out, err = exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command",
		"(Get-Command New-ScheduledTaskSettingsSet).Parameters.Keys").CombinedOutput()
	if err != nil {
		t.Fatalf("enumerate New-ScheduledTaskSettingsSet parameters: %v\n%s", err, out)
	}
	params := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		params[strings.TrimSpace(line)] = true
	}
	for _, want := range []string{"AllowStartIfOnBatteries", "DontStopIfGoingOnBatteries", "MultipleInstances", "StartWhenAvailable", "ExecutionTimeLimit", "WakeToRun"} {
		if !params[want] {
			t.Errorf("verified parameter %q not present on this PowerShell (have %v)", want, params)
		}
	}
}
