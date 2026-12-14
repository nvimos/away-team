//go:build !windows

package main

import "errors"

// runHidden is the non-Windows stub (D30): the hidden launcher serves
// the Windows scheduled task, so there is nothing to launch elsewhere.
func runHidden(argv []string) (int, error) {
	return 0, errors.New("away-tick-hidden: Windows only")
}
