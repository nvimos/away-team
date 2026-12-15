package cli

import (
	"testing"

	"away/internal/tick"
)

func TestHookStarterNilForFakeIdle(t *testing.T) {
	t.Parallel()
	if hookStarterFor(tick.FakeIdleSource{}) != nil {
		t.Fatal("fake idle source must never get a hook starter")
	}
}
