// Package power implements the frozen job.PowerChecker seam
// (away-spec.md section 7, decision D30): on Windows the real source is
// GetSystemPowerStatus (kernel32, via syscall — no new dependencies);
// on other systems a stub reports unknown, which the tick gates treat as
// "no restriction" (D30 portability).
//
// Battery policy (away-spec.md section 7.1, decision D5): on battery, a
// NEW run starts only when discharging with battery >= 35 percent; a
// RUNNING job is stopped when the battery drops below 30 percent with
// two consecutive low readings 10 s apart (the reading cadence lives in
// internal/tick/stop.go). Charging and unknown/255 readings are exempt
// from both percent rules; an unknown percent warns once per session
// (WarnUnknownOnce).
package power

import (
	"errors"
	"fmt"
	"runtime"
	"sync"

	"away/internal/job"
)

// Battery thresholds (away-spec.md section 7.1, D5): start a new run on
// battery only at >= BatteryStartPercent; stop a running job when the
// battery drops below BatteryStopPercent (confirmed by two consecutive
// low readings). Charging and unknown readings bypass both.
const (
	BatteryStartPercent = 35
	BatteryStopPercent  = 30
)

// ErrUnavailable is returned by Status when the platform cannot report
// power state. The tick gate fails closed on checker errors (D35b), so
// this error stops the cycle rather than allowing an ungated run.
var ErrUnavailable = errors.New("power: power status unavailable on this platform")

// Checker is the production job.PowerChecker for the host OS.
func Checker() job.PowerChecker {
	if runtime.GOOS == "windows" {
		return windowsChecker{}
	}
	return stubChecker{}
}

// stubChecker is the non-Windows checker (D30): it reports Unknown,
// which every consumer treats as "no restriction". Power policy stays
// Windows-only until a platform adapter for another OS exists.
type stubChecker struct{}

// Status implements job.PowerChecker with the unknown/no-restriction shape.
func (stubChecker) Status() (job.PowerStatus, error) {
	return job.PowerStatus{Unknown: true}, nil
}

// StartAllowed reports whether a NEW run may start given one power
// reading: no restriction on AC, when charging, or when the percent is
// unknown; otherwise the battery must be at least BatteryStartPercent.
func StartAllowed(ps job.PowerStatus) bool {
	return ps.OnAC || ps.Charging || ps.Unknown || ps.Percent >= BatteryStartPercent
}

// StopReason reports why a RUNNING job should stop for power, or ""
// when it may continue: the battery dropped below BatteryStopPercent
// while discharging. On AC, charging, or an unknown percent it always
// returns "". A checker error is NOT a stop signal: the tick's start
// gate fails closed on errors, but an error during a run must not kill
// a job that may be perfectly fine (kill decisions need a confirmed
// low reading, never an absence of data).
func StopReason(ps job.PowerStatus, err error) string {
	if err != nil || ps.OnAC || ps.Charging || ps.Unknown {
		return ""
	}
	if ps.Percent < BatteryStopPercent {
		return "battery"
	}
	return ""
}

// unknownWarnOnce guards the once-per-session unknown-percent warning
// (spec section 7.1): an unknown battery percent (255) is exempt from
// the percent rules, but away must say so once, not on every tick.
var unknownWarnOnce sync.Once

// WarnUnknownOnce calls warn with the unknown-percent notice the first
// time it is invoked in the process (session), and never again. Call it
// from the power gate when a successful reading reports Unknown. warn
// runs synchronously inside the once, before the first call returns.
func WarnUnknownOnce(warn func(msg string)) {
	unknownWarnOnce.Do(func() {
		if warn != nil {
			warn("battery percent unknown (255/unknown reading): percent rules exempt this session (spec section 7.1)")
		}
	})
}

// LowReading reports whether ps is a confirmed low battery reading for
// the tick monitor's two-consecutive-readings rule: discharging, known
// percent, below BatteryStopPercent.
func LowReading(ps job.PowerStatus, err error) bool {
	return StopReason(ps, err) == "battery"
}

// Describe renders ps for status output: "AC power", "battery NN%"
// (charging noted), or "power: unknown".
func Describe(ps job.PowerStatus, err error) string {
	if err != nil {
		return fmt.Sprintf("power: unavailable (%v)", err)
	}
	switch {
	case ps.Unknown:
		return "power: unknown (no restriction)"
	case ps.OnAC:
		return "power: AC"
	case ps.Charging:
		return fmt.Sprintf("power: battery %d%% (charging)", ps.Percent)
	default:
		return fmt.Sprintf("power: battery %d%%", ps.Percent)
	}
}
