//go:build !windows

package power

// windowsChecker is the stub checker on non-Windows hosts: power.Checker
// names windowsChecker for the real source on Windows (power_windows.go);
// here it aliases the D30 stub so the frozen seam builds portably.
type windowsChecker = stubChecker

// checkerMode names the non-Windows implementation for gate_mode logging.
func checkerMode() string { return "stub_unknown" }
