// Package idle implements the frozen job.IdleSource seam
// (away-spec.md section 7.3, v1): on Windows the real source is
// GetLastInputInfo (kernel32, via syscall — no new dependencies); on
// other systems a stub reports always-idle (D30 portability).
//
// Activity runs (this wave): an activity run is a burst of real-input
// events no more than ActivityGap apart (60 s, the D-noted OPEN kept at
// 60 s). The tick's stop gate ends a running job only when the CURRENT
// activity run reaches ActivityStopAfter (5 minutes) — measured from
// the run's first event, with the run still current (last event within
// ActivityGap). Tracker below implements it with an injectable clock.
//
// INJECTED INPUT (v1.1, now implemented): the production Windows source
// is a low-level hook source (WH_KEYBOARD_LL / WH_MOUSE_LL) that counts
// only events without LLKHF_INJECTED/LLKHF_LOWER_IL_INJECTED or
// LLMHF_INJECTED/LLMHF_LOWER_IL_INJECTED as real user input, with a
// 300 ms watchdog that reinstalls a silently unhooked hook and logs it.
// GetLastInputInfo remains the fallback when hook installation fails;
// non-Windows stays always-idle (D30). The seam is here:
// IdleSource.LastRealInput is the single choke point, and Tracker only
// ever learns of input through it, so the hook source replaced the
// GetLastInputInfo source without touching the tick gates or the
// activity-run logic.
package idle

import (
	"sync"

	"away/internal/job"
)

// SourceMode names the implementation Source() wires on this host, for
// the CLI's gate_mode log line (away.log must never be ambivalent
// about gating). Reported by the constructor's platform file, never
// derived from GOOS/env at the call site.
func SourceMode() string { return sourceMode() }

// HookLogger is the optional job.Logger the hook watchdog reports
// reinstall events to (away.log via the existing log seam). Nil means
// no logging. Set by the CLI when it wires the real source.
var (
	hookLoggerMu sync.Mutex
	hookLogger   job.Logger
)

// SetHookLogger installs l as the hook watchdog's logger. Safe to call
// before or after Source(); a nil l disables logging.
func SetHookLogger(l job.Logger) {
	hookLoggerMu.Lock()
	defer hookLoggerMu.Unlock()
	hookLogger = l
}

// hookLog reports a watchdog/install event through the configured
// logger, if any. Best effort: never panics.
func hookLog(event string, kv ...job.KV) {
	hookLoggerMu.Lock()
	l := hookLogger
	hookLoggerMu.Unlock()
	if l != nil {
		l.Log(event, "", kv...)
	}
}
