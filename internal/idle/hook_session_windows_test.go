//go:build windows

package idle

import "testing"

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
