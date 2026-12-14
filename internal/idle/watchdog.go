package idle

import "time"

// HookWatchdogInterval is the effective LowLevelHooksTimeout budget the
// watchdog ticks at: a low-level hook can be silently unhooked after
// this long, so the hook thread re-checks and reinstalls at this cadence.
const HookWatchdogInterval = 300 * time.Millisecond

// hookReinstallNeeded reports whether either hook handle is missing
// (install failed or was released) and therefore needs (re)installing.
// Pure, so the watchdog decision is unit-testable without a live hook.
func hookReinstallNeeded(kbHook, mouseHook uintptr) bool {
	return kbHook == 0 || mouseHook == 0
}
