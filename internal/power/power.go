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
//
// TODO(sleep warnings, away-spec.md sections 7.1/7.2 and 12 item 7):
// the HIBERNATEIDLE/STANDBYIDLE/LIDACTION queries and the warn-only
// sleep/lid warnings at `away add`/`away status` are NOT implemented.
// A first cut (a powercfg-prose parser) was removed as dead, untested,
// and spec-noncompliant ("never parse localized powercfg prose"). The
// frozen job.PowerStatus.HibernateIdleSeconds stays 0 until this is
// wired properly via CallNtPowerInformation or registry GUID/value
// reads, with real tests.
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

// mapPowerStatus is the pure Win32 SYSTEM_POWER_STATUS -> job.PowerStatus
// mapping (extracted so the sentinel cases are table-testable on every
// platform; power_windows.go calls it with the raw bytes).
//
// Sentinels, per the Win32 docs and spec section 7.1:
//   - ACLineStatus 1 = online, 0 = offline, 255 = unknown. Unknown AC is
//     deliberately NOT treated as AC: the "no restriction" exemption is
//     for a confirmed AC/charging/unknown-percent reading, and erring
//     toward on-battery is the safe direction for both the start and
//     the stop rule.
//   - BatteryFlag 8 = charging, 255 = unknown. 255 must NOT be read as
//     a bitmask (255 & 0x08 != 0 would claim "confirmed charging" for
//     an unknown flag); unknown flag means not charging, and the
//     percent exemption below still applies.
//   - BatteryLifePercent 255 = unknown percent -> Unknown (the frozen
//     "no restriction" encoding).
func mapPowerStatus(acLineStatus, batteryFlag, batteryLifePercent byte) job.PowerStatus {
	ps := job.PowerStatus{
		OnAC:     acLineStatus == 1,
		Charging: batteryFlag != 255 && batteryFlag&0x08 != 0,
	}
	if batteryLifePercent <= 100 {
		ps.Percent = int(batteryLifePercent)
	} else {
		ps.Unknown = true // 255 = unknown: no restriction (spec section 7.1)
	}
	return ps
}

// Checker is the production job.PowerChecker for the host OS.
func Checker() job.PowerChecker {
	if runtime.GOOS == "windows" {
		return windowsChecker{}
	}
	return stubChecker{}
}

// CheckerMode names the implementation Checker() wires on this host,
// for the CLI's gate_mode log line. Reported by the platform file,
// never derived from GOOS/env at the call site.
func CheckerMode() string { return checkerMode() }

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
