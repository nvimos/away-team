// Tests for the elevated `away enable` path in the cli (owner request,
// 2026-12-13). Real task registration is not exercised: only the seam.
package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"away/internal/job"
)

func runEnableWith(t *testing.T, schedSeam job.Scheduler) (int, string, string) {
	t.Helper()
	cfg := Config{Args: []string{"enable"}, StateDir: t.TempDir(), Scheduler: schedSeam}
	var out, errw bytes.Buffer
	cfg.Stdout, cfg.Stderr = &out, &errw
	return Main(cfg), out.String(), errw.String()
}

func TestEnableElevatedRetry(t *testing.T) {
	t.Parallel()
	var called bool
	s := stubScheduler{
		enableErr:     errors.New("Access is denied. (0x80070005)"),
		elevateCalled: &called,
	}
	code, out, errw := runEnableWith(t, s)
	if code != ExitOK {
		t.Fatalf("exit %d, stderr %q", code, errw)
	}
	if !called {
		t.Error("ElevateEnable was not attempted")
	}
	for _, want := range []string{
		"needs administrator rights",
		"registered via the elevated process",
	} {
		if !strings.Contains(out+errw, want) {
			t.Errorf("output lacks %q (out %q, errw %q)", want, out, errw)
		}
	}
}

func TestEnableElevationDeclined(t *testing.T) {
	t.Parallel()
	s := stubScheduler{
		enableErr:  errors.New("Access is denied."),
		elevateErr: errors.New("sched: elevated registration did not complete: exit status 1"),
	}
	code, _, errw := runEnableWith(t, s)
	if code != ExitRejected {
		t.Fatalf("exit %d, want %d", code, ExitRejected)
	}
	for _, want := range []string{
		"needs administrator rights",
		"declined the elevation prompt",
		"administrator terminal",
	} {
		if !strings.Contains(errw, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errw)
		}
	}
}

func TestEnablePlainErrorNotElevated(t *testing.T) {
	t.Parallel()
	var called bool
	s := stubScheduler{
		enableErr:     errors.New("sched: register task away-tick: exit status 1"),
		elevateCalled: &called,
	}
	code, _, errw := runEnableWith(t, s)
	if code != ExitRejected || called {
		t.Fatalf("exit %d, elevated=%v, stderr %q", code, called, errw)
	}
	if strings.Contains(errw, "administrator") {
		t.Errorf("plain error took the elevation path:\n%s", errw)
	}
}
