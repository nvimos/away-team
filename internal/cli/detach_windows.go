package cli

import (
	"os/exec"
	"syscall"
)

const (
	createNoWindow      = 0x08000000
	createNewProcessGrp = 0x00000200
)

// detach makes cmd survive the parent on Windows: hidden console of its
// own, own process group. Not DETACHED_PROCESS: a process with no console
// makes Windows open a visible one for each console child (make).
// Output is discarded; the outcome is visible in the store (away list).
// Stdio stays nil, so Go passes NUL handles (FILE_TYPE_CHAR): the GUI-
// subsystem away.exe child sees usable handles and EnsureStdio never
// attaches to a console, keeping the background run windowless (TASK-342).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | createNewProcessGrp,
		HideWindow:    true,
	}
}
