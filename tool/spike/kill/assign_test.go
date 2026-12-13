//go:build windows

// Author: DeepSeek V4.1 Flash Free (opencode/deepseek-v4.1-flash-free)

package kill

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// TestAssignErrorClassification pins the nested-job report: ERROR_ACCESS_DENIED
// is only called a nested-job restriction when the process is already in a job;
// the report must name the fallback and its PID immediately.
func TestAssignErrorClassification(t *testing.T) {
	tests := []struct {
		name       string
		err        *AssignError
		wantNested bool
		wantSubs   []string
	}{
		{
			name: "access denied while already in a job is the nested-job refusal",
			err: &AssignError{
				PID:          4321,
				Errno:        syscall.ERROR_ACCESS_DENIED,
				AlreadyInJob: true,
			},
			wantNested: true,
			wantSubs: []string{
				"nested-job restriction",
				"already assigned to a job",
				"taskkill /T /F /PID 4321",
				"creation time unavailable",
			},
		},
		{
			name: "access denied outside a job is not blamed on nesting",
			err: &AssignError{
				PID:          4321,
				Errno:        syscall.ERROR_ACCESS_DENIED,
				AlreadyInJob: false,
			},
			wantNested: false,
			wantSubs:   []string{"not in a job", "rights/handle problem", "taskkill /T /F /PID 4321"},
		},
		{
			name: "other error with job membership is not a nested refusal",
			err: &AssignError{
				PID:          4321,
				Errno:        syscall.Errno(87), // ERROR_INVALID_PARAMETER
				AlreadyInJob: true,
			},
			wantNested: false,
			wantSubs:   []string{"already in a job", "taskkill /T /F /PID 4321"},
		},
		{
			name: "known identity reports the creation-time gate",
			err: &AssignError{
				PID:           4321,
				Errno:         syscall.ERROR_ACCESS_DENIED,
				AlreadyInJob:  true,
				Identity:      Identity{PID: 4321, Created: 133000000000000000},
				IdentityKnown: true,
			},
			wantNested: true,
			wantSubs:   []string{"verify creation time 133000000000000000 first", "PIDs are reused"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var err error = tc.err
			if got := IsNestedJobError(err); got != tc.wantNested {
				t.Fatalf("IsNestedJobError = %v, want %v", got, tc.wantNested)
			}
			msg := err.Error()
			for _, sub := range tc.wantSubs {
				if !strings.Contains(msg, sub) {
					t.Errorf("message %q does not contain %q", msg, sub)
				}
			}
			if tc.err.Errno == syscall.ERROR_ACCESS_DENIED && !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
				t.Errorf("errors.Is(err, ERROR_ACCESS_DENIED) = false")
			}
		})
	}

	if IsNestedJobError(errors.New("plain error")) {
		t.Fatal("a plain error was classified as a nested-job refusal")
	}
}
