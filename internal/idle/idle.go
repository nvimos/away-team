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
// INJECTED INPUT (v1 limitation, documented): GetLastInputInfo counts
// injected input — RDP sessions, pen/touch, the on-screen keyboard and
// some touchpad drivers all count as user activity. V1 accepts this and
// treats a sustained injected stream as activity. The injected-filter
// work (low-level WH_KEYBOARD_LL / WH_MOUSE_LL hooks reading
// LLKHF_INJECTED / LLMHF_INJECTED, plus the 300 ms hook watchdog) is
// v1.1, spike-gated, NOT in this wave:
//
//	TODO(v1.1, spike-gated): filter injected input once
//	tool/spike CHECKLISTS Q3-Q5 (injected flag keyboard, injected flag
//	mouse, hook interaction) are owner-gated and pass. The seam is
//	here: IdleSource.LastRealInput is the single choke point, and
//	Tracker only ever learns of input through it, so a v1.1
//	HookIdleSource can replace the GetLastInputInfo source without
//	touching the tick gates or the activity-run logic.
package idle

// SourceMode names the implementation Source() wires on this host, for
// the CLI's gate_mode log line (away.log must never be ambivalent
// about gating). Reported by the constructor's platform file, never
// derived from GOOS/env at the call site.
func SourceMode() string { return sourceMode() }
