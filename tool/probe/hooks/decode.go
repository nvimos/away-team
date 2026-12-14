// Author: opencode-go/beam-contributor (builder, hooks v1.1 probe)
//
// Package hooks is W0 probe code for spec section 12 items 1-3 and 6: a
// standalone low-level input-event logger (WH_KEYBOARD_LL / WH_MOUSE_LL) that
// records the injected flags, plus the pure decoders below that are unit-tested
// on every OS.
//
// Injected input counts as automation, not human activity. Both the primary
// injected bit and the lower-integrity-level injected bit count as injected:
// a process at lower IL is still not the user at the keyboard. See the spec's
// injected-flag decision (keyboard 0x10 OR 0x02; mouse 0x01 OR 0x02).
package hooks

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

// KeyInjected reports whether a keyboard event was injected by software rather
// than produced by real hardware. Either injection bit counts.
func KeyInjected(flags uint32) bool {
	return flags&(LLKHFInjected|LLKHFLowerILInjected) != 0
}

// MouseInjected reports whether a mouse event was injected by software rather
// than produced by real hardware. Either injection bit counts.
func MouseInjected(flags uint32) bool {
	return flags&(LLMHFInjected|LLMHFLowerILInjected) != 0
}
