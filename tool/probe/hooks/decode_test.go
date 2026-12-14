// Author: opencode-go/beam-contributor (builder, hooks v1.1 spike)
package hooks

import "testing"

func TestKeyInjected(t *testing.T) {
	cases := []struct {
		name  string
		flags uint32
		want  bool
	}{
		{"clean", 0x00, false},
		{"injected 0x10", LLKHFInjected, true},
		{"lower-IL 0x02", LLKHFLowerILInjected, true},
		{"both bits 0x12", LLKHFInjected | LLKHFLowerILInjected, true},
		{"unrelated bit 0x01", 0x01, false},
		{"flags with high bits only", 0x80, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := KeyInjected(c.flags); got != c.want {
				t.Fatalf("KeyInjected(0x%x) = %v, want %v", c.flags, got, c.want)
			}
		})
	}
}

func TestMouseInjected(t *testing.T) {
	cases := []struct {
		name  string
		flags uint32
		want  bool
	}{
		{"clean", 0x00, false},
		{"injected 0x01", LLMHFInjected, true},
		{"lower-IL 0x02", LLMHFLowerILInjected, true},
		{"both bits 0x03", LLMHFInjected | LLMHFLowerILInjected, true},
		{"unrelated bit 0x04", 0x04, false},
		{"flags with high bits only", 0x80, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MouseInjected(c.flags); got != c.want {
				t.Fatalf("MouseInjected(0x%x) = %v, want %v", c.flags, got, c.want)
			}
		})
	}
}
