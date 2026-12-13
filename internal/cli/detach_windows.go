package cli

import (
	"os/exec"
	"syscall"
)

const (
	detachedProcess     = 0x00000008
	createNewProcessGrp = 0x00000200
)

// detach makes cmd survive the parent on Windows: detached process,
// own process group, no window. Output is discarded; the outcome is
// visible in the store (away list).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: detachedProcess | createNewProcessGrp,
		HideWindow:    true,
	}
}
