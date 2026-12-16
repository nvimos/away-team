//go:build windows

package power

import (
	"errors"
	"testing"
)

func TestStayAwakeFlags(t *testing.T) {
	var got []uint32
	old := setThreadExecutionState
	setThreadExecutionState = func(flags uint32) (uint32, error) {
		got = append(got, flags)
		return 1, nil
	}
	t.Cleanup(func() { setThreadExecutionState = old })

	if err := HoldStayAwake(); err != nil {
		t.Fatalf("HoldStayAwake: %v", err)
	}
	if err := ReleaseStayAwake(); err != nil {
		t.Fatalf("ReleaseStayAwake: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("SetThreadExecutionState calls = %d, want 2", len(got))
	}
	if want := uint32(esContinuous | esSystemRequired); got[0] != want {
		t.Errorf("Hold flags = 0x%x, want ES_CONTINUOUS|ES_SYSTEM_REQUIRED (0x%x)", got[0], want)
	}
	if got[0]&esDisplayRequired != 0 {
		t.Errorf("Hold flags 0x%x request the display, violating D6", got[0])
	}
	if got[1] != esContinuous {
		t.Errorf("Release flags = 0x%x, want ES_CONTINUOUS (0x%x)", got[1], esContinuous)
	}
	if got[1]&esSystemRequired != 0 {
		t.Errorf("Release flags 0x%x still request ES_SYSTEM_REQUIRED", got[1])
	}
}

func TestStayAwakeErrorsPropagate(t *testing.T) {
	old := setThreadExecutionState
	setThreadExecutionState = func(uint32) (uint32, error) {
		return 0, errors.New("boom")
	}
	t.Cleanup(func() { setThreadExecutionState = old })

	if err := HoldStayAwake(); err == nil {
		t.Fatal("HoldStayAwake: want error when the call fails")
	}
	if err := ReleaseStayAwake(); err == nil {
		t.Fatal("ReleaseStayAwake: want error when the call fails")
	}
}
