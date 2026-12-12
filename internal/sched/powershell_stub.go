//go:build !windows

package sched

import (
	"context"
)

// realPowerShell is the D30 stub: away's scheduler integration targets the
// Windows PowerShell ScheduledTasks module, which does not exist off
// Windows. Every Enable/Disable/Status call fails with ErrNotWindows.
type realPowerShell struct{}

func (realPowerShell) Output(ctx context.Context, script string) (string, error) {
	return "", ErrNotWindows
}
