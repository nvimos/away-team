// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)
//
// Package sleep is W0 spike code for D8: hold the system awake for one run with
// SetThreadExecutionState(ES_CONTINUOUS|ES_SYSTEM_REQUIRED), and deliberately
// not ES_DISPLAY_REQUIRED. It is built here, not run: the live check is
// owner-gated (see internal/spike/CHECKLISTS.md).
//
// Thread affinity matters. Execution state is per-thread and is dropped when
// the calling thread exits, so the holder must run on a thread that lives for
// the whole run (runtime.LockOSThread in cmd/hold). W4/W2 must not call Hold
// from a short-lived goroutine.
package sleep

import (
	"fmt"
	"syscall"
)

const (
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002 // intentionally never used by Hold (D8)
	esContinuous      = 0x80000000
)

var procSetThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// Hold requests ES_CONTINUOUS|ES_SYSTEM_REQUIRED on the calling OS thread.
// It does not request the display, matching D8: the screen may turn off, the
// machine must not sleep. Call Release on the same thread when the run ends.
func Hold() error {
	return set(esContinuous | esSystemRequired)
}

// Release clears the continuous request, returning the thread to normal power
// behaviour. It must be called on the same thread that called Hold.
func Release() error {
	return set(esContinuous)
}

// State is exposed for the live checklist: it prints the previous execution
// state so the owner can see a request was actually made.
func State() (uint32, error) {
	r, _, err := procSetThreadExecutionState.Call(uintptr(esContinuous))
	if r == 0 {
		return 0, fmt.Errorf("SetThreadExecutionState(ES_CONTINUOUS): %w", callError(err))
	}
	return uint32(r), nil
}

func set(flags uint32) error {
	r, _, err := procSetThreadExecutionState.Call(uintptr(flags))
	if r == 0 {
		return fmt.Errorf("SetThreadExecutionState(0x%x): %w", flags, callError(err))
	}
	return nil
}

func callError(err error) error {
	if err == nil {
		return syscall.GetLastError()
	}
	return err
}
