// Package idle — pure decoders for the v1.1 low-level input hooks.
//
// These mirror tool/probe/hooks/decode.go (the probe reference) so the
// production idle source and its unit tests share one definition of
// "injected". Injected input (RDP, pen/touch, on-screen keyboard, some
// touchpad drivers, and software senders such as AutoHotkey) counts as
// automation, not human activity: either the primary injected bit or the
// lower-integrity-level injected bit disqualifies an event.
package idle

// Low-level keyboard hook flags (KBDLLHOOKSTRUCT.flags).
const (
	LLKHFInjected        uint32 = 0x10 // LLKHF_INJECTED
	LLKHFLowerILInjected uint32 = 0x02 // LLKHF_LOWER_IL_INJECTED
)

// Low-level mouse hook flags (MSLLHOOKSTRUCT.flags).
const (
	LLMHFInjected        uint32 = 0x01 // LLMHF_INJECTED
	LLMHFLowerILInjected uint32 = 0x02 // LLMHF_LOWER_IL_INJECTED
)

// KeyInjected reports whether a keyboard event was injected by software
// rather than produced by real hardware. Either injection bit counts.
func KeyInjected(flags uint32) bool {
	return flags&(LLKHFInjected|LLKHFLowerILInjected) != 0
}

// MouseInjected reports whether a mouse event was injected by software
// rather than produced by real hardware. Either injection bit counts.
func MouseInjected(flags uint32) bool {
	return flags&(LLMHFInjected|LLMHFLowerILInjected) != 0
}
