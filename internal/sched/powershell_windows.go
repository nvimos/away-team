//go:build windows

package sched

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
)

// realPowerShell runs scripts through Windows PowerShell 5.1, which ships
// with Windows 11 and hosts the ScheduledTasks module. Non-profile and
// non-interactive; the caller's context provides the timeout.
type realPowerShell struct{}

func (realPowerShell) Output(ctx context.Context, script string) (string, error) {
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	var out bytes.Buffer
	cmd.Stdout = &out
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("powershell: %v (stderr: %s)", err, errOut.String())
	}
	return out.String(), nil
}
