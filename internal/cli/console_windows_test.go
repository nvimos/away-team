//go:build windows

package cli

import (
	"errors"
	"syscall"
	"testing"
)

// handleNeedsConsole: only zero/invalid handles and FILE_TYPE_UNKNOWN need
// reopening from the console; pipes, disk files and NUL (FILE_TYPE_CHAR)
// must be preserved.
func TestHandleNeedsConsole(t *testing.T) {
	for _, tc := range []struct {
		name  string
		probe stdProbe
		want  bool
	}{
		{"zero handle", stdProbe{handle: 0, fileType: syscall.FILE_TYPE_UNKNOWN}, true},
		{"invalid handle", stdProbe{handle: syscall.InvalidHandle, fileType: syscall.FILE_TYPE_UNKNOWN}, true},
		{"zero handle with pipe type", stdProbe{handle: 0, fileType: syscall.FILE_TYPE_PIPE}, true},
		{"unattached console handle", stdProbe{handle: 0x10, fileType: syscall.FILE_TYPE_UNKNOWN, fileErr: errors.New("invalid handle")}, true},
		{"pipe", stdProbe{handle: 0x10, fileType: syscall.FILE_TYPE_PIPE}, false},
		{"disk file", stdProbe{handle: 0x10, fileType: syscall.FILE_TYPE_DISK}, false},
		{"NUL (char device)", stdProbe{handle: 0x10, fileType: syscall.FILE_TYPE_CHAR}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := handleNeedsConsole(tc.probe); got != tc.want {
				t.Fatalf("handleNeedsConsole(%+v) = %v, want %v", tc.probe, got, tc.want)
			}
		})
	}
}

// skipConsoleAttach mirrors CLI routing for tick-all: exact, case-insensitive,
// unique prefix, and after the make/gmake prefix; it never matches add/list,
// help or an ambiguous prefix.
func TestSkipConsoleAttach(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		want bool
	}{
		{"empty", nil, false},
		{"tick-all", []string{"tick-all"}, true},
		{"tick-all with help", []string{"tick-all", "--help"}, true},
		{"case-insensitive", []string{"TICK-ALL"}, true},
		{"unique prefix", []string{"tick"}, true},
		{"unique prefix two letters", []string{"tick-a"}, true},
		{"make prefix", []string{"make", "tick-all"}, true},
		{"gmake prefix", []string{"gmake", "tick-all"}, true},
		{"add target tick-all", []string{"add", "tick-all"}, false},
		{"list", []string{"list"}, false},
		{"help", []string{"--help"}, false},
		{"ambiguous t", []string{"t"}, false},
		{"bare make", []string{"make"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := skipConsoleAttach(tc.argv); got != tc.want {
				t.Fatalf("skipConsoleAttach(%v) = %v, want %v", tc.argv, got, tc.want)
			}
		})
	}
}

// The post-attach console control handler forwards Ctrl-C/Ctrl-Break and
// claims them (returns 1); other console events are left to the default.
func TestHandleConsoleCtrl(t *testing.T) {
	drain := func() {
		for {
			select {
			case <-consoleInterrupts:
			default:
				return
			}
		}
	}
	drain()
	defer drain()
	for _, ctrlType := range []uint32{syscall.CTRL_C_EVENT, syscall.CTRL_BREAK_EVENT} {
		if got := handleConsoleCtrl(ctrlType); got != 1 {
			t.Fatalf("handleConsoleCtrl(%d) = %d, want 1", ctrlType, got)
		}
		select {
		case <-consoleInterrupts:
		default:
			t.Fatalf("handleConsoleCtrl(%d) did not notify ConsoleInterrupt", ctrlType)
		}
	}
	if got := handleConsoleCtrl(syscall.CTRL_CLOSE_EVENT); got != 0 {
		t.Fatalf("handleConsoleCtrl(CLOSE) = %d, want 0", got)
	}
	select {
	case <-consoleInterrupts:
		t.Fatal("handleConsoleCtrl(CLOSE) should not notify ConsoleInterrupt")
	default:
	}
}
