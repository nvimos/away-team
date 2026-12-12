package power

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"away/internal/job"
)

// TestStartAllowedDecisionTable pins the spec 7.1 / D5 start rule: a new
// run starts on AC, when charging, or with an unknown percent; on a
// known discharging battery it needs >= 35 percent (never the
// <31/30 misreading of the brief).
func TestStartAllowedDecisionTable(t *testing.T) {
	cases := []struct {
		name string
		ps   job.PowerStatus
		want bool
	}{
		{"battery 29 discharging", job.PowerStatus{Percent: 29}, false},
		{"battery 30 discharging", job.PowerStatus{Percent: 30}, false},
		{"battery 31 discharging", job.PowerStatus{Percent: 31}, false},
		{"battery 34 discharging", job.PowerStatus{Percent: 34}, false},
		{"battery 35 discharging", job.PowerStatus{Percent: 35}, true},
		{"battery 36 discharging", job.PowerStatus{Percent: 36}, true},
		{"battery 0 charging exempts percent", job.PowerStatus{Percent: 0, Charging: true}, true},
		{"battery 0 on AC exempts percent", job.PowerStatus{Percent: 0, OnAC: true}, true},
		{"unknown 255 exempts percent", job.PowerStatus{Unknown: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StartAllowed(tc.ps); got != tc.want {
				t.Fatalf("StartAllowed(%+v) = %v, want %v", tc.ps, got, tc.want)
			}
		})
	}
}

// TestStopReasonDecisionTable pins the stop rule: only a known,
// discharging battery below 30 percent stops a running job; charging,
// AC, unknown and checker errors never do.
func TestStopReasonDecisionTable(t *testing.T) {
	errBoom := errors.New("GetSystemPowerStatus failed")
	cases := []struct {
		name string
		ps   job.PowerStatus
		err  error
		want string
	}{
		{"battery 29 discharging", job.PowerStatus{Percent: 29}, nil, "battery"},
		{"battery 30 discharging (not below 30)", job.PowerStatus{Percent: 30}, nil, ""},
		{"battery 31 discharging", job.PowerStatus{Percent: 31}, nil, ""},
		{"battery 34 discharging", job.PowerStatus{Percent: 34}, nil, ""},
		{"battery 35 discharging", job.PowerStatus{Percent: 35}, nil, ""},
		{"battery 36 discharging", job.PowerStatus{Percent: 36}, nil, ""},
		{"battery 0 charging", job.PowerStatus{Percent: 0, Charging: true}, nil, ""},
		{"battery 0 on AC", job.PowerStatus{Percent: 0, OnAC: true}, nil, ""},
		{"unknown 255", job.PowerStatus{Unknown: true}, nil, ""},
		{"checker error", job.PowerStatus{}, errBoom, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StopReason(tc.ps, tc.err); got != tc.want {
				t.Fatalf("StopReason(%+v, %v) = %q, want %q", tc.ps, tc.err, got, tc.want)
			}
		})
	}
}

// TestMapPowerStatusSentinels pins the raw Win32 byte mapping: flag 255
// (unknown) is NOT charging even though 255 & 0x08 != 0; unknown AC
// line (255) is NOT on AC; percent 255 maps to the Unknown/no-
// restriction encoding. A valid percent with an unknown flag keeps the
// percent rules active (the F1 bug scenario: 29% must start-block and
// stop-fire, not be exempted as "charging").
func TestMapPowerStatusSentinels(t *testing.T) {
	cases := []struct {
		name                              string
		acLine, flag, percent             byte
		wantOnAC, wantCharging, wantKnown bool
		wantPercent                       int
	}{
		{"online, charging, 50", 1, 8, 50, true, true, true, 50},
		{"offline, discharging, 50", 0, 1, 50, false, false, true, 50},
		{"offline, flag 255 unknown, 29 (F1)", 0, 255, 29, false, false, true, 29},
		{"offline, flag 255 unknown, 100", 0, 255, 100, false, false, true, 100},
		{"online, flag 255 unknown, 29", 1, 255, 29, true, false, true, 29},
		{"offline, percent 255 unknown", 0, 1, 255, false, false, false, 0},
		{"offline, percent 255, flag 255", 0, 255, 255, false, false, false, 0},
		{"ac line 255 unknown", 255, 1, 50, false, false, true, 50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := mapPowerStatus(tc.acLine, tc.flag, tc.percent)
			if ps.OnAC != tc.wantOnAC || ps.Charging != tc.wantCharging || ps.Unknown != !tc.wantKnown || ps.Percent != tc.wantPercent {
				t.Fatalf("mapPowerStatus(%d, %d, %d) = %+v, want onAC=%v charging=%v known=%v percent=%d",
					tc.acLine, tc.flag, tc.percent, ps, tc.wantOnAC, tc.wantCharging, tc.wantKnown, tc.wantPercent)
			}
			// The policy outcome for the F1 scenario: unknown flag with
			// a valid 29% reading must still block a start and fire a
			// stop — never exempt as "charging".
			if tc.acLine == 0 && tc.flag == 255 && tc.percent == 29 {
				if StartAllowed(ps) {
					t.Fatal("flag 255 with 29% must NOT allow a start (unknown flag is not charging)")
				}
				if StopReason(ps, nil) != "battery" {
					t.Fatal("flag 255 with 29% must stop a running job (unknown flag is not charging)")
				}
			}
		})
	}
}

// TestDescribeTable covers the status rendering for each reading shape.
func TestDescribeTable(t *testing.T) {
	cases := []struct {
		ps   job.PowerStatus
		err  error
		want string
	}{
		{job.PowerStatus{OnAC: true}, nil, "power: AC"},
		{job.PowerStatus{Percent: 42}, nil, "power: battery 42%"},
		{job.PowerStatus{Percent: 42, Charging: true}, nil, "power: battery 42% (charging)"},
		{job.PowerStatus{Unknown: true}, nil, "power: unknown (no restriction)"},
		{job.PowerStatus{}, errors.New("unavailable"), "power: unavailable (unavailable)"},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if got := Describe(tc.ps, tc.err); got != tc.want {
				t.Fatalf("Describe(%+v, %v) = %q, want %q", tc.ps, tc.err, got, tc.want)
			}
		})
	}
}

// TestWarnUnknownOnceIsOnce pins the once-per-session rule: the warning
// fires exactly once no matter how many unknown readings follow, and
// checker errors are not unknown readings.
func TestWarnUnknownOnceIsOnce(t *testing.T) {
	// Run in a subprocess-independent way is impossible with a package
	// sync.Once; instead assert the contract on a fresh helper path by
	// counting through the exported entrypoint only when this is the
	// first use in the test binary. To stay deterministic regardless of
	// test order, exercise the once semantics via an internal re-set of
	// the guard (same package).
	t.Cleanup(func() { unknownWarnOnce = *new(sync.Once) })

	calls := 0
	warn := func(msg string) {
		calls++
		if msg == "" {
			t.Fatal("empty warning")
		}
	}
	WarnUnknownOnce(warn)
	WarnUnknownOnce(warn)
	WarnUnknownOnce(warn)
	if calls != 1 {
		t.Fatalf("warning fired %d times, want exactly once per session", calls)
	}

	// A nil warn callback must not panic and must consume the once.
	unknownWarnOnce = *new(sync.Once)
	WarnUnknownOnce(nil)
	WarnUnknownOnce(warn)
	if calls != 1 {
		t.Fatalf("nil callback did not consume the once: %d calls", calls)
	}
}

// TestStubCheckerReportsUnknown pins the non-Windows stub shape (D30):
// Unknown, no error — "no restriction" per the frozen contract.
func TestStubCheckerReportsUnknown(t *testing.T) {
	ps, err := stubChecker{}.Status()
	if err != nil || !ps.Unknown {
		t.Fatalf("stub Status = %+v, %v; want unknown, nil error", ps, err)
	}
}
