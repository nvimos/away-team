//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// createNoWindow is CREATE_NO_WINDOW: the child gets a console that is
// never shown as a window. That is what keeps away.exe (console
// subsystem) from flashing one when the scheduled task fires.
const createNoWindow = 0x08000000

// runHidden starts argv[0] with argv[1:] as its command line, waits
// for it and returns its exit code. The startup info hides the window
// (STARTF_USESHOWWINDOW with SW_HIDE) as well, so both paths into a
// visible window are closed: CREATE_NO_WINDOW stops the console from
// becoming a window, SW_HIDE stops anything else from showing one.
func runHidden(argv []string) (int, error) {
	app, err := syscall.UTF16PtrFromString(argv[0])
	if err != nil {
		return 0, err
	}
	cmdline, err := syscall.UTF16PtrFromString(joinCommandLine(argv))
	if err != nil {
		return 0, err
	}
	var si syscall.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = syscall.STARTF_USESHOWWINDOW
	si.ShowWindow = syscall.SW_HIDE
	var pi syscall.ProcessInformation
	// nil security attributes, no environment block, no working
	// directory: the child inherits the task's, exactly as a direct
	// task action would, and no handle of the launcher leaks into it
	// (bInheritHandles false).
	if err := syscall.CreateProcess(app, cmdline, nil, nil, false,
		createNoWindow, nil, nil, &si, &pi); err != nil {
		return 0, err
	}
	syscall.CloseHandle(pi.Thread)
	defer syscall.CloseHandle(pi.Process)
	// Wait so the task instance lasts as long as the tick: with the
	// 15-minute repeat and -MultipleInstances IgnoreNew, a second
	// supervisor then cannot be started while one runs (spec 6.2).
	if _, err := syscall.WaitForSingleObject(pi.Process, syscall.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(pi.Process, &code); err != nil {
		return 0, err
	}
	return int(code), nil
}
