//go:build !windows

package power

// HoldStayAwake is a no-op on non-Windows hosts: the stay-awake contract
// (away-spec.md section 7.4, D6) is Windows-only under the D30 portability
// rule, like the power checker.
func HoldStayAwake() error { return nil }

// ReleaseStayAwake is the matching no-op on non-Windows hosts.
func ReleaseStayAwake() error { return nil }
