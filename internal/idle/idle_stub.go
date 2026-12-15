//go:build !windows

package idle

import (
	"time"

	"away/internal/job"
)

// Source returns the production job.IdleSource on non-Windows hosts.
func Source() job.IdleSource { return stubSource{} }

// StartHook is a no-op off Windows (no hooks exist).
func StartHook() (job.IdleSource, func()) { return stubSource{}, func() {} }

// sourceMode names the non-Windows implementation for gate_mode logging.
func sourceMode() string { return "stub_always_idle" }

// stubSource is the non-Windows IdleSource (D30): it always reports a
// far-past input time, which the tick gates read as "idle". There is no
// portable last-input API; on non-Windows hosts away effectively runs
// ungated by input, which is acceptable for the D30 portability scope
// (Windows is the primary target).
type stubSource struct{}

// LastRealInput implements job.IdleSource with the epoch sentinel
// (always idle).
func (stubSource) LastRealInput() time.Time { return time.Unix(0, 0).UTC() }
