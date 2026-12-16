//go:build windows

package power

import (
	"fmt"
	"syscall"
)

// SetThreadExecutionState flags (winbase.h, away-spec.md section 7.4,
// D6): the system must stay awake, the display is never requested.
const (
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
	esContinuous      = 0x80000000
)

var procSetThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// setThreadExecutionState is the Win32 call seam: production calls
// SetThreadExecutionState; tests replace it so the default suite never
// makes a real power call (TASK-377 AC #3).
var setThreadExecutionState = func(flags uint32) (uint32, error) {
	r, _, err := procSetThreadExecutionState.Call(uintptr(flags))
	if r == 0 {
		if err == nil {
			err = syscall.GetLastError()
		}
		return 0, fmt.Errorf("SetThreadExecutionState(0x%x): %w", flags, err)
	}
	return uint32(r), nil
}

// HoldStayAwake requests ES_CONTINUOUS|ES_SYSTEM_REQUIRED on the calling OS
// thread (away-spec.md section 7.4, D6): the machine must not sleep, while
// the display may still turn off (ES_DISPLAY_REQUIRED is never set). The
// state is per-thread, so the caller must hold from a thread that lives for
// the whole run and release on that same thread.
func HoldStayAwake() error {
	_, err := setThreadExecutionState(esContinuous | esSystemRequired)
	return err
}

// ReleaseStayAwake clears the continuous request on the calling OS thread,
// returning it to normal power behaviour. It must run on the thread that
// called HoldStayAwake.
func ReleaseStayAwake() error {
	_, err := setThreadExecutionState(esContinuous)
	return err
}
