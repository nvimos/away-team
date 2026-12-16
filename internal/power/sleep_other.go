//go:build !windows

package power

// SleepStatus mirrors the Windows sleep/lid snapshot for portable callers.
type SleepStatus struct {
	ACStandbySeconds int
	DCStandbySeconds int
	ACLidAction      int
	DCLidAction      int
	Known            bool
}

// SleepEnabled reports whether sleep is configured on AC or DC.
func (s SleepStatus) SleepEnabled() bool { return false }

// ACEnabled reports whether sleep is enabled on AC.
func (s SleepStatus) ACEnabled() bool { return false }

// DCEnabled reports whether sleep is enabled on DC.
func (s SleepStatus) DCEnabled() bool { return false }

// Sleep is unavailable off Windows (D30 portability).
func Sleep() (SleepStatus, error) { return SleepStatus{}, ErrUnavailable }
