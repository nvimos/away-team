//go:build windows

package power

import (
	"syscall"
	"unsafe"

	"away/internal/job"
)

// windowsChecker reads GetSystemPowerStatus from kernel32 directly via
// syscall (no golang.org/x/sys dependency; go.mod stays dependency-free).
type windowsChecker struct{}

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	getSystemPowerStat = kernel32.NewProc("GetSystemPowerStatus")
)

// systemPowerStatus mirrors the Win32 SYSTEM_POWER_STATUS structure
// (https://learn.microsoft.com/en-us/windows/win32/api/winbase/ns-winbase-system_power_status).
type systemPowerStatus struct {
	ACLineStatus        byte // 0 offline, 1 online, 255 unknown
	BatteryFlag         byte // 1 high .. 4 low/critical, 8 charging, 128 no battery, 255 unknown
	BatteryLifePercent  byte // 0-100, 255 unknown
	Reserved1           byte
	BatteryLifeTime     uint32 // seconds, -1 unknown
	BatteryFullLifeTime uint32
}

// batteryCharging reports the win32 charging flag (BATTERY_FLAG_CHARGING = 8).
func (s systemPowerStatus) batteryCharging() bool { return s.BatteryFlag&0x08 != 0 }

// Status implements job.PowerChecker via GetSystemPowerStatus. A
// percent of 255 (or a failed call) maps to job.PowerStatus.Unknown,
// the frozen "no restriction" encoding.
func (windowsChecker) Status() (job.PowerStatus, error) {
	var s systemPowerStatus
	r, _, err := getSystemPowerStat.Call(uintptr(unsafe.Pointer(&s)))
	if r == 0 {
		return job.PowerStatus{Unknown: true}, &unavailableError{cause: err}
	}
	ps := job.PowerStatus{
		OnAC:     s.ACLineStatus == 1,
		Charging: s.batteryCharging(),
	}
	if s.BatteryLifePercent <= 100 {
		ps.Percent = int(s.BatteryLifePercent)
	} else {
		ps.Unknown = true // 255 = unknown: no restriction (spec section 7.1)
	}
	return ps, nil
}

// unavailableError wraps the syscall error for the fail-closed gate log.
type unavailableError struct{ cause error }

func (e *unavailableError) Error() string {
	return "power: GetSystemPowerStatus failed: " + e.cause.Error()
}
func (e *unavailableError) Unwrap() error { return e.cause }
