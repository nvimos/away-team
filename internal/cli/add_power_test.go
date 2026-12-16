package cli

import (
	"errors"
	"strings"
	"testing"

	"away/internal/job"
	"away/internal/power"
)

type fakeAddPower struct {
	ps  job.PowerStatus
	err error
}

func (f fakeAddPower) Status() (job.PowerStatus, error) { return f.ps, f.err }

// TestAddPowerAndSleepWarnings pins TASK-381: add warns on stderr for a
// battery power source and for sleep enabled on AC or DC, with the fake
// power/sleep seams, and never rejects the add.
func TestAddPowerAndSleepWarnings(t *testing.T) {
	cases := []struct {
		name     string
		ps       job.PowerStatus
		psErr    error
		sleep    power.SleepStatus
		sleepErr error
		want     []string
		notWant  []string
	}{
		{
			name:    "on AC with sleep off",
			ps:      job.PowerStatus{OnAC: true},
			sleep:   power.SleepStatus{Known: true},
			notWant: []string{"battery", "sleep"},
		},
		{
			name:    "battery warns",
			ps:      job.PowerStatus{OnAC: false, Percent: 80},
			sleep:   power.SleepStatus{Known: true},
			want:    []string{"warning:", "battery", "35%"},
			notWant: []string{"sleep"},
		},
		{
			name:    "AC standby sleep warns",
			ps:      job.PowerStatus{OnAC: true},
			sleep:   power.SleepStatus{Known: true, ACStandbySeconds: 900},
			want:    []string{"warning:", "sleep", "AC standby 900s"},
			notWant: []string{"battery"},
		},
		{
			name:    "DC standby sleep warns",
			ps:      job.PowerStatus{OnAC: true},
			sleep:   power.SleepStatus{Known: true, DCStandbySeconds: 600},
			want:    []string{"warning:", "sleep", "DC standby 600s"},
			notWant: []string{"battery"},
		},
		{
			name:     "query errors stay silent",
			psErr:    errors.New("power unavailable"),
			sleepErr: errors.New("sleep unavailable"),
			notWant:  []string{"warning:"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := admitFixture(t)
			writeMakefile(t)
			useStatusDry(t, "echo \"remaining work = no\"\n")
			cfg := Config{
				StateDir: st.Dir,
				Power:    fakeAddPower{ps: tc.ps, err: tc.psErr},
				Sleep: func() (power.SleepStatus, error) {
					return tc.sleep, tc.sleepErr
				},
			}
			code, _, errw := runMain(cfg, "add", "all")
			if code != ExitOK {
				t.Fatalf("exit = %d, want 0 (warning must not reject; stderr %q)", code, errw.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(errw.String(), want) {
					t.Errorf("stderr = %q, want substring %q", errw.String(), want)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(errw.String(), notWant) {
					t.Errorf("stderr = %q, do not want %q", errw.String(), notWant)
				}
			}
			jobs, err := st.Load()
			if err != nil || len(jobs) != 1 || jobs[0].State != job.StateActive {
				t.Fatalf("store = %+v (err %v), want one active job", jobs, err)
			}
		})
	}
}
