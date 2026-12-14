package idle

import (
	"testing"
	"time"
)

func TestHookReinstallNeeded(t *testing.T) {
	cases := []struct {
		name   string
		kb, ms uintptr
		want   bool
	}{
		{"both installed", 1, 2, false},
		{"keyboard missing", 0, 2, true},
		{"mouse missing", 1, 0, true},
		{"both missing", 0, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hookReinstallNeeded(c.kb, c.ms); got != c.want {
				t.Fatalf("hookReinstallNeeded(%d,%d) = %v, want %v", c.kb, c.ms, got, c.want)
			}
		})
	}
}

func TestHookWatchdogIntervalValue(t *testing.T) {
	if HookWatchdogInterval != 300*time.Millisecond {
		t.Fatalf("HookWatchdogInterval = %v, want 300ms", HookWatchdogInterval)
	}
}
