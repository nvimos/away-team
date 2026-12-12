//go:build !windows

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// treeKiller kills an entire process tree rooted at pid. Keeping it behind
// an interface (D30) lets tests inject a fake on any OS.
type treeKiller interface {
	Kill(pid int) error
}

// pgidKiller kills the process group started with Setpgid (see
// setSysProcAttr), which is the closest non-Windows analogue of
// `taskkill /T /F`.
type pgidKiller struct{}

func (pgidKiller) Kill(pid int) error {
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		// Fall back to the direct child only.
		if p, perr := os.FindProcess(pid); perr == nil {
			if kerr := p.Kill(); kerr != nil {
				return fmt.Errorf("runner: kill tree of %d: %w", pid, err)
			}
			return nil
		}
		return fmt.Errorf("runner: kill tree of %d: %w", pid, err)
	}
	return nil
}

// defaultKiller is the process-tree kill used by Run.
var defaultKiller treeKiller = pgidKiller{}

// setSysProcAttr puts the child in its own process group so a tree kill can
// reach grandchildren.
func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
