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
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | createNewProcessGrp,
		HideWindow:    true,
	}
}
