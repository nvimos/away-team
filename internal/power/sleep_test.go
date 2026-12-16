package power

import "testing"

func TestSleepEnabledDecisionTable(t *testing.T) {
	cases := []struct {
		name       string
		status     SleepStatus
		wantAC     bool
		wantDC     bool
		wantEnable bool
	}{
		{"unknown", SleepStatus{}, false, false, false},
		{"never on both", SleepStatus{Known: true}, false, false, false},
		{"AC standby", SleepStatus{Known: true, ACStandbySeconds: 900}, true, false, true},
		{"DC standby", SleepStatus{Known: true, DCStandbySeconds: 600}, false, true, true},
		{"AC lid sleep", SleepStatus{Known: true, ACLidAction: 1}, true, false, true},
		{"DC lid hibernate", SleepStatus{Known: true, DCLidAction: 2}, false, true, true},
		{"lid do nothing", SleepStatus{Known: true, ACLidAction: 0, DCLidAction: 0}, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.status.ACEnabled(); got != tc.wantAC {
				t.Errorf("ACEnabled = %v, want %v", got, tc.wantAC)
			}
			if got := tc.status.DCEnabled(); got != tc.wantDC {
				t.Errorf("DCEnabled = %v, want %v", got, tc.wantDC)
			}
			if got := tc.status.SleepEnabled(); got != tc.wantEnable {
				t.Errorf("SleepEnabled = %v, want %v", got, tc.wantEnable)
			}
		})
	}
}
