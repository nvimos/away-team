//go:build windows

package power

import (
	"context"
	"os/exec"
)

// querySleep runs the three powercfg queries through PowerShell with an
// explicit timeout (pure-PowerShell, per the brief). The combined
// output is parsed only by the documented GUID-anchored regexes in
// sleep.go; powercfg never fails the caller's flow (warn-only).
func querySleep(ctx context.Context) (SleepSettings, error) {
	cctx, cancel := commandContext(ctx)
	defer cancel()
	cmd := exec.CommandContext(cctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		"powercfg /query SCHEME_CURRENT SUB_SLEEP STANDBYIDLE; "+
			"powercfg /query SCHEME_CURRENT SUB_SLEEP HIBERNATEIDLE; "+
			"powercfg /query SCHEME_CURRENT SUB_BUTTONS LIDACTION")
	out, err := cmd.Output()
	if err != nil {
		return SleepSettings{}, err
	}
	return ParseSleepQuery(string(out))
}
