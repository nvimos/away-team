//go:build !windows

package cli

// EnsureStdio is a no-op off Windows (D30): non-Windows builds are ordinary
// console binaries and need no console attach.
func EnsureStdio(argv []string) {}

// ConsoleInterrupt returns a nil channel off Windows: the normal Go signal
// handling delivers os.Interrupt.
func ConsoleInterrupt() <-chan struct{} { return nil }
