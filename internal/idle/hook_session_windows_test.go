//go:build windows

package idle

import (
	"testing"
	"unsafe"
)

func TestStartHookInstallFailureGivesNoopStop(t *testing.T) {
	old := installHooksFn
	installHooksFn = func() (uintptr, uintptr) { return 0, 0 }
	defer func() { installHooksFn = old }()
	_, stop := StartHook()
	stop()
	stop() // idempotent
	hooksMu.Lock()
	live := hookSession != nil
	hooksMu.Unlock()
	if live {
		t.Fatal("session must be cleared after a failed install and stop")
	}
}

// TASK-362: the hook callbacks must not allocate or take locks on the input
// path (Windows times out slow low-level hooks and silently removes them).
func TestHookCallbacksAllocateZero(t *testing.T) {
	kb := hookKbStruct{}
	ms := hookMsStruct{}
	kbp := unsafe.Pointer(&kb)
	msp := unsafe.Pointer(&ms)
	kbAllocs := testing.AllocsPerRun(100, func() {
		keyboardHookProc(-1, 0, kbp)
	})
	if kbAllocs != 0 {
		t.Fatalf("keyboard callback allocates %.1f objects per call, want 0", kbAllocs)
	}
	mouseAllocs := testing.AllocsPerRun(100, func() {
		mouseHookProc(-1, 0, msp)
	})
	if mouseAllocs != 0 {
		t.Fatalf("mouse callback allocates %.1f objects per call, want 0", mouseAllocs)
	}
}

func TestSecondStartHookGetsNoopStop(t *testing.T) {
	_, stop1 := StartHook()
	_, stop2 := StartHook()
	stop2() // must not end the first session
	hooksMu.Lock()
	live := hookSession != nil
	hooksMu.Unlock()
	if !live {
		t.Fatal("second stop must not end the live session")
	}
	stop1()
	hooksMu.Lock()
	live = hookSession != nil
	hooksMu.Unlock()
	if live {
		t.Fatal("first stop must end the session")
	}
}
