//go:build windows

package idle

import (
	"syscall"
	"time"
	"unsafe"

	"away/internal/job"
)

// Source returns the production job.IdleSource on Windows:
// GetLastInputInfo only. No hook is installed here; StartHook installs
// the low-level hooks for the duration of one UI run.
func Source() job.IdleSource { return windowsSource{} }

// sourceMode names the Windows implementation for gate_mode logging.
func sourceMode() string { return "last_input_info" }

// windowsSource reports the time of the last real (physical or
// injected — see the package comment) input event via GetLastInputInfo.
type windowsSource struct{}

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	getLastInputInfo = user32.NewProc("GetLastInputInfo")

	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	getTickCount = kernel32.NewProc("GetTickCount64")
)

// lastinputinfo mirrors the Win32 LASTINPUTINFO structure (cbSize must
// be set before the call).
type lastinputinfo struct {
	cbSize uint32
	dwTime uint32 // tick count (ms since boot) of the last input event
}

// LastRealInput implements job.IdleSource: now minus (uptime - last
// input tick). A zero time on failure means "unknown" per the frozen
// contract, which the tick start gate reads as fail-closed ("not
// idle").
func (windowsSource) LastRealInput() time.Time {
	var li lastinputinfo
	li.cbSize = uint32(unsafe.Sizeof(li))
	r, _, _ := getLastInputInfo.Call(uintptr(unsafe.Pointer(&li)))
	if r == 0 {
		return time.Time{} // unknown: fail closed (frozen contract)
	}
	up, _, _ := getTickCount.Call()
	if up == 0 {
		return time.Time{} // unknown uptime: fail closed
	}
	// The input tick is a 32-bit ms-since-boot counter; uint32
	// subtraction against the truncated 64-bit uptime is exact for
	// sessions shorter than 49.7 days and wraps consistently beyond.
	// dwTime == 0 (no input event recorded since boot) deliberately
	// maps to "idle since boot", NOT to the zero/unknown sentinel:
	// boot is a truthful last-input time for a never-touched session,
	// and reporting unknown there would fail a run start on an
	// untouched machine (fail closed) — the opposite of the intended
	// gate. The zero sentinel is reserved for call FAILURES below.
	idleMs := uint32(up) - li.dwTime
	return time.Now().Add(-time.Duration(idleMs) * time.Millisecond)
}
