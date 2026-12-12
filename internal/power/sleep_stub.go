//go:build !windows

package power

import "context"

// querySleep is the non-Windows stub (D30): no powercfg on other
// systems, so no sleep/lid warnings are produced. Sleep policy is a
// Windows concern until another platform adapter exists.
func querySleep(ctx context.Context) (SleepSettings, error) {
	return SleepSettings{}, ErrUnavailable
}
